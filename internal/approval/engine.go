// Package approval evaluates the approval-rule table against a normalized tool
// call. It is intentionally small and deterministic:
//
//   - rules are evaluated by ascending priority; the first match wins;
//   - `auto_decision` (approve/deny) is authoritative; legacy `effect` rows
//     still work (require_approval pauses explicitly);
//   - no match means the caller must pause for a human;
//   - a malformed regex/glob/pattern never matches, so a broken rule cannot
//     silently auto-approve anything.
//
// argv_prefix rules are deliberately strict: only a single simple command is
// eligible. Pipes, redirections, subshells, command substitution, background
// jobs, variable expansion and interpreter launchers never match. Flags are
// ignored when comparing the first N significant tokens.
package approval

import (
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/toolcall"
)

const (
	EffectAutoApprove     = "auto_approve"
	EffectRequireApproval = "require_approval"
	EffectDeny            = "deny"

	maxArgvTokens = 8
)

// Input is everything the matcher may inspect.
type Input struct {
	ToolName  string
	Canonical string // "GET https://host/x", raw shell command, or "<tool> {json}"
	FullInput string // compact JSON of the entire tool input
	Command   string // non-empty only for shell commands
}

// Result is the outcome of rule evaluation.
type Result struct {
	Matched  bool
	Effect   string
	RuleName string
	RuleID   uuid.UUID
	Err      string // non-fatal rule error (e.g. invalid regex), for logs
}

var regexCache sync.Map // string -> *regexp.Regexp

// Evaluate applies rules to one canonical tool call.
func Evaluate(rules []model.ApprovalRule, in Input) Result {
	sorted := make([]model.ApprovalRule, len(rules))
	copy(sorted, rules)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Priority < sorted[j].Priority })

	var firstErr string
	for _, r := range sorted {
		if !r.Enabled {
			continue
		}
		effect, ok := effectOf(r)
		if !ok {
			firstErr = "rule " + r.Name + ": invalid auto_decision/effect"
			continue
		}
		tp := r.ToolPattern
		if tp == "" {
			tp = "*"
		}
		okGlob, err := path.Match(tp, in.ToolName)
		if err != nil {
			firstErr = "rule " + r.Name + ": invalid tool_pattern"
			continue
		}
		if !okGlob {
			continue
		}
		matched, err := matchRule(r, in)
		if err != nil {
			firstErr = "rule " + r.Name + ": " + err.Error()
			continue
		}
		if !matched {
			continue
		}
		return Result{Matched: true, Effect: effect, RuleName: r.Name, RuleID: r.ID, Err: firstErr}
	}
	return Result{Matched: false, Effect: EffectRequireApproval, Err: firstErr}
}

func effectOf(r model.ApprovalRule) (string, bool) {
	if r.AutoDecision != nil {
		switch *r.AutoDecision {
		case "approve":
			return EffectAutoApprove, true
		case "deny":
			return EffectDeny, true
		default:
			return "", false
		}
	}
	switch r.Effect {
	case EffectAutoApprove, EffectRequireApproval, EffectDeny:
		return r.Effect, true
	default:
		return "", false
	}
}

func matchRule(r model.ApprovalRule, in Input) (bool, error) {
	switch r.MatchType {
	case "string":
		return strings.Contains(in.Canonical, r.Pattern) ||
			strings.Contains(in.FullInput, r.Pattern), nil
	case "regex":
		re, err := compileCached(r.Pattern)
		if err != nil {
			return false, err
		}
		return re.MatchString(in.Canonical) || re.MatchString(in.FullInput), nil
	case "argv_prefix":
		return matchArgvPrefix(r, in.Command), nil
	default:
		return false, nil
	}
}

func matchArgvPrefix(r model.ApprovalRule, command string) bool {
	if command == "" {
		return false
	}
	tokens, ok := toolcall.SimpleCommandTokens(command)
	if !ok {
		return false
	}
	pattern, err := argvPattern(r)
	if err != nil || len(pattern) == 0 || len(pattern) > maxArgvTokens || len(tokens) < len(pattern) {
		return false
	}
	for i := range pattern {
		if tokens[i] != pattern[i] {
			return false
		}
	}
	return true
}

// argvPattern decodes pattern_jsonb (preferred) or falls back to the legacy
// space-separated text. Flags are dropped; a pattern made only of flags is
// invalid (returns empty) rather than matching everything.
func argvPattern(r model.ApprovalRule) ([]string, error) {
	var raw []string
	if len(r.PatternJSON) > 0 && string(r.PatternJSON) != "null" {
		if err := json.Unmarshal(r.PatternJSON, &raw); err != nil {
			// Legacy/string storage: fall through to text.
			raw = strings.Fields(r.Pattern)
		}
	} else {
		raw = strings.Fields(r.Pattern)
	}
	out := make([]string, 0, len(raw))
	for _, tok := range raw {
		tok = strings.TrimSpace(tok)
		if tok == "" || strings.HasPrefix(tok, "-") {
			continue
		}
		if len(out) == 0 && strings.Contains(tok, "/") {
			tok = baseName(tok)
		}
		out = append(out, tok)
	}
	return out, nil
}

func baseName(s string) string {
	if i := strings.LastIndexByte(s, '/'); i >= 0 && i+1 < len(s) {
		return s[i+1:]
	}
	return s
}

func compileCached(pattern string) (*regexp.Regexp, error) {
	if v, ok := regexCache.Load(pattern); ok {
		return v.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	regexCache.Store(pattern, re)
	return re, nil
}

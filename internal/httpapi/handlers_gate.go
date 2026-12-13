package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/approval"
	"github.com/dhinesh2411/hackbot/internal/scope"
	"github.com/dhinesh2411/hackbot/internal/store"
	"github.com/dhinesh2411/hackbot/internal/toolcall"
)

type gateRequest struct {
	SessionID uuid.UUID       `json:"session_id"`
	ToolName  string          `json:"tool_name"`
	Input     json.RawMessage `json:"input"`
	RawEvent  json.RawMessage `json:"raw_event"`
}

type gateResponse struct {
	Decision   string         `json:"decision"` // auto_approved | pending | denied
	ToolCallID uuid.UUID      `json:"tool_call_id"`
	ApprovalID *uuid.UUID     `json:"approval_id,omitempty"`
	Approved   bool           `json:"approved"`
	Scope      scope.Decision `json:"scope"`
	Rule       *string        `json:"rule,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	ExpiresAt  *time.Time     `json:"expires_at,omitempty"`
}

// gateToolCall is the interception endpoint the opencode bridge calls before
// executing any tool. Order of enforcement:
//
//  1. scope gate — deny out-of-scope targets unconditionally (no rule overrides)
//  2. approval rules — deny / auto-approve / require human
//  3. default — pause for a human and emit SSE
func (s *Server) gateToolCall(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	task, err := s.store.GetTask(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	engagement, err := s.store.GetEngagement(r.Context(), task.EngagementID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	var req gateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.ToolName = strings.TrimSpace(req.ToolName)
	if req.SessionID == uuid.Nil {
		writeValidation(w, "session_id is required")
		return
	}
	if req.ToolName == "" || len(req.ToolName) > 200 {
		writeValidation(w, "tool_name is required (1-200 chars)")
		return
	}
	session, err := s.store.GetSession(r.Context(), req.SessionID)
	if err != nil {
		s.storeErr(w, err, "session")
		return
	}
	if session.TaskID != taskID {
		writeValidation(w, "session does not belong to this task")
		return
	}

	parsed := toolcall.Parse(req.ToolName, req.Input)
	targetSummary := summarizeTargets(parsed.Targets)

	engine, err := scope.Compile(engagement.ScopeRules)
	if err != nil {
		// Stored scope is invalid: fail closed and leave an audit trail.
		s.log.Error("invalid engagement scope at gate", "engagement_id", engagement.ID, "err", err)
		reason := "engagement scope is invalid: " + err.Error()
		tc, ap := s.recordBlocked(r.Context(), req, targetSummary, reason)
		gate := gateResponse{
			Decision: "denied", ToolCallID: tc, Approved: false,
			Scope:  scope.Decision{Allowed: false, Reason: err.Error()},
			Reason: reason,
		}
		if ap != nil {
			gate.ApprovalID = ap
			s.publishApproval(r.Context(), "approval.decided", task.EngagementID, taskID, *ap)
		}
		writeErr(w, http.StatusForbidden, "invalid_scope", "engagement scope is invalid; failing closed", gate)
		return
	}

	targets := parsed.Targets
	// DNS/recon tools take a bare domain/IP, not an HTTP URL. Validate the
	// host against allowed domains/CIDRs, but do not reject it merely because
	// it has no HTTP scheme or port. HTTP tools still use the full URL policy.
	if isDNSReconTool(req.ToolName) {
		for i, t := range targets {
			if t.Prefix == nil && t.Scheme == "" {
				t.Scheme = "https"
				if t.Port == 0 {
					t.Port = 443
				}
				targets[i] = t
			}
		}
	}
	if toolcall.IsInternal(req.ToolName) {
		// Internal plugin tools never touch a target; their payloads can contain
		// PoC URLs that must not be mistaken for network scope.
		targets = nil
	}
	scopeDecision := engine.EvaluateAll(targets)
	verdictJSON, _ := json.Marshal(scopeDecision)

	// ── 1. hard scope gate ────────────────────────────────────────────────
	if !scopeDecision.Allowed {
		reason := "scope denied: " + scopeDecision.Reason
		tc, err := s.store.CreateToolCall(r.Context(), store.CreateToolCallParams{
			SessionID: req.SessionID, ToolName: req.ToolName, Input: req.Input, RawEvent: req.RawEvent,
			Status: "scope_blocked", Target: targetSummary, ScopeVerdict: verdictJSON,
		})
		if err != nil {
			s.storeErr(w, err, "tool call")
			return
		}
		_, _ = s.store.CompleteToolCall(r.Context(), tc.ID, "scope_blocked", nil, reason, nil)
		ap, err := s.store.CreateApproval(r.Context(), store.CreateApprovalParams{
			ToolCallID: tc.ID, Decision: "denied", DecidedBy: strPtr("system"),
			RuleMatched: strPtr("scope_gate"), Reason: reason,
		})
		s.log.Warn("scope violation", "task_id", taskID, "session_id", req.SessionID,
			"tool_call_id", tc.ID, "tool", req.ToolName, "target", targetSummary, "reason", scopeDecision.Reason)
		s.broker.Publish(Event{Type: "scope_violation", TaskID: &taskID, EngagementID: &task.EngagementID,
			Data: map[string]any{"tool_call_id": tc.ID, "target": targetSummary, "reason": scopeDecision.Reason}})
		gate := gateResponse{
			Decision: "denied", ToolCallID: tc.ID, Approved: false,
			Scope: scopeDecision, Reason: reason,
		}
		if err == nil {
			gate.ApprovalID = &ap.ID
			s.publishApproval(r.Context(), "approval.decided", task.EngagementID, taskID, ap.ID)
		}
		writeErr(w, http.StatusForbidden, "scope_denied", reason, gate)
		return
	}

	// ── 2. approval rules ─────────────────────────────────────────────────
	rules, err := s.store.ListRulesForEngagement(r.Context(), task.EngagementID)
	if err != nil {
		s.storeErr(w, err, "approval rules")
		return
	}
	eval := approval.Evaluate(rules, approval.Input{
		ToolName: req.ToolName, Canonical: parsed.Canonical,
		FullInput: parsed.FullInput, Command: parsed.Command,
	})
	if eval.Err != "" {
		s.log.Warn("approval rule error", "err", eval.Err)
	}

	// Task-level modes (scope is always enforced above):
	//   manual/human — explicit rules and internal tools only; everything else
	//                  waits for a person.
	//   semi         — safe tiers auto-approve; needs_approval/destructive and
	//                  opaque run_command wait for a person.
	//   auto         — competition full-auto: nothing prompts, including
	//                  destructive tools and explicit deny rules. The hard
	//                  scope gate above remains authoritative.
	// Phase 8a: a run_command with no extractable target is opaque to the
	// scope engine. Semi/manual force human approval; full-auto is intentionally
	// broader but still scope-checked for any parseable network target.
	opaqueRunCommand := isOpaqueRunCommand(req.ToolName, parsed)
	riskTier := ""
	if td, err := s.store.GetToolDefinitionByOpenCodeName(r.Context(), req.ToolName); err == nil {
		riskTier = td.RiskTier
	} else if risk, ok := s.store.MCPToolRisk(r.Context(), req.ToolName); ok {
		riskTier = risk
	}
	pendingReason := "no auto-approval rule matched; waiting for human decision"
	if task.ApprovalMode == "auto" {
		// Competition full-auto: no approval prompt and no approval-rule block.
		// The hard scope gate above is still authoritative. This is intentionally
		// broader than the normal semi mode (and lets full-auto start linked
		// red-team activities without a human activation step).
		eval = approval.Result{Matched: true, Effect: approval.EffectAutoApprove, RuleName: "task:full_auto"}
	} else if eval.Effect != approval.EffectDeny {
		switch task.ApprovalMode {
		case "semi":
			if opaqueRunCommand {
				eval = approval.Result{Matched: true, Effect: approval.EffectRequireApproval, RuleName: "scope:opaque_run_command"}
				pendingReason = "run_command has no extractable network target; human approval required because scope cannot be verified"
				break
			}
			switch riskTier {
			case "safe":
				eval = approval.Result{Matched: true, Effect: approval.EffectAutoApprove, RuleName: "risk_tier:safe"}
			case "destructive":
				eval = approval.Result{Matched: true, Effect: approval.EffectRequireApproval, RuleName: "risk_tier:destructive"}
				pendingReason = "destructive tool requires human approval"
			case "needs_approval":
				pendingReason = "tool risk tier needs_approval; waiting for human decision"
			}
		default: // manual
			if opaqueRunCommand {
				eval = approval.Result{Matched: true, Effect: approval.EffectRequireApproval, RuleName: "scope:opaque_run_command"}
				pendingReason = "run_command has no extractable network target; human approval required because scope cannot be verified"
			} else {
				pendingReason = "manual approval mode; no auto-approval rule matched"
			}
		}
	}

	switch eval.Effect {
	case approval.EffectDeny:
		reason := "denied by approval rule " + eval.RuleName
		tc, err := s.store.CreateToolCall(r.Context(), store.CreateToolCallParams{
			SessionID: req.SessionID, ToolName: req.ToolName, Input: req.Input, RawEvent: req.RawEvent,
			Status: "denied", Target: targetSummary, ScopeVerdict: verdictJSON,
		})
		if err != nil {
			s.storeErr(w, err, "tool call")
			return
		}
		ap, err := s.store.CreateApproval(r.Context(), store.CreateApprovalParams{
			ToolCallID: tc.ID, Decision: "denied", DecidedBy: strPtr("rule"),
			RuleMatched: &eval.RuleName, Reason: reason,
		})
		gate := gateResponse{
			Decision: "denied", ToolCallID: tc.ID, Approved: false,
			Scope: scopeDecision, Rule: &eval.RuleName, Reason: reason,
		}
		if err == nil {
			gate.ApprovalID = &ap.ID
			s.publishApproval(r.Context(), "approval.decided", task.EngagementID, taskID, ap.ID)
		}
		writeErr(w, http.StatusForbidden, "rule_denied", reason, gate)
		return

	case approval.EffectAutoApprove:
		tc, err := s.store.CreateToolCall(r.Context(), store.CreateToolCallParams{
			SessionID: req.SessionID, ToolName: req.ToolName, Input: req.Input, RawEvent: req.RawEvent,
			Status: "approved", Approved: true, Target: targetSummary, ScopeVerdict: verdictJSON,
		})
		if err != nil {
			s.storeErr(w, err, "tool call")
			return
		}
		ap, err := s.store.CreateApproval(r.Context(), store.CreateApprovalParams{
			ToolCallID: tc.ID, Decision: "approved", DecidedBy: strPtr("rule"),
			RuleMatched: &eval.RuleName, Reason: "auto-approved by rule " + eval.RuleName,
		})
		if err != nil {
			s.storeErr(w, err, "approval")
			return
		}
		gate := gateResponse{
			Decision: "auto_approved", ToolCallID: tc.ID, Approved: true,
			Scope: scopeDecision, ApprovalID: &ap.ID, Rule: &eval.RuleName,
			Reason: "auto-approved by rule " + eval.RuleName,
		}
		s.publishApproval(r.Context(), "approval.auto_approved", task.EngagementID, taskID, ap.ID)
		writeJSON(w, http.StatusOK, gate)
		return

	default:
		expires := time.Now().Add(s.cfg.ApprovalTimeout)
		tc, err := s.store.CreateToolCall(r.Context(), store.CreateToolCallParams{
			SessionID: req.SessionID, ToolName: req.ToolName, Input: req.Input, RawEvent: req.RawEvent,
			Status: "pending_approval", Target: targetSummary, ScopeVerdict: verdictJSON,
		})
		if err != nil {
			s.storeErr(w, err, "tool call")
			return
		}
		ap, err := s.store.CreateApproval(r.Context(), store.CreateApprovalParams{
			ToolCallID: tc.ID, Decision: "pending", ExpiresAt: &expires,
		})
		if err != nil {
			s.storeErr(w, err, "approval")
			return
		}
		gate := gateResponse{
			Decision: "pending", ToolCallID: tc.ID, Approved: false,
			Scope: scopeDecision, ApprovalID: &ap.ID, ExpiresAt: &expires,
			Reason: pendingReason,
		}
		s.publishApproval(r.Context(), "approval.pending", task.EngagementID, taskID, ap.ID)
		writeJSON(w, http.StatusAccepted, gate)
		return
	}
}

// recordBlocked persists a denied tool call + approval for pre-gate failures
// (e.g. an invalid stored scope) and returns their IDs.
func (s *Server) recordBlocked(ctx context.Context, req gateRequest, target, reason string) (uuid.UUID, *uuid.UUID) {
	tc, err := s.store.CreateToolCall(ctx, store.CreateToolCallParams{
		SessionID: req.SessionID, ToolName: req.ToolName, Input: req.Input, RawEvent: req.RawEvent,
		Status: "scope_blocked", Target: target,
	})
	if err != nil {
		s.log.Error("record blocked tool call", "err", err)
		return uuid.Nil, nil
	}
	ap, err := s.store.CreateApproval(ctx, store.CreateApprovalParams{
		ToolCallID: tc.ID, Decision: "denied", DecidedBy: strPtr("system"),
		RuleMatched: strPtr("scope_gate"), Reason: reason,
	})
	if err != nil {
		s.log.Error("record blocked approval", "err", err)
		return tc.ID, nil
	}
	return tc.ID, &ap.ID
}

func (s *Server) publishApproval(ctx context.Context, typ string, engagementID, taskID, approvalID uuid.UUID) {
	item, err := s.store.GetApproval(ctx, approvalID)
	if err != nil {
		s.log.Warn("publish approval: load", "err", err)
		return
	}
	s.broker.Publish(Event{Type: typ, TaskID: &taskID, EngagementID: &engagementID, Data: item})
}

func summarizeTargets(targets []scope.Target) string {
	if len(targets) == 0 {
		return ""
	}
	var b strings.Builder
	for i, t := range targets {
		if i > 0 {
			b.WriteString(", ")
		}
		display := t.String()
		if raw := strings.TrimSpace(t.Raw); raw != "" {
			display = raw
		}
		b.WriteString(display)
		if b.Len() > 2000 {
			b.WriteString("…")
			break
		}
	}
	return b.String()
}

func strPtr(s string) *string { return &s }

// isOpaqueRunCommand identifies a shell/script invocation whose network
// destination cannot be recovered from argv. Full-auto and broad auto-approve
// rules must never silently approve these; the gate forces human review.
func isOpaqueRunCommand(toolName string, parsed toolcall.Parsed) bool {
	if !strings.EqualFold(strings.TrimSpace(toolName), "hackbot_run_command") {
		return false
	}
	cmd := strings.TrimSpace(parsed.Command)
	if cmd == "" || len(parsed.Targets) == 0 {
		return true
	}
	// Interpreters, shell metacharacters, pipes/redirections and substitutions
	// hide the real argv from the extractor. Treat those as opaque.
	if _, ok := toolcall.SimpleCommandTokens(cmd); !ok {
		return true
	}
	// A direct script invocation (e.g. ./poc.sh https://in-scope/) can still
	// contain arbitrary egress, even when one argv token looks in-scope.
	for _, tok := range parsed.Tokens {
		if strings.Contains(tok, "://") {
			continue
		}
		switch filepath.Ext(strings.ToLower(filepath.Base(strings.Trim(tok, "'\"")))) {
		case ".py", ".sh", ".bash", ".zsh", ".js", ".mjs", ".cjs", ".ts",
			".php", ".rb", ".pl", ".ps1", ".lua":
			return true
		}
	}
	return false
}

func isDNSReconTool(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, p := range []string{"hackbot_tool_", "hackbot_"} {
		n = strings.TrimPrefix(n, p)
	}
	switch n {
	case "subfinder", "dnsx", "amass", "assetfinder", "whois", "dig", "host", "nslookup",
		"httpx", "katana", "nuclei", "nikto", "wpscan", "ffuf", "dirsearch", "feroxbuster",
		"gobuster", "arjun", "dalfox", "sqlmap", "commix", "ghauri", "subjs", "jsa", "xnlinkfinder":
		return true
	}
	return false
}

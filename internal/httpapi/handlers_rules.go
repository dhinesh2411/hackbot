package httpapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/approval"
	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/scope"
	"github.com/dhinesh2411/hackbot/internal/store"
	"github.com/dhinesh2411/hackbot/internal/toolcall"
)

type ruleCreateRequest struct {
	Name         string          `json:"name"`
	Priority     *int            `json:"priority"`
	MatchType    string          `json:"match_type"`
	Pattern      json.RawMessage `json:"pattern"`
	ToolPattern  string          `json:"tool_pattern"`
	Effect       *string         `json:"effect"`
	AutoDecision *string         `json:"auto_decision"`
	EngagementID *uuid.UUID      `json:"engagement_id"`
	Enabled      *bool           `json:"enabled"`
}

type ruleUpdateRequest struct {
	Name         *string         `json:"name"`
	Priority     *int            `json:"priority"`
	MatchType    *string         `json:"match_type"`
	Pattern      json.RawMessage `json:"pattern"`
	ToolPattern  *string         `json:"tool_pattern"`
	Effect       *string         `json:"effect"`
	AutoDecision *string         `json:"auto_decision"`
	EngagementID *uuid.UUID      `json:"engagement_id"`
	Global       *bool           `json:"global"`
	Enabled      *bool           `json:"enabled"`
}

// normalizedPattern is the dual representation kept for compatibility: text for
// display/legacy matching, jsonb for the authoritative new engine.
type normalizedPattern struct {
	Text string
	JSON json.RawMessage
}

func normalizeRulePattern(raw json.RawMessage, matchType string) (normalizedPattern, error) {
	var out normalizedPattern
	if len(raw) == 0 || string(raw) == "null" {
		return out, errBadValue("pattern is required")
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		s = strings.TrimSpace(s)
		if s == "" {
			return out, errBadValue("pattern is required")
		}
		out.Text = s
		if matchType == "argv_prefix" {
			fields := strings.Fields(s)
			if len(fields) == 0 || len(fields) > 8 {
				return out, errBadValue("argv_prefix pattern must contain 1-8 tokens")
			}
			b, _ := json.Marshal(fields)
			out.JSON = b
		} else {
			b, _ := json.Marshal(s)
			out.JSON = b
		}
		return out, nil
	}
	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil {
		if matchType != "argv_prefix" {
			return out, errBadValue("array patterns are only valid for match_type=argv_prefix")
		}
		if len(arr) == 0 || len(arr) > 8 {
			return out, errBadValue("argv_prefix pattern must contain 1-8 tokens")
		}
		for _, tok := range arr {
			if strings.TrimSpace(tok) == "" {
				return out, errBadValue("argv_prefix pattern tokens must not be empty")
			}
		}
		out.Text = strings.Join(arr, " ")
		out.JSON, _ = json.Marshal(arr)
		return out, nil
	}
	return out, errBadValue("pattern must be a JSON string or an array of strings")
}

func validateRuleText(matchType, pattern string) error {
	switch matchType {
	case "regex":
		if _, err := regexp.Compile(pattern); err != nil {
			return errBadValue("pattern is not a valid RE2 regex: " + err.Error())
		}
	case "argv_prefix":
		n := len(strings.Fields(pattern))
		if n < 1 || n > 8 {
			return errBadValue("argv_prefix pattern must contain 1-8 tokens")
		}
	case "string":
	default:
		return errBadValue("match_type must be one of: string, regex, argv_prefix")
	}
	return nil
}

// resolveDecision maps either the new auto_decision or legacy effect to the
// stored pair. require_approval is represented by effect only.
func resolveDecision(effect, auto *string) (storedEffect string, autoDecision *string, err error) {
	if auto != nil {
		v := strings.ToLower(strings.TrimSpace(*auto))
		switch v {
		case "approve":
			return approval.EffectAutoApprove, &v, nil
		case "deny":
			return approval.EffectDeny, &v, nil
		default:
			return "", nil, errBadValue("auto_decision must be approve or deny")
		}
	}
	if effect != nil {
		v := strings.ToLower(strings.TrimSpace(*effect))
		switch v {
		case approval.EffectAutoApprove:
			a := "approve"
			return v, &a, nil
		case approval.EffectDeny:
			a := "deny"
			return v, &a, nil
		case approval.EffectRequireApproval:
			return v, nil, nil
		default:
			return "", nil, errBadValue("effect must be auto_approve, require_approval or deny")
		}
	}
	return approval.EffectRequireApproval, nil, nil
}

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) {
	engagementID, err := queryUUID(r, "engagement_id")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	items, err := s.store.ListAllRules(r.Context(), engagementID)
	if err != nil {
		s.storeErr(w, err, "approval rules")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: int64(len(items)), Limit: len(items), Offset: 0})
}

func (s *Server) createRule(w http.ResponseWriter, r *http.Request) {
	var req ruleCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 120 {
		writeValidation(w, "name is required (1-120 chars)")
		return
	}
	if !model.Contains(model.RuleMatchTypes, req.MatchType) {
		writeValidation(w, "match_type must be one of: "+strings.Join(model.RuleMatchTypes, ", "))
		return
	}
	pat, err := normalizeRulePattern(req.Pattern, req.MatchType)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	if err := validateRuleText(req.MatchType, pat.Text); err != nil {
		writeValidation(w, err.Error())
		return
	}
	toolPattern := req.ToolPattern
	if toolPattern == "" {
		toolPattern = "*"
	}
	if _, err := store.MatchGlob(toolPattern); err != nil {
		writeValidation(w, "tool_pattern: "+err.Error())
		return
	}
	if req.Effect != nil && req.AutoDecision != nil {
		writeValidation(w, "provide effect or auto_decision, not both")
		return
	}
	effect, autoDecision, err := resolveDecision(req.Effect, req.AutoDecision)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	priority := 100
	if req.Priority != nil {
		priority = *req.Priority
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	if req.EngagementID != nil {
		if _, err := s.store.GetEngagement(r.Context(), *req.EngagementID); err != nil {
			s.storeErr(w, err, "engagement")
			return
		}
	}
	createdBy := userFrom(r.Context())
	if createdBy == "" {
		createdBy = "system"
	}
	rule, err := s.store.CreateRule(r.Context(), model.ApprovalRule{
		Name: req.Name, Priority: priority, MatchType: req.MatchType,
		Pattern: pat.Text, PatternJSON: pat.JSON, ToolPattern: toolPattern,
		Effect: effect, AutoDecision: autoDecision, EngagementID: req.EngagementID,
		CreatedBy: createdBy, Enabled: enabled,
	})
	if err != nil {
		s.storeErr(w, err, "approval rule")
		return
	}
	writeJSON(w, http.StatusCreated, rule)
}

func (s *Server) getRule(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	rule, err := s.store.GetRule(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "approval rule")
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) updateRule(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req ruleUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	current, err := s.store.GetRule(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "approval rule")
		return
	}
	effectiveType := current.MatchType
	if req.MatchType != nil {
		if !model.Contains(model.RuleMatchTypes, *req.MatchType) {
			writeValidation(w, "match_type must be one of: "+strings.Join(model.RuleMatchTypes, ", "))
			return
		}
		effectiveType = *req.MatchType
	}
	update := store.RuleUpdate{
		Name: req.Name, Priority: req.Priority, MatchType: req.MatchType,
		ToolPattern: req.ToolPattern, EngagementID: req.EngagementID, Enabled: req.Enabled,
	}
	if req.Global != nil && *req.Global {
		update.ClearEngagement = true
		update.EngagementID = nil
	}
	if len(req.Pattern) > 0 || req.MatchType != nil {
		raw := req.Pattern
		if len(raw) == 0 {
			// Re-normalize the stored pattern under a new match type.
			if effectiveType == "argv_prefix" {
				raw, _ = json.Marshal(strings.Fields(current.Pattern))
			} else {
				raw, _ = json.Marshal(current.Pattern)
			}
		}
		pat, err := normalizeRulePattern(raw, effectiveType)
		if err != nil {
			writeValidation(w, err.Error())
			return
		}
		if err := validateRuleText(effectiveType, pat.Text); err != nil {
			writeValidation(w, err.Error())
			return
		}
		update.Pattern = &pat.Text
		update.PatternJSON = &pat.JSON
	}
	if req.Effect != nil && req.AutoDecision != nil {
		writeValidation(w, "provide effect or auto_decision, not both")
		return
	}
	if req.Effect != nil || req.AutoDecision != nil {
		effect, autoDecision, err := resolveDecision(req.Effect, req.AutoDecision)
		if err != nil {
			writeValidation(w, err.Error())
			return
		}
		update.Effect = &effect
		update.AutoDecision = autoDecision
		if autoDecision == nil {
			update.ClearAutoDecision = true
		}
	}
	if req.Name != nil {
		n := strings.TrimSpace(*req.Name)
		if n == "" || len(n) > 120 {
			writeValidation(w, "name must be 1-120 chars")
			return
		}
		update.Name = &n
	}
	if req.ToolPattern != nil {
		if _, err := store.MatchGlob(*req.ToolPattern); err != nil {
			writeValidation(w, "tool_pattern: "+err.Error())
			return
		}
	}
	if req.EngagementID != nil {
		if _, err := s.store.GetEngagement(r.Context(), *req.EngagementID); err != nil {
			s.storeErr(w, err, "engagement")
			return
		}
	}
	rule, err := s.store.UpdateRule(r.Context(), id, update)
	if err != nil {
		s.storeErr(w, err, "approval rule")
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) deleteRule(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.store.DeleteRule(r.Context(), id); err != nil {
		s.storeErr(w, err, "approval rule")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type ruleTestRule struct {
	Name         string          `json:"name"`
	Priority     *int            `json:"priority"`
	MatchType    string          `json:"match_type"`
	Pattern      json.RawMessage `json:"pattern"`
	ToolPattern  string          `json:"tool_pattern"`
	Effect       *string         `json:"effect"`
	AutoDecision *string         `json:"auto_decision"`
	Enabled      *bool           `json:"enabled"`
}

type ruleTestRequest struct {
	EngagementID uuid.UUID       `json:"engagement_id"`
	ToolName     string          `json:"tool_name"`
	Input        json.RawMessage `json:"input"`
	Rules        []ruleTestRule  `json:"rules"`
}

func (s *Server) testRules(w http.ResponseWriter, r *http.Request) {
	var req ruleTestRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.EngagementID == uuid.Nil {
		writeValidation(w, "engagement_id is required")
		return
	}
	if strings.TrimSpace(req.ToolName) == "" {
		writeValidation(w, "tool_name is required")
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), req.EngagementID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	var rules []model.ApprovalRule
	var ruleErrs []string
	if len(req.Rules) == 0 {
		rules, err = s.store.ListRulesForEngagement(r.Context(), req.EngagementID)
		if err != nil {
			s.storeErr(w, err, "approval rules")
			return
		}
	} else {
		for _, rr := range req.Rules {
			mt := rr.MatchType
			if mt == "" {
				mt = "string"
			}
			pat, err := normalizeRulePattern(rr.Pattern, mt)
			if err != nil {
				ruleErrs = append(ruleErrs, rr.Name+": "+err.Error())
				continue
			}
			if err := validateRuleText(mt, pat.Text); err != nil {
				ruleErrs = append(ruleErrs, rr.Name+": "+err.Error())
				continue
			}
			effect, auto, err := resolveDecision(rr.Effect, rr.AutoDecision)
			if err != nil {
				ruleErrs = append(ruleErrs, rr.Name+": "+err.Error())
				continue
			}
			priority := 100
			if rr.Priority != nil {
				priority = *rr.Priority
			}
			tp := rr.ToolPattern
			if tp == "" {
				tp = "*"
			}
			enabled := true
			if rr.Enabled != nil {
				enabled = *rr.Enabled
			}
			rules = append(rules, model.ApprovalRule{
				ID: uuid.New(), Name: rr.Name, Priority: priority, MatchType: mt,
				Pattern: pat.Text, PatternJSON: pat.JSON, ToolPattern: tp,
				Effect: effect, AutoDecision: auto, Enabled: enabled,
			})
		}
	}
	parsed := toolcall.Parse(req.ToolName, req.Input)
	targets := parsed.Targets
	if toolcall.IsInternal(req.ToolName) {
		targets = nil
	}
	engine, err := scope.Compile(eng.ScopeRules)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "invalid_scope", err.Error(), nil)
		return
	}
	scopeDecision := engine.EvaluateAll(targets)
	eval := approval.Evaluate(rules, approval.Input{
		ToolName: req.ToolName, Canonical: parsed.Canonical,
		FullInput: parsed.FullInput, Command: parsed.Command,
	})
	decision := "require_approval"
	if eval.Matched {
		decision = eval.Effect
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"canonical": parsed.Canonical, "full_input": parsed.FullInput,
		"command": parsed.Command, "scope": scopeDecision,
		"matched": eval.Matched, "rule": eval.RuleName,
		"effect": eval.Effect, "decision": decision,
		"rule_errors": ruleErrs,
	})
}

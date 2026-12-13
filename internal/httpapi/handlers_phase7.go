package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

// ── skills ──────────────────────────────────────────────────────────────────

type skillCreateRequest struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Source      string          `json:"source"`
	Content     string          `json:"content"`
	Files       json.RawMessage `json:"files"`
}

type skillUpdateRequest struct {
	Name        *string          `json:"name"`
	Description *string          `json:"description"`
	Source      *string          `json:"source"`
	Content     *string          `json:"content"`
	Files       *json.RawMessage `json:"files"`
	Enabled     *bool            `json:"enabled"`
}

func (s *Server) listSkills(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	var enabled *bool
	if v := r.URL.Query().Get("enabled"); v != "" {
		if v != "true" && v != "false" {
			writeValidation(w, "enabled must be true or false")
			return
		}
		b := v == "true"
		enabled = &b
	}
	items, total, err := s.store.ListSkillsMetadata(r.Context(), limit, offset, q, tag, enabled)
	if err != nil {
		s.storeErr(w, err, "skills")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

func (s *Server) getSkill(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	items, err := s.store.GetSkill(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "skill")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func validateSkill(name, source, content string, files json.RawMessage) error {
	if strings.TrimSpace(name) == "" || len(name) > 160 {
		return fmt.Errorf("name must be 1-160 chars")
	}
	if !model.Contains(model.SkillSources, source) {
		return fmt.Errorf("source must be builtin, imported or ai-generated")
	}
	if len(content) > 200000 {
		return fmt.Errorf("content must be <= 200000 chars")
	}
	if len(files) > 0 {
		var arr []map[string]any
		if err := json.Unmarshal(files, &arr); err != nil {
			return fmt.Errorf("files must be a JSON array")
		}
	}
	return nil
}

func (s *Server) createSkill(w http.ResponseWriter, r *http.Request) {
	var req skillCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Source = strings.ToLower(strings.TrimSpace(req.Source))
	if req.Source == "" {
		req.Source = "imported"
	}
	if err := validateSkill(req.Name, req.Source, req.Content, req.Files); err != nil {
		writeValidation(w, err.Error())
		return
	}
	it, err := s.store.CreateSkill(r.Context(), store.CreateSkillParams{
		Name: req.Name, Description: req.Description, Source: req.Source, Content: req.Content, Files: req.Files,
	})
	if err != nil {
		s.storeErr(w, err, "skill")
		return
	}
	writeJSON(w, http.StatusCreated, it)
}

func (s *Server) updateSkill(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req skillUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Source != nil {
		src := strings.ToLower(strings.TrimSpace(*req.Source))
		if !model.Contains(model.SkillSources, src) {
			writeValidation(w, "source must be builtin, imported or ai-generated")
			return
		}
		req.Source = &src
	}
	cur, err := s.store.GetSkill(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "skill")
		return
	}
	name := cur.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
	}
	source := cur.Source
	if req.Source != nil {
		source = *req.Source
	}
	content := cur.Content
	if req.Content != nil {
		content = *req.Content
	}
	if err := validateSkill(name, source, content, func() json.RawMessage {
		if req.Files != nil {
			return *req.Files
		}
		return cur.Files
	}()); err != nil {
		writeValidation(w, err.Error())
		return
	}
	it, err := s.store.UpdateSkill(r.Context(), id, store.SkillUpdate{
		Name: req.Name, Description: req.Description, Source: req.Source, Content: req.Content, Files: req.Files,
		Enabled: req.Enabled,
	})
	if err != nil {
		s.storeErr(w, err, "skill")
		return
	}
	writeJSON(w, http.StatusOK, it)
}

func (s *Server) deleteSkill(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.store.DeleteSkill(r.Context(), id); err != nil {
		s.storeErr(w, err, "skill")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type taskSkillsRequest struct {
	Role     string   `json:"role"`
	SkillIDs []string `json:"skill_ids"`
}

func (s *Server) taskSkills(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	if r.Method == http.MethodGet {
		role := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("role")))
		if role == "" {
			role = "worker"
		}
		if !model.Contains(model.AgentBaseRoles, role) {
			writeValidation(w, "role must be planner, worker or reporter")
			return
		}
		all, err := s.store.ListSkills(r.Context())
		if err != nil {
			s.storeErr(w, err, "skills")
			return
		}
		attached, err := s.store.SkillsForTaskRole(r.Context(), taskID, role)
		if err != nil {
			s.storeErr(w, err, "task skills")
			return
		}
		ids := make([]string, 0, len(attached))
		for _, sk := range attached {
			ids = append(ids, sk.ID.String())
		}
		writeJSON(w, http.StatusOK, map[string]any{"role": role, "items": all, "attached_ids": ids})
		return
	}
	var req taskSkillsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	role := strings.ToLower(strings.TrimSpace(req.Role))
	if !model.Contains(model.AgentBaseRoles, role) {
		writeValidation(w, "role must be planner, worker or reporter")
		return
	}
	ids := make([]uuid.UUID, 0, len(req.SkillIDs))
	for _, raw := range req.SkillIDs {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			writeValidation(w, "skill_ids contains an invalid UUID")
			return
		}
		ids = append(ids, id)
	}
	if err := s.store.SetTaskRoleSkills(r.Context(), taskID, role, ids); err != nil {
		s.storeErr(w, err, "task skills")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task_id": taskID, "role": role, "count": len(ids)})
}

// ── custom agents / session debug ──────────────────────────────────────────

type agentDefinitionRequest struct {
	Name         string          `json:"name"`
	BaseRole     string          `json:"base_role"`
	SystemPrompt string          `json:"system_prompt"`
	ToolIDs      json.RawMessage `json:"tool_ids"`
	SkillIDs     json.RawMessage `json:"skill_ids"`
	LLMProfileID *uuid.UUID      `json:"llm_profile_id"`
}

func (s *Server) listAgentDefinitions(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListAgentDefinitions(r.Context())
	if err != nil {
		s.storeErr(w, err, "agent definitions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func validateAgentDefinition(req agentDefinitionRequest) error {
	if strings.TrimSpace(req.Name) == "" || len(req.Name) > 120 {
		return fmt.Errorf("name must be 1-120 chars")
	}
	if !model.Contains(model.AgentBaseRoles, req.BaseRole) {
		return fmt.Errorf("base_role must be planner, worker or reporter")
	}
	if len(req.SystemPrompt) > 100000 {
		return fmt.Errorf("system_prompt must be <= 100000 chars")
	}
	if len(req.ToolIDs) > 0 {
		var arr []string
		if err := json.Unmarshal(req.ToolIDs, &arr); err != nil {
			return fmt.Errorf("tool_ids must be a JSON array")
		}
	}
	if len(req.SkillIDs) > 0 {
		var arr []string
		if err := json.Unmarshal(req.SkillIDs, &arr); err != nil {
			return fmt.Errorf("skill_ids must be a JSON array")
		}
	}
	return nil
}

func normalizeAgentDefinition(req *agentDefinitionRequest) {
	req.Name = strings.TrimSpace(req.Name)
	req.BaseRole = strings.ToLower(strings.TrimSpace(req.BaseRole))
	if len(req.ToolIDs) == 0 {
		req.ToolIDs = json.RawMessage("[]")
	}
	if len(req.SkillIDs) == 0 {
		req.SkillIDs = json.RawMessage("[]")
	}
}

// validateAgentReferences ensures a saved agent only references tool, skill and
// profile IDs that exist. The builder draft is untrusted until a human saves it.
func (s *Server) validateAgentReferences(ctx context.Context, req agentDefinitionRequest) error {
	tools := store.ParseToolIDs(req.ToolIDs)
	for _, id := range tools {
		if id == uuid.Nil {
			return fmt.Errorf("tool_ids contains an invalid id")
		}
	}
	if len(tools) > 0 {
		defs, err := s.store.ListToolDefinitionsByIDs(ctx, tools)
		if err != nil {
			return err
		}
		if len(defs) != len(uniqueUUIDs(tools)) {
			return fmt.Errorf("tool_ids contains an unknown tool")
		}
	}
	skills := store.ParseToolIDs(req.SkillIDs)
	for _, id := range skills {
		if id == uuid.Nil {
			return fmt.Errorf("skill_ids contains an invalid id")
		}
	}
	for _, id := range uniqueUUIDs(skills) {
		if _, err := s.store.GetSkill(ctx, id); err != nil {
			return fmt.Errorf("skill_ids contains an unknown skill")
		}
	}
	if req.LLMProfileID != nil {
		if _, err := s.store.GetProfile(ctx, *req.LLMProfileID); err != nil {
			return fmt.Errorf("llm_profile_id is unknown")
		}
	}
	return nil
}

func uniqueUUIDs(in []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(in))
	for _, id := range in {
		if id == uuid.Nil || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func (s *Server) createAgentDefinition(w http.ResponseWriter, r *http.Request) {
	var req agentDefinitionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	normalizeAgentDefinition(&req)
	if err := validateAgentDefinition(req); err != nil {
		writeValidation(w, err.Error())
		return
	}
	if err := s.validateAgentReferences(r.Context(), req); err != nil {
		writeValidation(w, err.Error())
		return
	}
	it, err := s.store.CreateAgentDefinition(r.Context(), store.CreateAgentDefinitionParams{
		Name: req.Name, BaseRole: req.BaseRole, SystemPrompt: req.SystemPrompt,
		ToolIDs: req.ToolIDs, SkillIDs: req.SkillIDs, LLMProfileID: req.LLMProfileID,
		CreatedBy: userFrom(r.Context()),
	})
	if err != nil {
		s.storeErr(w, err, "agent definition")
		return
	}
	writeJSON(w, http.StatusCreated, it)
}

func (s *Server) updateAgentDefinition(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req agentDefinitionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	normalizeAgentDefinition(&req)
	if err := validateAgentDefinition(req); err != nil {
		writeValidation(w, err.Error())
		return
	}
	if err := s.validateAgentReferences(r.Context(), req); err != nil {
		writeValidation(w, err.Error())
		return
	}
	it, err := s.store.UpdateAgentDefinition(r.Context(), id, store.AgentDefinitionUpdate{
		Name: &req.Name, BaseRole: &req.BaseRole, SystemPrompt: &req.SystemPrompt,
		ToolIDs: &req.ToolIDs, SkillIDs: &req.SkillIDs, LLMProfileID: req.LLMProfileID,
	})
	if err != nil {
		s.storeErr(w, err, "agent definition")
		return
	}
	writeJSON(w, http.StatusOK, it)
}

func (s *Server) deleteAgentDefinition(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.store.DeleteAgentDefinition(r.Context(), id); err != nil {
		s.storeErr(w, err, "agent definition")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) sessionDebug(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	role := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("role")))
	if role == "" {
		role = "worker"
	}
	if !model.Contains(model.AgentBaseRoles, role) {
		writeValidation(w, "role must be planner, worker or reporter")
		return
	}
	d, err := s.store.LatestSessionDebug(r.Context(), taskID, role)
	if err != nil {
		s.storeErr(w, err, "session debug")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) resolvedAgents(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if s.runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner_unavailable", "agent runner is not configured", nil)
		return
	}
	raw, err := s.runner.ResolvedAgents(r.Context(), taskID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "agent_resolution_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task_id": taskID, "roles": raw})
}

// ── read/draft helper ──────────────────────────────────────────────────────

type helperRequest struct {
	EngagementID *uuid.UUID `json:"engagement_id"`
	TaskID       *uuid.UUID `json:"task_id"`
	Message      string     `json:"message"`
	Kind         string     `json:"kind,omitempty"`
}

type helperResponse struct {
	Text   string          `json:"text"`
	Draft  json.RawMessage `json:"draft,omitempty"`
	Kind   string          `json:"kind,omitempty"`
	Engine string          `json:"engine"`
	Error  string          `json:"error,omitempty"`
}

func (s *Server) helper(w http.ResponseWriter, r *http.Request) {
	var req helperRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" || len(req.Message) > 20000 {
		writeValidation(w, "message must be 1-20000 chars")
		return
	}
	req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
	if req.Kind == "" {
		req.Kind = "chat"
	}
	ctxData := s.helperContext(r.Context(), r.Header.Get("Authorization"), req.EngagementID, req.TaskID)
	// Try the real, strictly tool-less opencode helper. If it is unavailable or
	// returns no usable text, keep the feature working with the read/draft
	// deterministic fallback (never an action path).
	if s.runner != nil {
		prompt := "ROLE-SCOPED CONTEXT (from the same APIs the UI uses):\n" + mustJSON(ctxData) +
			"\n\nOPERATOR REQUEST (" + req.Kind + "):\n" + req.Message +
			"\n\nYou are read-only. Never execute, save or change configuration. " + helperShape(req.Kind)
		hctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		if text, err := s.runner.Helper(hctx, req.TaskID, prompt); err == nil && strings.TrimSpace(text) != "" {
			resp := helperResponse{Text: text, Kind: req.Kind, Engine: "opencode read-only helper"}
			if req.Kind != "chat" {
				if raw := extractJSONObject(text); len(raw) > 0 {
					resp.Draft = raw
				}
			}
			if req.Kind == "chat" || len(resp.Draft) > 0 {
				writeJSON(w, http.StatusOK, resp)
				return
			}
		}
	}
	resp := helperDraft(req, ctxData)
	resp.Engine = "read-only deterministic helper (no helper LLM session available)"
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) helperContext(parent context.Context, authHeader string, engagementID, taskID *uuid.UUID) map[string]any {
	out := map[string]any{}
	base := strings.TrimRight(s.cfg.APIURL, "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	get := func(path string) (any, error) {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", authHeader)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		var v any
		_ = json.Unmarshal(raw, &v)
		return v, nil
	}
	if engagementID != nil {
		if v, err := get("/api/engagements/" + engagementID.String()); err == nil {
			out["engagement"] = v
		}
		if v, err := get("/api/engagements/" + engagementID.String() + "/assets?limit=200"); err == nil {
			out["assets"] = v
		}
		if v, err := get("/api/engagements/" + engagementID.String() + "/coverage"); err == nil {
			out["coverage"] = v
		}
		if v, err := get("/api/findings?engagement_id=" + engagementID.String() + "&limit=50"); err == nil {
			// Deliberately summarize findings; do not put PoC/evidence payloads
			// into the helper LLM context (blue/DFIR/patch may be in the room).
			if m, ok := v.(map[string]any); ok {
				summary := []map[string]any{}
				if items, ok := m["items"].([]any); ok {
					for _, raw := range items {
						it, _ := raw.(map[string]any)
						summary = append(summary, map[string]any{
							"title": it["title"], "severity": it["severity"], "status": it["status"],
							"detected": it["detected"], "technique_ids": it["technique_ids"],
						})
					}
				}
				out["findings"] = map[string]any{"items": summary, "total": m["total"]}
			}
		}
		if v, err := get("/api/tasks?engagement_id=" + engagementID.String() + "&limit=50"); err == nil {
			out["tasks"] = v
		}
		if v, err := get("/api/engagements/" + engagementID.String() + "/endpoints?limit=200"); err == nil {
			if m, ok := v.(map[string]any); ok {
				if items, ok := m["items"].([]any); ok {
					eps := make([]map[string]any, 0, len(items))
					for _, raw := range items {
						it, _ := raw.(map[string]any)
						eps = append(eps, map[string]any{
							"host": it["host"], "method": it["method"], "path": it["path"],
							"detected_tech": it["detected_tech"], "auth_required": it["auth_required"],
						})
					}
					out["endpoints"] = map[string]any{"items": eps, "total": m["total"]}
				}
			}
		}
		if v, err := get("/api/engagements/" + engagementID.String() + "/coverage-matrix"); err == nil {
			if m, ok := v.(map[string]any); ok {
				out["coverage_matrix"] = map[string]any{
					"endpoint_count": lenAny(m["endpoints"]), "test_count": lenAny(m["tests"]),
					"principal_count": lenAny(m["principals"]), "classes": m["classes"],
				}
			}
		}
		if v, err := get("/api/engagements/" + engagementID.String() + "/principals"); err == nil {
			if m, ok := v.(map[string]any); ok {
				if items, ok := m["items"].([]any); ok {
					ps := make([]map[string]any, 0, len(items))
					for _, raw := range items {
						it, _ := raw.(map[string]any)
						ps = append(ps, map[string]any{"name": it["name"], "role_label": it["role_label"], "auth_method": it["auth_method"]})
					}
					out["principals"] = map[string]any{"items": ps}
				}
			}
		}
	}
	if v, err := get("/api/skills?limit=200"); err == nil {
		if m, ok := v.(map[string]any); ok {
			if items, ok := m["items"].([]any); ok {
				ss := make([]map[string]any, 0, len(items))
				for _, raw := range items {
					it, _ := raw.(map[string]any)
					desc := fmt.Sprint(it["description"])
					if len(desc) > 180 {
						desc = desc[:180]
					}
					ss = append(ss, map[string]any{"id": it["id"], "name": it["name"], "description": desc})
				}
				out["skills"] = map[string]any{"items": ss, "total": m["total"]}
			}
		}
	}
	if v, err := get("/api/agent-definitions"); err == nil {
		if m, ok := v.(map[string]any); ok {
			if items, ok := m["items"].([]any); ok {
				as := make([]map[string]any, 0, len(items))
				for _, raw := range items {
					it, _ := raw.(map[string]any)
					as = append(as, map[string]any{"name": it["name"], "base_role": it["base_role"]})
				}
				out["agent_definitions"] = map[string]any{"items": as}
			}
		}
	}
	if taskID != nil {
		if v, err := get("/api/tasks/" + taskID.String()); err == nil {
			out["task"] = v
		}
	}
	if v, err := get("/api/tool-definitions"); err == nil {
		out["tools"] = v
	}
	return out
}

func helperDraft(req helperRequest, ctxData map[string]any) helperResponse {
	desc := req.Message
	stateText := helperStateText(ctxData)
	switch req.Kind {
	case "scope":
		rules := helperScopeDraft(desc)
		raw, _ := json.Marshal(rules)
		return helperResponse{Kind: "scope", Text: "Draft scope rules. Review/edit, then save on the engagement.", Draft: raw}
	case "approval":
		rule := map[string]any{"name": "draft rule", "priority": 50, "match_type": "string", "pattern": desc,
			"tool_pattern": "*", "effect": "require_approval"}
		raw, _ := json.Marshal(rule)
		return helperResponse{Kind: "approval", Text: "Draft approval rule (require_approval). Review before saving.", Draft: raw}
	case "agent":
		draft := helperAgentDraft(desc, ctxData)
		raw, _ := json.Marshal(draft)
		return helperResponse{Kind: "agent", Text: "Draft agent configuration. Review/edit, then save; nothing is active until saved.", Draft: raw}
	case "skill":
		draft := map[string]any{"name": helperSlug(desc), "description": desc,
			"content": fmt.Sprintf("# %s\n\n## When to use\n%s\n\n## Procedure\n1. Confirm the target is authorized and in scope.\n2. Perform the smallest deterministic check.\n3. Capture evidence before recording a finding.\n4. Report facts/hints and stop.\n", helperSlug(desc), desc)}
		raw, _ := json.Marshal(draft)
		return helperResponse{Kind: "skill", Text: "Draft skill. Review/edit, then save; nothing is active until saved.", Draft: raw}
	case "mcp":
		draft, ok, msg := helperMCPDraft(desc)
		if !ok {
			return helperResponse{Kind: "mcp", Text: msg, Error: msg}
		}
		raw, _ := json.Marshal(draft)
		return helperResponse{Kind: "mcp", Text: "Draft MCP configuration. Review/edit, test connection, then save; nothing is active until saved.", Draft: raw}
	default:
		return helperResponse{Kind: "chat", Text: stateText + "\n\nI can draft scope rules, approval rules, an agent config, a skill, or an MCP config. I never save or execute anything."}
	}
}

func lenAny(v any) int {
	if a, ok := v.([]any); ok {
		return len(a)
	}
	return 0
}

func helperStateText(c map[string]any) string {
	get := func(k string) map[string]any { v, _ := c[k].(map[string]any); return v }
	var b strings.Builder
	if eng := get("engagement"); eng != nil {
		fmt.Fprintf(&b, "Engagement: %v (id %v).\n", eng["name"], eng["id"])
	}
	if cov := get("coverage"); cov != nil {
		fmt.Fprintf(&b, "Coverage: %v/%v assets tested (%v%%).\n", cov["tested"], cov["total"], cov["percent"])
	}
	if f := get("findings"); f != nil {
		if items, ok := f["items"].([]any); ok {
			fmt.Fprintf(&b, "Findings: %d shown.\n", len(items))
			for i, raw := range items {
				if i >= 8 {
					break
				}
				it, _ := raw.(map[string]any)
				fmt.Fprintf(&b, "- [%v] %v (%v)\n", it["severity"], it["title"], it["status"])
			}
		}
	}
	if t := get("tasks"); t != nil {
		if items, ok := t["items"].([]any); ok {
			fmt.Fprintf(&b, "Tasks: %d shown.\n", len(items))
			for i, raw := range items {
				if i >= 8 {
					break
				}
				it, _ := raw.(map[string]any)
				fmt.Fprintf(&b, "- %v: %v (%v)\n", it["id"], it["goal"], it["status"])
			}
		}
	}
	if b.Len() == 0 {
		return "No engagement/task context selected. Pick an engagement in the top bar for state-aware answers."
	}
	return strings.TrimRight(b.String(), "\n")
}

func helperScopeDraft(desc string) map[string]any {
	domains, cidrs, urls := []string{}, []string{}, []string{}
	for _, tok := range strings.Fields(desc) {
		tok = strings.Trim(tok, " \t\r\n,;\"'()[]")
		if strings.HasPrefix(tok, "http://") || strings.HasPrefix(tok, "https://") {
			urls = append(urls, tok)
			if u, err := url.Parse(tok); err == nil && u.Hostname() != "" {
				domains = append(domains, u.Hostname())
			}
			continue
		}
		if regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}/\d{1,2}$`).MatchString(tok) {
			cidrs = append(cidrs, tok)
			continue
		}
		if regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*\.[a-zA-Z]{2,}$`).MatchString(tok) {
			domains = append(domains, tok)
		}
	}
	domains = uniqueStrings(domains)
	return map[string]any{"allowed_domains": domains, "allowed_cidrs": uniqueStrings(cidrs),
		"allowed_path_prefixes": uniqueStrings(urls), "allowed_ports": []int{}, "allowed_schemes": []string{"http", "https"}}
}

func helperAgentDraft(desc string, c map[string]any) map[string]any {
	role := "worker"
	low := strings.ToLower(desc)
	if strings.Contains(low, "planner") {
		role = "planner"
	}
	if strings.Contains(low, "reporter") {
		role = "reporter"
	}

	// Build a compact target signal set from the engagement context: the
	// operator description, asset types/values, endpoint technologies and
	// finding titles are enough to choose a sensible tool/skill starter set.
	signals := []string{low}
	if eng, ok := c["engagement"].(map[string]any); ok {
		signals = append(signals, strings.ToLower(fmt.Sprint(eng["name"])))
	}
	if assets, ok := c["assets"].(map[string]any); ok {
		if items, ok := assets["items"].([]any); ok {
			for _, raw := range items {
				it, _ := raw.(map[string]any)
				signals = append(signals, strings.ToLower(fmt.Sprint(it["type"])), strings.ToLower(fmt.Sprint(it["value"])))
			}
		}
	}
	if eps, ok := c["endpoints"].(map[string]any); ok {
		if items, ok := eps["items"].([]any); ok {
			for _, raw := range items {
				it, _ := raw.(map[string]any)
				signals = append(signals, strings.ToLower(fmt.Sprint(it["detected_tech"])), strings.ToLower(fmt.Sprint(it["path"])))
			}
		}
	}
	if fs, ok := c["findings"].(map[string]any); ok {
		if items, ok := fs["items"].([]any); ok {
			for _, raw := range items {
				it, _ := raw.(map[string]any)
				signals = append(signals, strings.ToLower(fmt.Sprint(it["title"])))
			}
		}
	}
	signal := strings.Join(signals, " ")

	// Target-sensitive starter tools. Every ID is validated against the
	// live tool-definitions context before it lands in the draft.
	wanted := map[string]bool{}
	add := func(names ...string) {
		for _, n := range names {
			wanted[strings.ToLower(n)] = true
		}
	}
	switch {
	case strings.Contains(signal, "wordpress") || strings.Contains(signal, "wp-"):
		add("wpscan", "whatweb", "nuclei", "httpx")
	case strings.Contains(signal, "graphql"):
		add("nuclei", "httpx", "arjun")
	case strings.Contains(signal, "subdomain") || strings.Contains(signal, "takeover"):
		add("subfinder", "subzy", "tlsx", "dnsx")
	case strings.Contains(signal, "port") || strings.Contains(signal, "network"):
		add("naabu", "nmap", "tlsx")
	case strings.Contains(signal, "tls") || strings.Contains(signal, "ssl") || strings.Contains(signal, "certificate"):
		add("testssl", "tlsx", "sslscan")
	case strings.Contains(signal, "xss") || strings.Contains(signal, "script"):
		add("dalfox", "kxss", "arjun", "httpx")
	case strings.Contains(signal, "sql"):
		add("sqlmap", "ghauri", "arjun")
	case strings.Contains(signal, "crlf"):
		add("crlfuzz", "httpx")
	case strings.Contains(signal, "js") || strings.Contains(signal, "source") || strings.Contains(signal, "secret"):
		add("subjs", "jsa", "xnlinkfinder", "urlfinder", "httpx")
	case strings.Contains(signal, "auth") || strings.Contains(signal, "login") || strings.Contains(signal, "browser"):
		add("playwright browser", "httpx", "arjun")
	case strings.Contains(signal, "crawl") || strings.Contains(signal, "url") || strings.Contains(signal, "api"):
		add("httpx", "katana", "gospider", "hakrawler", "ffuf")
	default:
		add("httpx", "katana", "nuclei")
	}

	tools := []string{}
	available := map[string]bool{}
	if t := c["tools"].(map[string]any); t != nil {
		if items, ok := t["items"].([]any); ok {
			for _, raw := range items {
				it, _ := raw.(map[string]any)
				id := fmt.Sprint(it["id"])
				name := strings.ToLower(fmt.Sprint(it["name"]))
				available[name] = true
				if wanted[name] && id != "" {
					tools = append(tools, id)
				}
			}
		}
	}

	// Skills: match the description/name against the target signal, capped.
	skills := []string{}
	if sk := c["skills"].(map[string]any); sk != nil {
		if items, ok := sk["items"].([]any); ok {
			for _, raw := range items {
				it, _ := raw.(map[string]any)
				id := fmt.Sprint(it["id"])
				text := strings.ToLower(fmt.Sprint(it["name"]) + " " + fmt.Sprint(it["description"]))
				if id == "" {
					continue
				}
				matched := false
				for _, token := range []string{"xss", "ssrf", "sql", "idor", "auth", "jwt", "graphql", "cloud", "subdomain", "tls", "api", "upload", "deserial", "race"} {
					if strings.Contains(signal, token) && strings.Contains(text, token) {
						matched = true
						break
					}
				}
				if matched {
					skills = append(skills, id)
					if len(skills) >= 6 {
						break
					}
				}
			}
		}
	}

	targetBits := []string{}
	if eps, ok := c["endpoints"].(map[string]any); ok {
		if items, ok := eps["items"].([]any); ok && len(items) > 0 {
			tech := map[string]bool{}
			for _, raw := range items {
				it, _ := raw.(map[string]any)
				if v := strings.TrimSpace(fmt.Sprint(it["detected_tech"])); v != "" {
					tech[v] = true
				}
			}
			if len(tech) > 0 {
				targetBits = append(targetBits, "detected technologies: "+strings.Join(keysOf(tech), ", "))
			}
			targetBits = append(targetBits, fmt.Sprintf("%d endpoints observed", len(items)))
		}
	}
	if assets, ok := c["assets"].(map[string]any); ok {
		if items, ok := assets["items"].([]any); ok {
			targetBits = append(targetBits, fmt.Sprintf("%d in-scope assets", len(items)))
		}
	}
	targetSummary := strings.Join(targetBits, "; ")

	prompt := "You are a Hackbot specialized " + role + " focused on: " + desc + "."
	if targetSummary != "" {
		prompt += " Target profile: " + targetSummary + "."
	}
	if len(tools) > 0 {
		prompt += " Prefer the attached registry tools for this target; every action still passes the scope/approval gate."
	}
	if len(skills) > 0 {
		prompt += " Use the attached skills as the procedure when they match."
	}
	prompt += " Stay strictly in scope, bind evidence to findings, and stop when the objective is covered or the budget is exhausted."

	rationale := "Draft based on the engagement target profile"
	if targetSummary != "" {
		rationale += " (" + targetSummary + ")"
	}
	rationale += "; tools=" + fmt.Sprintf("%d", len(tools)) + ", skills=" + fmt.Sprintf("%d", len(skills)) + "."

	return map[string]any{
		"name": helperSlug(desc), "base_role": role,
		"system_prompt": prompt, "tool_ids": tools, "skill_ids": skills,
		"rationale": rationale, "target_summary": targetSummary,
	}
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func helperMCPDraft(desc string) (map[string]any, bool, string) {
	low := strings.ToLower(desc)
	if strings.Contains(low, "echo") {
		return map[string]any{"name": "echo-draft", "transport": "stdio",
			"connection": map[string]any{"command": []string{"/usr/local/bin/hackbot-mcp-echo"}},
			"enabled":    false, "allowed_agent_roles": []string{"worker"},
			"risk_tier": "needs_approval", "note": "AI draft for the bundled echo test MCP server"}, true, ""
	}
	re := regexp.MustCompile(`https?://[^\s,;]+`)
	if u := re.FindString(desc); u != "" {
		return map[string]any{"name": "remote-mcp-draft", "transport": "http",
			"connection": map[string]any{"url": u, "headers": map[string]string{}},
			"enabled":    false, "allowed_agent_roles": []string{"worker"},
			"risk_tier": "needs_approval", "note": "AI draft; confirm the server supports MCP at this URL"}, true, ""
	}
	if strings.Contains(low, "stdio") || strings.Contains(low, "command") {
		return nil, false, "No existing MCP server/command was supplied. This helper only drafts configuration for an MCP server you already have; it does not write or deploy server code."
	}
	return nil, false, "No existing MCP server/URL/command was supplied. This helper only drafts configuration for an MCP server you already have; it does not write or deploy server code."
}

func helperSlug(s string) string {
	var b strings.Builder
	last := false
	for _, ch := range strings.ToLower(s) {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			b.WriteRune(ch)
			last = false
		} else if !last {
			b.WriteByte('-')
			last = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 60 {
		out = out[:60]
	}
	if out == "" {
		out = "draft"
	}
	return out
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func helperShape(kind string) string {
	switch kind {
	case "scope":
		return "Return JSON with keys allowed_domains, allowed_cidrs, allowed_path_prefixes, allowed_ports, allowed_schemes. Only include targets/patterns explicitly supplied; do not invent scope."
	case "approval":
		return "Return JSON with keys name, priority, match_type, pattern, tool_pattern, effect. Prefer effect=require_approval unless explicitly told to deny."
	case "agent":
		return "Return JSON with keys name, base_role, system_prompt, tool_ids, skill_ids, rationale, target_summary. Use only tool/skill IDs present in the supplied context. Tailor the prompt and tool/skill subset to the engagement endpoints, detected technologies, assets and findings summaries; do not invent scope."
	case "skill":
		return "Return JSON with keys name, description, content (markdown procedure)."
	case "mcp":
		return "Return JSON with keys name, transport, connection, enabled, allowed_agent_roles, risk_tier, note. Only use an existing command/URL supplied by the operator or present in context; if none exists, return {\"ok\":false,\"error\":\"<plain explanation>\"}. Never invent a server."
	default:
		return "Answer concisely from the context. If coverage/findings/tasks are present, cite the exact numbers. Do not propose or perform actions."
	}
}

func extractJSONObject(text string) json.RawMessage {
	t := strings.TrimSpace(text)
	if i := strings.Index(t, "```"); i >= 0 {
		rest := t[i+3:]
		if j := strings.Index(rest, "```"); j >= 0 {
			rest = rest[:j]
		}
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		}
		t = strings.TrimSpace(rest)
	}
	start := strings.IndexByte(t, '{')
	end := strings.LastIndexByte(t, '}')
	if start < 0 || end <= start {
		return nil
	}
	raw := json.RawMessage(strings.TrimSpace(t[start : end+1]))
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return raw
}

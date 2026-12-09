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
	tools := []string{}
	if t := c["tools"].(map[string]any); t != nil {
		if items, ok := t["items"].([]any); ok {
			for _, raw := range items {
				it, _ := raw.(map[string]any)
				name := strings.ToLower(fmt.Sprint(it["name"]))
				match := false
				switch {
				case strings.Contains(low, "js") || strings.Contains(low, "source") || strings.Contains(low, "secret"):
					match = name == "subjs" || name == "jsa" || name == "xnlinkfinder"
				case strings.Contains(low, "browser") || strings.Contains(low, "auth") || strings.Contains(low, "login"):
					match = name == "playwright browser"
				case strings.Contains(low, "tls") || strings.Contains(low, "ssl"):
					match = name == "testssl"
				case strings.Contains(low, "crawl") || strings.Contains(low, "http"):
					match = name == "httpx" || name == "katana"
				}
				if match {
					tools = append(tools, fmt.Sprint(it["id"]))
				}
			}
		}
	}
	return map[string]any{"name": helperSlug(desc), "base_role": role,
		"system_prompt": "You are a Hackbot specialized " + role + " focused on: " + desc + ". Stay strictly in scope, bind evidence to findings, and stop when the objective is covered or budget is exhausted.",
		"tool_ids":      tools, "skill_ids": []string{}}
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
		return "Return JSON with keys name, base_role, system_prompt, tool_ids, skill_ids. Use only tool IDs present in the supplied tool-definitions context."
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

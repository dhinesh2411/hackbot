package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/mcpclient"
	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type mcpCreateRequest struct {
	Name              string          `json:"name"`
	Transport         string          `json:"transport"`
	Connection        json.RawMessage `json:"connection"`
	Enabled           bool            `json:"enabled"`
	AllowedAgentRoles json.RawMessage `json:"allowed_agent_roles"`
	RiskTier          string          `json:"risk_tier"`
	Note              string          `json:"note"`
}

type mcpUpdateRequest struct {
	Name              *string          `json:"name"`
	Transport         *string          `json:"transport"`
	Connection        *json.RawMessage `json:"connection"`
	Enabled           *bool            `json:"enabled"`
	AllowedAgentRoles *json.RawMessage `json:"allowed_agent_roles"`
	RiskTier          *string          `json:"risk_tier"`
	Note              *string          `json:"note"`
}

func (s *Server) listMCPServers(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListMCPServers(r.Context())
	if err != nil {
		s.storeErr(w, err, "MCP servers")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) createMCPServer(w http.ResponseWriter, r *http.Request) {
	var req mcpCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Transport = strings.ToLower(strings.TrimSpace(req.Transport))
	if req.Name == "" || len(req.Name) > 120 {
		writeValidation(w, "name is required (1-120 chars)")
		return
	}
	if !model.Contains(model.MCPTransports, req.Transport) {
		writeValidation(w, "transport must be stdio, http or sse")
		return
	}
	if err := validateMCPConnection(req.Transport, req.Connection); err != nil {
		writeValidation(w, err.Error())
		return
	}
	roles, err := normalizeMCPRoles(req.AllowedAgentRoles)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	risk := req.RiskTier
	if risk == "" {
		risk = "needs_approval"
	}
	if !model.Contains(model.RiskTiers, risk) {
		writeValidation(w, "risk_tier must be safe, needs_approval or destructive")
		return
	}
	m, err := s.store.CreateMCPServer(r.Context(), store.CreateMCPServerParams{
		Name: req.Name, Transport: req.Transport, Connection: req.Connection,
		Enabled: req.Enabled, AllowedAgentRoles: roles, RiskTier: risk, Note: req.Note,
	})
	if err != nil {
		s.storeErr(w, err, "MCP server")
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) updateMCPServer(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req mcpUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Name == nil && req.Transport == nil && req.Connection == nil && req.Enabled == nil &&
		req.AllowedAgentRoles == nil && req.RiskTier == nil && req.Note == nil {
		writeValidation(w, "provide at least one field")
		return
	}
	if req.Name != nil {
		n := strings.TrimSpace(*req.Name)
		if n == "" || len(n) > 120 {
			writeValidation(w, "name must be 1-120 chars")
			return
		}
		req.Name = &n
	}
	if req.Transport != nil {
		t := strings.ToLower(strings.TrimSpace(*req.Transport))
		if !model.Contains(model.MCPTransports, t) {
			writeValidation(w, "transport must be stdio, http or sse")
			return
		}
		req.Transport = &t
	}
	// Validate connection against the effective transport if both supplied.
	if req.Connection != nil {
		transport := ""
		if req.Transport != nil {
			transport = *req.Transport
		} else if cur, err := s.store.GetMCPServer(r.Context(), id); err == nil {
			transport = cur.Transport
		}
		if err := validateMCPConnection(transport, *req.Connection); err != nil {
			writeValidation(w, err.Error())
			return
		}
	}
	var roles *json.RawMessage
	if req.AllowedAgentRoles != nil {
		r2, err := normalizeMCPRoles(*req.AllowedAgentRoles)
		if err != nil {
			writeValidation(w, err.Error())
			return
		}
		roles = &r2
	}
	if req.RiskTier != nil && !model.Contains(model.RiskTiers, *req.RiskTier) {
		writeValidation(w, "risk_tier must be safe, needs_approval or destructive")
		return
	}
	m, err := s.store.UpdateMCPServer(r.Context(), id, store.MCPServerUpdate{
		Name: req.Name, Transport: req.Transport, Connection: req.Connection, Enabled: req.Enabled,
		AllowedAgentRoles: roles, RiskTier: req.RiskTier, Note: req.Note,
	})
	if err != nil {
		s.storeErr(w, err, "MCP server")
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) deleteMCPServer(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.store.DeleteMCPServer(r.Context(), id); err != nil {
		s.storeErr(w, err, "MCP server")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type mcpTestRequest struct {
	Transport  string          `json:"transport"`
	Connection json.RawMessage `json:"connection"`
}

func (s *Server) testMCPServerConfig(w http.ResponseWriter, r *http.Request) {
	var req mcpTestRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Transport = strings.ToLower(strings.TrimSpace(req.Transport))
	if !model.Contains(model.MCPTransports, req.Transport) {
		writeValidation(w, "transport must be stdio, http or sse")
		return
	}
	if err := validateMCPConnection(req.Transport, req.Connection); err != nil {
		writeValidation(w, err.Error())
		return
	}
	tools, err := mcpclient.TestConnection(r.Context(), req.Transport, req.Connection)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tools": tools, "count": len(tools)})
}

func (s *Server) testMCPServerSaved(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	m, err := s.store.GetMCPServer(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "MCP server")
		return
	}
	tools, err := mcpclient.TestConnection(r.Context(), m.Transport, m.Connection)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tools": tools, "count": len(tools)})
}

func validateMCPConnection(transport string, raw json.RawMessage) error {
	var c mcpclient.Connection
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &c); err != nil {
			return err
		}
	}
	switch transport {
	case "stdio":
		if len(c.Command) == 0 {
			return errValidation("stdio connection requires command[]")
		}
		if strings.TrimSpace(c.Command[0]) == "" {
			return errValidation("stdio command[0] is empty")
		}
	case "http", "sse":
		if strings.TrimSpace(c.URL) == "" {
			return errValidation("http/sse connection requires url")
		}
	}
	return nil
}

func normalizeMCPRoles(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`["worker"]`), nil
	}
	var roles []string
	if err := json.Unmarshal(raw, &roles); err != nil {
		return nil, errValidation("allowed_agent_roles must be a JSON array")
	}
	if len(roles) == 0 {
		return nil, errValidation("allowed_agent_roles must include at least one role")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(roles))
	for _, r := range roles {
		r = strings.ToLower(strings.TrimSpace(r))
		if !model.Contains(model.MCPAgentRoles, r) {
			return nil, errValidation("allowed_agent_roles may only contain planner, worker, reporter")
		}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	b, _ := json.Marshal(out)
	return b, nil
}

type errValidation string

func (e errValidation) Error() string { return string(e) }

var _ = uuid.Nil

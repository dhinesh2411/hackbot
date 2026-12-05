package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/scope"
)

func (s *Server) listToolDefinitions(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListToolDefinitions(r.Context())
	if err != nil {
		s.storeErr(w, err, "tool definitions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) listEngagementTools(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	items, err := s.store.ListEngagementTools(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "engagement tools")
		return
	}
	enabled := 0
	for _, it := range items {
		if it.Enabled {
			enabled++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": len(items), "enabled": enabled,
	})
}

type engagementToolsRequest struct {
	EnabledIDs []string `json:"enabled_ids"`
}

func (s *Server) setEngagementTools(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	var req engagementToolsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	ids := make([]uuid.UUID, 0, len(req.EnabledIDs))
	seen := map[uuid.UUID]bool{}
	for _, raw := range req.EnabledIDs {
		raw = strings.TrimSpace(raw)
		uid, err := uuid.Parse(raw)
		if err != nil {
			writeValidation(w, "enabled_ids contains an invalid UUID")
			return
		}
		if seen[uid] {
			continue
		}
		seen[uid] = true
		ids = append(ids, uid)
	}
	if err := s.store.SetEngagementTools(r.Context(), id, ids); err != nil {
		s.storeErr(w, err, "engagement tools")
		return
	}
	items, err := s.store.ListEngagementTools(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "engagement tools")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "enabled": len(ids)})
}

// scopePreview returns include/exclude counts and asset in/out status for the
// current stored scope. Used by task creation before a scan starts.
func (s *Server) scopePreview(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	engine, err := scope.Compile(eng.ScopeRules)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "invalid_scope", err.Error(), nil)
		return
	}
	var rules scope.Rules
	_ = json.Unmarshal(eng.ScopeRules, &rules)
	included := len(rules.AllowedDomains) + len(rules.AllowedCIDRs) + len(rules.AllowedPathPrefixes)
	excluded := len(rules.DeniedDomains) + len(rules.DeniedCIDRs) + len(rules.DeniedPathPrefixes)
	assets, err := s.store.ListAllAssets(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "assets")
		return
	}
	type assetScope struct {
		ID      uuid.UUID `json:"id"`
		Type    string    `json:"type"`
		Value   string    `json:"value"`
		InScope bool      `json:"in_scope"`
		Reason  string    `json:"reason"`
	}
	out := make([]assetScope, 0, len(assets))
	inCount := 0
	for _, a := range assets {
		t, perr := scope.Parse(assetTargetValue(a))
		item := assetScope{ID: a.ID, Type: a.Type, Value: a.Value}
		if perr != nil {
			item.Reason = perr.Error()
		} else {
			res := engine.Evaluate(t)
			item.InScope = res.Allowed
			item.Reason = res.Reason
			if res.Allowed {
				inCount++
			}
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"engagement_id": id,
		"included":      included,
		"excluded":      excluded,
		"empty":         included == 0,
		"assets_total":  len(out),
		"assets_in":     inCount,
		"assets_out":    len(out) - inCount,
		"assets":        out,
	})
}

func assetTargetValue(a model.Asset) string {
	v := strings.TrimSpace(a.Value)
	if a.Type == "service" && !strings.Contains(v, "://") && !strings.Contains(v, "/") {
		// Services are commonly stored as "host:port" or "host (product)".
		if i := strings.IndexAny(v, " \t("); i > 0 {
			v = v[:i]
		}
	}
	return v
}

package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/scope"
)

type engagementCreateRequest struct {
	Name            string          `json:"name"`
	ScopeRules      json.RawMessage `json:"scope_rules"`
	CoverageProfile string          `json:"coverage_profile"`
}

type engagementUpdateRequest struct {
	Name            *string          `json:"name"`
	ScopeRules      *json.RawMessage `json:"scope_rules"`
	CoverageProfile *string          `json:"coverage_profile"`
}

func (s *Server) createEngagement(w http.ResponseWriter, r *http.Request) {
	var req engagementCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 200 {
		writeValidation(w, "name is required (1-200 chars)")
		return
	}
	if _, err := scope.Compile(req.ScopeRules); err != nil {
		writeValidation(w, "scope_rules: "+err.Error())
		return
	}
	if req.CoverageProfile == "" {
		req.CoverageProfile = "standard"
	}
	if !model.Contains(model.CoverageProfiles, req.CoverageProfile) {
		writeValidation(w, "coverage_profile must be quick, standard or deep")
		return
	}
	e, err := s.store.CreateEngagement(r.Context(), name, req.ScopeRules, req.CoverageProfile)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

func (s *Server) listEngagements(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	items, total, err := s.store.ListEngagements(r.Context(), limit, offset)
	if err != nil {
		s.storeErr(w, err, "engagements")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (s *Server) getEngagement(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	e, err := s.store.GetEngagement(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) updateEngagement(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req engagementUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Name == nil && req.ScopeRules == nil && req.CoverageProfile == nil {
		writeValidation(w, "provide name, scope_rules and/or coverage_profile")
		return
	}
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" || len(trimmed) > 200 {
			writeValidation(w, "name must be 1-200 chars")
			return
		}
		req.Name = &trimmed
	}
	if req.ScopeRules != nil {
		if _, err := scope.Compile(*req.ScopeRules); err != nil {
			writeValidation(w, "scope_rules: "+err.Error())
			return
		}
	}
	if req.CoverageProfile != nil {
		p := strings.ToLower(strings.TrimSpace(*req.CoverageProfile))
		if !model.Contains(model.CoverageProfiles, p) {
			writeValidation(w, "coverage_profile must be quick, standard or deep")
			return
		}
		req.CoverageProfile = &p
	}
	e, err := s.store.UpdateEngagement(r.Context(), id, req.Name, req.ScopeRules, req.CoverageProfile)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) deleteEngagement(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if r.URL.Query().Get("confirm") != "true" {
		writeErr(w, http.StatusBadRequest, "confirm_required",
			"deleting an engagement cascades assets, tasks, findings and evidence; append ?confirm=true", nil)
		return
	}
	if err := s.store.DeleteEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type scopeCheckRequest struct {
	Target string `json:"target"`
	Port   *int   `json:"port"`
}

func (s *Server) scopeCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req scopeCheckRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	t, err := scope.Parse(req.Target)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	if req.Port != nil {
		if t.Prefix != nil {
			writeValidation(w, "port cannot be applied to a CIDR target")
			return
		}
		if *req.Port < 1 || *req.Port > 65535 {
			writeValidation(w, "port must be 1-65535")
			return
		}
		t.Port = *req.Port
	}
	e, err := s.store.GetEngagement(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	engine, err := scope.Compile(e.ScopeRules)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "invalid_scope", err.Error(), nil)
		return
	}
	res := engine.Evaluate(t)
	writeJSON(w, http.StatusOK, map[string]any{
		"target":     t.String(),
		"allowed":    res.Allowed,
		"reason":     res.Reason,
		"matched":    res.Matched,
		"engagement": e.ID,
	})
}

func (s *Server) coverage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	total, tested, err := s.store.AssetCoverageSummary(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "coverage")
		return
	}
	pct := 0.0
	if total > 0 {
		pct = float64(tested) / float64(total) * 100
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"engagement_id": id,
		"total":         total,
		"tested":        tested,
		"untested":      total - tested,
		"percent":       pct,
	})
}

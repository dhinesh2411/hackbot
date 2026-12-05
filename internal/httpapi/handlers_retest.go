package httpapi

import (
	"net/http"

	"github.com/dhinesh2411/hackbot/internal/store"
)

func (s *Server) retestFinding(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if s.runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner_unavailable", "agent runner is not configured", nil)
		return
	}
	finding, err := s.store.GetFinding(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "finding")
		return
	}
	role := roleFrom(r.Context())
	if role == "patch" && finding.Status != "patched" {
		writeErr(w, http.StatusConflict, "invalid_transition",
			"patch team can request a retest only after status patched", nil)
		return
	}
	rt, err := s.runner.RetestFinding(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "finding")
		return
	}
	if role == "patch" || finding.Status == "patched" {
		status := "retest_requested"
		_, _ = s.store.UpdateFinding(r.Context(), id, store.FindingUpdate{Status: &status})
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"retest_id": rt.ID, "status": rt.Status, "finding_id": rt.FindingID,
	})
}

func (s *Server) listFindingRetests(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetFinding(r.Context(), id); err != nil {
		s.storeErr(w, err, "finding")
		return
	}
	items, err := s.store.ListRetests(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "retests")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: int64(len(items)), Limit: len(items), Offset: 0})
}

func (s *Server) getRetest(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	rt, err := s.store.GetRetest(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "retest")
		return
	}
	writeJSON(w, http.StatusOK, rt)
}

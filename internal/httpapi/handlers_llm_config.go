package httpapi

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/store"
)

type taskLLMPutRequest struct {
	PlannerProfileID      *uuid.UUID  `json:"planner_llm_profile_id"`
	WorkerProfileID       *uuid.UUID  `json:"worker_llm_profile_id"`
	ReporterProfileID     *uuid.UUID  `json:"reporter_llm_profile_id"`
	WorkerProfiles        []uuid.UUID `json:"worker_profiles"`
	WorkerRotationEnabled bool        `json:"worker_rotation_enabled"`
}

func (s *Server) getTaskLLM(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	cfg, err := s.store.GetTaskLLMConfig(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) putTaskLLM(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req taskLLMPutRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	// Validate every referenced profile exists and is enabled.
	seen := map[uuid.UUID]bool{}
	check := func(pid *uuid.UUID) bool {
		if pid == nil {
			return true
		}
		if seen[*pid] {
			return true
		}
		p, err := s.store.GetProfile(r.Context(), *pid)
		if err != nil {
			s.storeErr(w, err, "llm profile")
			return false
		}
		if !p.Enabled {
			writeValidation(w, "llm profile "+p.Name+" is disabled")
			return false
		}
		seen[*pid] = true
		return true
	}
	if !check(req.PlannerProfileID) || !check(req.WorkerProfileID) || !check(req.ReporterProfileID) {
		return
	}
	ordered := make([]uuid.UUID, 0, len(req.WorkerProfiles))
	listSeen := map[uuid.UUID]bool{}
	for _, pid := range req.WorkerProfiles {
		if pid == uuid.Nil || listSeen[pid] {
			continue
		}
		p := pid
		if !check(&p) {
			return
		}
		listSeen[pid] = true
		ordered = append(ordered, pid)
	}
	if len(ordered) > 8 {
		writeValidation(w, "at most 8 worker profiles")
		return
	}
	if err := s.store.SetTaskLLMConfig(r.Context(), id, store.TaskLLMSet{
		Planner: req.PlannerProfileID, Worker: req.WorkerProfileID, Reporter: req.ReporterProfileID,
		WorkerProfiles: ordered, WorkerRotationEnabled: req.WorkerRotationEnabled,
	}); err != nil {
		s.storeErr(w, err, "task llm config")
		return
	}
	cfg, err := s.store.GetTaskLLMConfig(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

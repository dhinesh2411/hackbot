package httpapi

import (
	"net/http"
	"strings"

	"github.com/dhinesh2411/hackbot/internal/model"
)

func (s *Server) getSkillPolicy(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	p, err := s.store.GetSkillPolicy(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "skill policy")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

type skillPolicyRequest struct {
	Mode        string   `json:"mode"`
	MaxWorker   int      `json:"max_worker"`
	MaxPlanner  int      `json:"max_planner"`
	MaxReporter int      `json:"max_reporter"`
	MaxChars    int      `json:"max_chars"`
	Include     []string `json:"include"`
	Exclude     []string `json:"exclude"`
}

func (s *Server) putSkillPolicy(w http.ResponseWriter, r *http.Request) {
	if roleFrom(r.Context()) != "admin" && roleFrom(r.Context()) != "offense" {
		writeErr(w, http.StatusForbidden, "forbidden", "offense/admin may write skill policy", nil)
		return
	}
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	var req skillPolicyRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	if req.Mode == "" {
		req.Mode = "manual"
	}
	if !model.Contains([]string{"manual", "auto", "off"}, req.Mode) {
		writeValidation(w, "mode must be manual, auto or off")
		return
	}
	if req.MaxWorker == 0 {
		req.MaxWorker = 6
	}
	if req.MaxPlanner == 0 {
		req.MaxPlanner = 2
	}
	if req.MaxReporter == 0 {
		req.MaxReporter = 2
	}
	if req.MaxChars == 0 {
		req.MaxChars = 40000
	}
	if req.MaxWorker < 1 || req.MaxWorker > 100 || req.MaxPlanner < 1 || req.MaxPlanner > 100 ||
		req.MaxReporter < 1 || req.MaxReporter > 100 || req.MaxChars < 1000 || req.MaxChars > 200000 {
		writeValidation(w, "caps are out of range")
		return
	}
	if len(req.Include) > 100 || len(req.Exclude) > 100 {
		writeValidation(w, "include/exclude supports at most 100 entries")
		return
	}
	for _, list := range [][]string{req.Include, req.Exclude} {
		for _, v := range list {
			if len(strings.TrimSpace(v)) == 0 || len(v) > 120 {
				writeValidation(w, "include/exclude entries must be 1-120 chars")
				return
			}
		}
	}
	if req.Include == nil {
		req.Include = []string{}
	}
	if req.Exclude == nil {
		req.Exclude = []string{}
	}
	p, err := s.store.UpsertSkillPolicy(r.Context(), model.SkillPolicy{
		EngagementID: id, Mode: req.Mode,
		MaxWorker: req.MaxWorker, MaxPlanner: req.MaxPlanner, MaxReporter: req.MaxReporter,
		MaxChars: req.MaxChars, Include: req.Include, Exclude: req.Exclude,
	})
	if err != nil {
		s.storeErr(w, err, "skill policy")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

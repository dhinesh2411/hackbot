package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/dhinesh2411/hackbot/internal/arsenal"
	"github.com/dhinesh2411/hackbot/internal/attack"
	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/orchestrator"
	"github.com/dhinesh2411/hackbot/internal/store"
)

func (s *Server) startTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if s.runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner_unavailable", "agent runner is not configured", nil)
		return
	}
	task, err := s.store.GetTask(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	if task.RedTeamActivityID != nil {
		act, aerr := s.store.GetRedTeamActivity(r.Context(), *task.RedTeamActivityID)
		if aerr != nil {
			s.storeErr(w, aerr, "red team activity")
			return
		}
		if act.Status != "active" {
			if task.ApprovalMode != "auto" {
				writeErr(w, http.StatusConflict, "activity_not_active",
					"red-team activity "+act.Name+" is "+act.Status+"; set it to active before starting linked tasks", nil)
				return
			}
			// Full-auto competition mode: nothing may ask a human. Promote a
			// draft/approved/paused activity to active, filling a system
			// authorization reference and a default phase plan when missing.
			// The scope gate and approval-mode gate still apply to every tool.
			if act.Status == "complete" || act.Status == "archived" {
				writeErr(w, http.StatusConflict, "activity_not_active",
					"red-team activity "+act.Name+" is "+act.Status+"; full-auto only auto-activates draft, approved or paused activities", nil)
				return
			}
			updated, uerr := s.activateForFullAuto(r.Context(), act)
			if uerr != nil {
				s.storeErr(w, uerr, "red team activity")
				return
			}
			s.log.Warn("full-auto activated red-team activity", "task_id", id, "activity_id", updated.ID, "status", updated.Status)
		}
	}
	// Fast coverage triage: mark clearly non-applicable matrix cells as
	// inconclusive before the planner reads the matrix. This never claims a
	// class is clean and never overwrites a real test.
	if eng, err := s.store.GetEngagement(r.Context(), task.EngagementID); err == nil {
		if res, terr := s.triageEngagementCoverage(r.Context(), eng); terr != nil {
			s.log.Warn("coverage triage on start", "task_id", id, "err", terr)
		} else {
			s.log.Info("coverage triage on start", "task_id", id,
				"profile", eng.CoverageProfile, "inserted", res["inserted"], "candidates", res["candidates"])
		}
	}
	if err := s.runner.Start(id); err != nil {
		switch {
		case errors.Is(err, orchestrator.ErrAlreadyRunning):
			writeErr(w, http.StatusConflict, "already_running", err.Error(), nil)
		case errors.Is(err, store.ErrNotFound):
			writeErr(w, http.StatusNotFound, "not_found", "task not found", nil)
		default:
			writeErr(w, http.StatusBadRequest, "start_failed", err.Error(), nil)
		}
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"task_id": id, "status": "starting"})
}

func (s *Server) stopTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if s.runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner_unavailable", "agent runner is not configured", nil)
		return
	}
	if err := s.runner.Stop(id); err != nil {
		switch {
		case errors.Is(err, orchestrator.ErrNotRunning):
			writeErr(w, http.StatusConflict, "not_running", err.Error(), nil)
		default:
			writeErr(w, http.StatusBadRequest, "stop_failed", err.Error(), nil)
		}
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"task_id": id, "status": "stopping"})
}

func (s *Server) taskUsage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	task, err := s.store.GetTask(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	items, err := s.store.ListUsage(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "usage")
		return
	}
	tokens, turns, err := s.store.SumUsage(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "usage")
		return
	}
	unlimited := task.BudgetTokens == 0 && task.BudgetTurns == 0
	var remTokens any
	var remTurns any
	if task.BudgetTokens > 0 {
		remTokens = task.BudgetTokens - tokens
	}
	if task.BudgetTurns > 0 {
		remTurns = int64(task.BudgetTurns) - turns
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"task_id": id,
		"items":   items,
		"totals":  map[string]any{"tokens": tokens, "turns": turns},
		"budget": map[string]any{
			"tokens": task.BudgetTokens, "turns": task.BudgetTurns,
			"remaining_tokens": remTokens, "remaining_turns": remTurns,
			"unlimited": unlimited,
		},
	})
}

func (s *Server) taskOpenCodeConfig(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	role := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("role")))
	if role == "" {
		role = "planner"
	}
	if role != "planner" && role != "worker" && role != "reporter" {
		writeValidation(w, "role must be planner, worker or reporter")
		return
	}
	if s.runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner_unavailable", "agent runner is not configured", nil)
		return
	}
	modelRef, cfg, err := s.runner.PreviewConfig(r.Context(), id, role)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "config_preview_failed", err.Error(), nil)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"task_id": id,
		"role":    role,
		"model":   modelRef,
		"config":  json.RawMessage(cfg),
		"plugin":  ".opencode/plugins/hackbot/index.js",
		"note":    "API keys are redacted. The plugin and MCP-free permissions are part of every session.",
	})
}

func (s *Server) pauseTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if s.runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner_unavailable", "agent runner is not configured", nil)
		return
	}
	if err := s.runner.Pause(id); err != nil {
		if errors.Is(err, orchestrator.ErrNotRunning) {
			writeErr(w, http.StatusConflict, "not_running", err.Error(), nil)
			return
		}
		writeErr(w, http.StatusBadRequest, "pause_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"task_id": id, "status": "pausing"})
}

// activateForFullAuto promotes an activity to active without a human prompt.
// It only fills missing authorization/plan fields; an explicit authorisation
// reference and phase plan are preserved.
func (s *Server) activateForFullAuto(ctx context.Context, act *model.RedTeamActivity) (*model.RedTeamActivity, error) {
	u := store.RedTeamUpdate{}
	if strings.TrimSpace(act.AuthorizationRef) == "" {
		v := "FULL-AUTO (competition mode)"
		u.AuthorizationRef = &v
	}
	if len(strings.TrimSpace(string(act.Phases))) == 0 || strings.TrimSpace(string(act.Phases)) == "[]" {
		raw, err := defaultRedTeamPhases(act.Objective, act.AdversaryProfile)
		if err != nil {
			return nil, err
		}
		u.Phases = &raw
	}
	active := "active"
	u.Status = &active
	return s.store.UpdateRedTeamActivity(ctx, act.ID, u)
}

// defaultRedTeamPhases builds a deterministic 7-phase plan using the bundled
// adversary templates and arsenal recommendations. Used only by full-auto
// activation of an empty activity.
func defaultRedTeamPhases(objective, profile string) (json.RawMessage, error) {
	if strings.TrimSpace(objective) == "" {
		objective = "Authorized red-team objective"
	}
	tmpl := arsenal.MatchTemplate(profile)
	phases := make([]model.RedTeamPhase, 0, len(attack.Stages))
	for _, stage := range attack.Stages {
		pt := arsenal.PhaseTemplate{}
		for _, candidate := range tmpl.Phases {
			if candidate.Phase == stage {
				pt = candidate
				break
			}
		}
		ids := []string{}
		for _, id := range pt.Techniques {
			if _, ok := attack.Lookup(id); ok {
				ids = append(ids, id)
			}
		}
		goal := objective + " — " + strings.ReplaceAll(stage, "_", " ")
		if pt.Goal != "" {
			goal = objective + " — " + pt.Goal
		}
		tools := []string{}
		seen := map[string]bool{}
		for _, slug := range pt.ToolSlugs {
			if _, ok := arsenal.Get(slug); ok && !seen[slug] && len(tools) < 6 {
				seen[slug] = true
				tools = append(tools, slug)
			}
		}
		for _, item := range arsenal.Recommend(stage, 12) {
			if !seen[item.Slug] && len(tools) < 6 {
				seen[item.Slug] = true
				tools = append(tools, item.Slug)
			}
		}
		phases = append(phases, model.RedTeamPhase{
			Phase: stage, Goal: goal, TechniqueIDs: ids, ToolSlugs: tools, Status: "planned",
		})
	}
	raw, err := json.Marshal(phases)
	if err != nil {
		return nil, fmt.Errorf("build default phases: %w", err)
	}
	return raw, nil
}

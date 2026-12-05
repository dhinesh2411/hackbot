package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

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

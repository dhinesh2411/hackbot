package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

func (s *Server) listToolCalls(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	s.listToolCallsFiltered(w, r, store.ToolCallFilter{TaskID: &taskID})
}

func (s *Server) listSessionToolCalls(w http.ResponseWriter, r *http.Request) {
	sessionID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetSession(r.Context(), sessionID); err != nil {
		s.storeErr(w, err, "session")
		return
	}
	s.listToolCallsFiltered(w, r, store.ToolCallFilter{SessionID: &sessionID})
}

func (s *Server) listToolCallsFiltered(w http.ResponseWriter, r *http.Request, f store.ToolCallFilter) {
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	status, err := queryOneOf(r, "status", model.ToolStatuses...)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	f.Status, f.Limit, f.Offset = status, limit, offset
	items, total, err := s.store.ListToolCalls(r.Context(), f)
	if err != nil {
		s.storeErr(w, err, "tool calls")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (s *Server) getToolCall(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	d, err := s.store.GetToolCallDetail(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "tool call")
		return
	}
	writeJSON(w, http.StatusOK, d)
}

type toolCallResultRequest struct {
	Status     string          `json:"status"`
	Output     json.RawMessage `json:"output"`
	Error      string          `json:"error"`
	EvidenceID *uuid.UUID      `json:"evidence_id"`
}

// updateToolCallResult is how the opencode bridge reports execution outcome.
func (s *Server) updateToolCallResult(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req toolCallResultRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status != "running" && req.Status != "completed" && req.Status != "failed" {
		writeValidation(w, "status must be running, completed or failed")
		return
	}
	if len(req.Error) > 4000 {
		writeValidation(w, "error must be <= 4000 chars")
		return
	}
	tc, err := s.store.GetToolCall(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "tool call")
		return
	}
	switch tc.Status {
	case "scope_blocked", "denied":
		writeErr(w, http.StatusConflict, "call_not_executable", "tool call was not approved and cannot be executed", nil)
		return
	case "completed", "failed":
		writeErr(w, http.StatusConflict, "call_terminal", "tool call already finished", nil)
		return
	}
	if !tc.Approved {
		writeErr(w, http.StatusConflict, "not_approved", "tool call has not been approved yet", nil)
		return
	}
	if req.Status == "running" && tc.Status != "approved" && tc.Status != "running" {
		writeErr(w, http.StatusConflict, "invalid_transition", "cannot start from status "+tc.Status, nil)
		return
	}
	updated, err := s.store.CompleteToolCall(r.Context(), id, req.Status, req.Output, req.Error, req.EvidenceID)
	if err != nil {
		s.storeErr(w, err, "tool call")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

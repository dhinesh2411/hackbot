package httpapi

import (
	"net/http"
	"strings"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

func (s *Server) listApprovals(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status == "" {
		status = "pending"
	}
	if status != "all" && !model.Contains(model.Decisions, status) {
		writeValidation(w, "status must be pending, approved, denied, expired or all")
		return
	}
	if status == "all" {
		status = ""
	}
	engagementID, err := queryUUID(r, "engagement_id")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	taskID, err := queryUUID(r, "task_id")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	items, total, err := s.store.ListApprovals(r.Context(), store.ApprovalFilter{
		Status: status, EngagementID: engagementID, TaskID: taskID, Limit: limit, Offset: offset,
	})
	if err != nil {
		s.storeErr(w, err, "approvals")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (s *Server) listTaskApprovals(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status == "" {
		status = "pending"
	}
	if status != "all" && !model.Contains(model.Decisions, status) {
		writeValidation(w, "status must be pending, approved, denied, expired or all")
		return
	}
	if status == "all" {
		status = ""
	}
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	items, total, err := s.store.ListApprovals(r.Context(), store.ApprovalFilter{
		Status: status, TaskID: &taskID, Limit: limit, Offset: offset,
	})
	if err != nil {
		s.storeErr(w, err, "approvals")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (s *Server) getApproval(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	it, err := s.store.GetApproval(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "approval")
		return
	}
	writeJSON(w, http.StatusOK, it)
}

type decisionRequest struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func (s *Server) decideApproval(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req decisionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Decision = strings.ToLower(strings.TrimSpace(req.Decision))
	switch req.Decision {
	case "approve":
		req.Decision = "approved"
	case "deny":
		req.Decision = "denied"
	case "approved", "denied":
		// legacy / phase-1 alias
	default:
		writeValidation(w, "decision must be approve or deny")
		return
	}
	if len(req.Reason) > 2000 {
		writeValidation(w, "reason must be <= 2000 chars")
		return
	}
	it, err := s.store.DecideApproval(r.Context(), id, req.Decision,
		strings.TrimSpace(req.Reason), userFrom(r.Context()))
	if err != nil {
		s.storeErr(w, err, "approval")
		return
	}
	s.broker.Publish(Event{
		Type: "approval.decided", TaskID: &it.TaskID, EngagementID: &it.EngagementID, Data: it,
	})
	writeJSON(w, http.StatusOK, it)
}

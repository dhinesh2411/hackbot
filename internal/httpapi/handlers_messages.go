package httpapi

import (
	"net/http"
	"strings"
)

type messageCreateRequest struct {
	Content string `json:"content"`
}

func (s *Server) listMessages(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	limit, err := queryInt(r, "limit", 200)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	items, err := s.store.ListTaskMessages(r.Context(), taskID, limit)
	if err != nil {
		s.storeErr(w, err, "messages")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: int64(len(items)), Limit: limit, Offset: 0})
}

func (s *Server) createMessage(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	task, err := s.store.GetTask(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	var req messageCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" || len(content) > 100000 {
		writeValidation(w, "content must be 1-100000 chars")
		return
	}
	m, err := s.store.AddTaskMessage(r.Context(), taskID, "human", content)
	if err != nil {
		s.storeErr(w, err, "message")
		return
	}
	s.broker.Publish(Event{Type: "message.created", TaskID: &taskID, EngagementID: &task.EngagementID, Data: m})
	writeJSON(w, http.StatusCreated, m)
}

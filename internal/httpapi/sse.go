package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
)

func (s *Server) streamApprovalEvents(w http.ResponseWriter, r *http.Request) {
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
	s.serveSSE(w, r, engagementID, taskID)
}

func (s *Server) streamTaskEvents(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	s.serveSSE(w, r, nil, &taskID)
}

func (s *Server) serveSSE(w http.ResponseWriter, r *http.Request, engagementID, taskID *uuid.UUID) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming_unsupported", "response writer cannot stream", nil)
		return
	}
	lastID := requestLastEventID(r)
	ch, replay, cancel := s.broker.SubscribeFrom(engagementID, taskID, lastID)
	defer cancel()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeEvent := func(id uint64, typ string, payload any) bool {
		b, err := json.Marshal(payload)
		if err != nil {
			return true // skip malformed payload, keep stream alive
		}
		if id > 0 {
			if _, err := fmt.Fprintf(w, "id: %d\n", id); err != nil {
				return false
			}
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if _, err := fmt.Fprint(w, "retry: 3000\n\n"); err != nil {
		return
	}
	hello := map[string]any{"time": time.Now().UTC()}
	if engagementID != nil {
		hello["engagement_id"] = *engagementID
	}
	if taskID != nil {
		hello["task_id"] = *taskID
	}
	if !writeEvent(0, "hello", hello) {
		return
	}
	for _, ev := range replay {
		if !writeEvent(ev.ID, ev.Type, ev) {
			return
		}
	}

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if !writeEvent(ev.ID, ev.Type, ev) {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func requestLastEventID(r *http.Request) uint64 {
	raw := r.URL.Query().Get("last_event_id")
	if raw == "" {
		raw = r.Header.Get("Last-Event-ID")
	}
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

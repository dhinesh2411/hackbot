package httpapi

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/dhinesh2411/hackbot/internal/logbuf"
	"github.com/dhinesh2411/hackbot/internal/store"
)

func parseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func (s *Server) logFilter(r *http.Request) (logbuf.Filter, bool, error) {
	f := logbuf.Filter{
		MinLevel: parseLogLevel(r.URL.Query().Get("level")),
		Query:    strings.TrimSpace(r.URL.Query().Get("q")),
	}
	taskID, err := queryUUID(r, "task_id")
	if err != nil {
		return f, false, err
	}
	if taskID != nil {
		f.TaskIDs = map[string]bool{taskID.String(): true}
	}
	engID, err := queryUUID(r, "engagement_id")
	if err != nil {
		return f, false, err
	}
	if engID != nil {
		f.EngagementID = engID.String()
		tasks, _, err := s.store.ListTasks(r.Context(), store.TaskFilter{EngagementID: engID, Limit: 500})
		if err != nil {
			return f, false, err
		}
		f.TaskIDs = map[string]bool{}
		for _, t := range tasks {
			f.TaskIDs[t.ID.String()] = true
		}
	}
	return f, true, nil
}

func (s *Server) listLogs(w http.ResponseWriter, r *http.Request) {
	if s.logs == nil {
		writeErr(w, http.StatusServiceUnavailable, "logs_unavailable", "log buffer is not configured", nil)
		return
	}
	limit, err := queryInt(r, "limit", 300)
	if err != nil || limit < 1 || limit > 2000 {
		writeValidation(w, "limit must be between 1 and 2000")
		return
	}
	f, ok, err := s.logFilter(r)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	if !ok {
		return
	}
	entries := s.logs.Snapshot(limit, f)
	writeJSON(w, http.StatusOK, map[string]any{"items": entries, "total": len(entries)})
}

func (s *Server) streamLogs(w http.ResponseWriter, r *http.Request) {
	if s.logs == nil {
		writeErr(w, http.StatusServiceUnavailable, "logs_unavailable", "log buffer is not configured", nil)
		return
	}
	f, ok, err := s.logFilter(r)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	if !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming_unsupported", "cannot stream", nil)
		return
	}
	lastID := requestLastEventID(r)
	ch, replay, cancel := s.logs.SubscribeFrom(lastID)
	defer cancel()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "retry: 3000\n\n")
	hello, _ := json.Marshal(map[string]any{"time": time.Now().UTC()})
	fmt.Fprintf(w, "event: hello\ndata: %s\n\n", hello)
	flusher.Flush()
	for _, e := range replay {
		if !logEntryMatches(f, e) {
			continue
		}
		b, err := json.Marshal(e)
		if err != nil {
			continue
		}
		if _, err := fmt.Fprintf(w, "id: %d\nevent: log\ndata: %s\n\n", e.Seq, b); err != nil {
			return
		}
		flusher.Flush()
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			if !logEntryMatches(f, e) {
				continue
			}
			b, err := json.Marshal(e)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: log\ndata: %s\n\n", e.Seq, b); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// logEntryMatches reuses the buffer filter for streamed entries (the buffer's
// match method is unexported).
func logEntryMatches(f logbuf.Filter, e logbuf.Entry) bool {
	// Snapshot with a single-entry buffer would be wasteful; duplicate the small
	// filter here via a temporary buffer is also awkward. Implement directly.
	return logbuf.Matches(f, e)
}

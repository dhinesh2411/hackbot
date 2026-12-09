package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dhinesh2411/hackbot/internal/h1brain"
)

// h1Search searches the optional local disclosed-report database.
func (s *Server) h1Search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) < 2 {
		writeValidation(w, "q must be at least 2 characters")
		return
	}
	limit := 5
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 20 {
			writeValidation(w, "limit must be 1-20")
			return
		}
		limit = n
	}
	if s.h1 == nil || !s.h1.Enabled() {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "items": []any{}, "query": q})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	items, err := s.h1.Search(ctx, q, limit)
	if errors.Is(err, h1brain.ErrUnavailable) {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "items": []any{}, "query": q})
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "h1_search_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "items": items, "query": q})
}

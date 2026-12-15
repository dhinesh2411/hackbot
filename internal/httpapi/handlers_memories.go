package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

func (s *Server) listMemories(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	items, err := s.store.ListMemories(r.Context(), id, 100)
	if err != nil {
		s.storeErr(w, err, "memories")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: int64(len(items)), Limit: len(items), Offset: 0})
}

type memoryCreateRequest struct {
	Kind    string          `json:"kind"`
	Title   string          `json:"title"`
	Content string          `json:"content"`
	Tags    json.RawMessage `json:"tags"`
}

func (s *Server) createMemory(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	var req memoryCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
	if req.Kind == "" {
		req.Kind = "note"
	}
	if !model.Contains([]string{"note", "blocker", "technique", "finding", "retest"}, req.Kind) {
		writeValidation(w, "kind must be note, blocker, technique, finding or retest")
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	req.Content = strings.TrimSpace(req.Content)
	if req.Content == "" || len(req.Content) > 20000 {
		writeValidation(w, "content is required (1-20000 chars)")
		return
	}
	if req.Title == "" {
		req.Title = req.Content
	}
	if len(req.Title) > 300 {
		writeValidation(w, "title must be <= 300 chars")
		return
	}
	if len(req.Tags) == 0 {
		req.Tags = json.RawMessage("[]")
	}
	m, err := s.store.AddMemory(r.Context(), store.MemoryParams{
		EngagementID: id, Kind: req.Kind, Title: req.Title, Content: req.Content,
		Tags: req.Tags, CreatedBy: userFrom(r.Context()),
	})
	if err != nil {
		s.storeErr(w, err, "memory")
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

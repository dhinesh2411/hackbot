package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type oobCreateRequest struct {
	Label    string `json:"label"`
	TTLHours int    `json:"ttl_hours"`
}

type oobListResponse struct {
	Tokens []model.OOBToken `json:"tokens"`
	Hits   []model.OOBHit   `json:"hits"`
}

func (s *Server) oobBaseURL(r *http.Request) string {
	if s.cfg.OOBBaseURL != "" {
		return s.cfg.OOBBaseURL
	}
	if s.cfg.APIURL != "" {
		return s.cfg.APIURL
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// createOOBToken mints a callback token for a task.
func (s *Server) createOOBToken(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	var req oobCreateRequest
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &req) {
			return
		}
	}
	req.Label = strings.TrimSpace(req.Label)
	if len(req.Label) > 120 {
		writeValidation(w, "label must be <= 120 chars")
		return
	}
	ttl := 24 * time.Hour
	if req.TTLHours > 0 {
		if req.TTLHours > 168 {
			writeValidation(w, "ttl_hours must be 1-168")
			return
		}
		ttl = time.Duration(req.TTLHours) * time.Hour
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "token generation failed", nil)
		return
	}
	token := "hb" + hex.EncodeToString(raw)
	expires := time.Now().Add(ttl)
	t, err := s.store.CreateOOBToken(r.Context(), taskID, token, req.Label, &expires)
	if err != nil {
		s.storeErr(w, err, "oob token")
		return
	}
	t.URL = s.oobBaseURL(r) + "/oob/" + t.Token
	writeJSON(w, http.StatusCreated, t)
}

// listOOB returns tokens and recent hits for a task.
func (s *Server) listOOB(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	tokens, err := s.store.ListOOBTokens(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "oob tokens")
		return
	}
	base := s.oobBaseURL(r)
	for i := range tokens {
		tokens[i].URL = base + "/oob/" + tokens[i].Token
	}
	hits, err := s.store.ListOOBHits(r.Context(), taskID, 100)
	if err != nil {
		s.storeErr(w, err, "oob hits")
		return
	}
	writeJSON(w, http.StatusOK, oobListResponse{Tokens: tokens, Hits: hits})
}

// oobCallback is the public, unauthenticated callback endpoint. The token is
// the capability; unknown or expired tokens get a 404/410.
func (s *Server) oobCallback(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	if len(token) < 8 || len(token) > 80 {
		http.NotFound(w, r)
		return
	}
	rec, err := s.store.GetOOBTokenByToken(r.Context(), token)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if rec.ExpiresAt != nil && time.Now().After(*rec.ExpiresAt) {
		http.Error(w, "token expired", http.StatusGone)
		return
	}
	body := ""
	if r.Body != nil {
		limited := http.MaxBytesReader(w, r.Body, 256*1024)
		b, _ := io.ReadAll(limited)
		body = string(b)
	}
	headers, _ := json.Marshal(r.Header)
	h, err := s.store.RecordOOBHit(r.Context(), rec.ID, r.Method, r.URL.Path, r.URL.RawQuery, headers, body, clientIP(r))
	if err != nil {
		s.log.Error("oob hit", "err", err, "token", token)
		http.Error(w, "store failed", http.StatusInternalServerError)
		return
	}
	s.log.Info("oob hit", "task_id", rec.TaskID, "hit_id", h.ID, "method", h.Method, "path", h.Path)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

// captureOOBEvidence turns a callback into a normal evidence row so it can be
// attached to a finding and pass the high/critical evidence threshold.
func (s *Server) captureOOBEvidence(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	hitID, ok := parseUUIDParam(w, r, "hitID")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	hit, err := s.store.GetOOBHitForTask(r.Context(), taskID, hitID)
	if err != nil {
		s.storeErr(w, err, "oob hit")
		return
	}
	full := s.oobBaseURL(r) + hit.Path
	if hit.Query != "" {
		full += "?" + hit.Query
	}
	reqBody, _ := json.Marshal(map[string]any{
		"method":  hit.Method,
		"url":     full,
		"headers": hit.Headers,
		"body":    hit.Body,
	})
	respBody, _ := json.Marshal(map[string]any{
		"status":  200,
		"headers": map[string]string{"content-type": "text/plain; charset=utf-8"},
		"body":    "ok\n",
	})
	status := http.StatusOK
	e, err := s.store.CreateEvidence(r.Context(), store.CreateEvidenceParams{
		TaskID: &taskID, Request: reqBody, Response: respBody,
		Method: hit.Method, URL: full, StatusCode: &status, Source: "oob",
	})
	if err != nil {
		s.storeErr(w, err, "evidence")
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

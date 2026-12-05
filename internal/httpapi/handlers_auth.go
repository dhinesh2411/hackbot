package httpapi

import (
	"net/http"
	"strings"
	"time"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type loginResponse struct {
	Token     string    `json:"token"`
	TokenType string    `json:"token_type"`
	ExpiresAt time.Time `json:"expires_at"`
	User      string    `json:"user"`
	Role      string    `json:"role"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.limiter.allowed(ip) {
		w.Header().Set("Retry-After", "60")
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many failed login attempts; retry later", nil)
		return
	}
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeValidation(w, "username and password are required")
		return
	}
	role := "admin"
	username := req.Username
	if u, err := s.store.AuthenticateUser(r.Context(), req.Username, req.Password); err == nil {
		role = u.Role
		username = u.Username
	} else if !s.auth.Authenticate(req.Username, req.Password) {
		s.limiter.fail(ip)
		writeErr(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password", nil)
		return
	}
	token, exp, err := s.auth.IssueWithRole(username, role, s.auth.TTL())
	if err != nil {
		s.log.Error("issue token", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal_error", "could not issue token", nil)
		return
	}
	s.limiter.reset(ip)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, loginResponse{
		Token: token, TokenType: "Bearer", ExpiresAt: exp, User: username, Role: role,
	})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"user": userFrom(r.Context()), "role": roleFrom(r.Context())})
}

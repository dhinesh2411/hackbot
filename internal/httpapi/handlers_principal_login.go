package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	principalsvc "github.com/dhinesh2411/hackbot/internal/principals"
)

// loginPrincipal performs a server-side login for a stored principal. The
// endpoint is service/admin only: offense workers call it through the plugin,
// but cannot read the resulting state or credentials from this response.
func (s *Server) loginPrincipal(w http.ResponseWriter, r *http.Request) {
	if roleFrom(r.Context()) != "admin" && userFrom(r.Context()) != "orchestrator" {
		writeErr(w, http.StatusForbidden, "forbidden", "only service/admin may perform principal login", nil)
		return
	}
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	p, err := s.store.GetPrincipal(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	var req struct {
		TaskID      *uuid.UUID `json:"task_id"`
		SessionID   *uuid.UUID `json:"session_id"`
		VerifyLogin *bool      `json:"verify_login"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	var taskID, sessionID uuid.UUID
	if req.TaskID != nil {
		t, err := s.store.GetTask(r.Context(), *req.TaskID)
		if err != nil || t.EngagementID != p.EngagementID {
			writeValidation(w, "task_id must belong to the principal engagement")
			return
		}
		taskID = *req.TaskID
	}
	if req.SessionID != nil {
		sessionID = *req.SessionID
	}
	verify := req.VerifyLogin != nil && *req.VerifyLogin
	ps, err := s.principalLogin.LoginWithOptions(r.Context(), id, taskID, sessionID, principalsvc.LoginOptions{VerifyLogin: verify})
	if err != nil {
		writePrincipalLoginError(w, err)
		return
	}
	writePrincipalLoginSession(w, ps)
}

func writePrincipalLoginError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, principalsvc.ErrRateLimited):
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many login attempts; try again later", nil)
	case errors.Is(err, principalsvc.ErrScopeDenied):
		writeErr(w, http.StatusForbidden, "scope_denied", "login_url is outside the engagement scope", nil)
	case errors.Is(err, principalsvc.ErrStrategyNotImplemented):
		writeErr(w, http.StatusNotImplemented, "strategy_not_implemented", "login strategy is not implemented", nil)
	case errors.Is(err, principalsvc.ErrLoginURLRequired):
		writeValidation(w, "login_url is required for this strategy")
	case errors.Is(err, principalsvc.ErrTOTPNotConfigured):
		writeValidation(w, "totp secret is not configured")
	case errors.Is(err, principalsvc.ErrUnresolvedPlaceholder):
		writeValidation(w, "login macro contains an unresolved placeholder")
	case errors.Is(err, principalsvc.ErrBrowserUnavailable):
		writeErr(w, http.StatusServiceUnavailable, "browser_unavailable", "browser bridge is not configured", nil)
	case errors.Is(err, principalsvc.ErrBlockedByUpstream):
		writeErr(w, http.StatusTooManyRequests, "upstream_blocked", "upstream login endpoint refused the attempt", nil)
	case errors.Is(err, principalsvc.ErrCredentialsUnavailable):
		writeValidation(w, "principal credentials are not configured")
	default:
		writeErr(w, http.StatusBadGateway, "login_failed", "principal login failed", nil)
	}
}

func writePrincipalLoginSession(w http.ResponseWriter, ps *model.PrincipalSession) {
	expires := ps.ExpiresAt
	if expires == nil {
		t := time.Now()
		expires = &t
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"session": map[string]any{
			"captured_at": ps.CapturedAt,
			"expires_at":  expires,
			"status":      ps.Status,
		},
	})
}

func (s *Server) listPrincipalLoginEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetPrincipal(r.Context(), id); err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeValidation(w, "limit must be a positive integer")
			return
		}
		limit = n
	}
	items, err := s.store.ListLoginEvents(r.Context(), id, limit)
	if err != nil {
		s.storeErr(w, err, "login events")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

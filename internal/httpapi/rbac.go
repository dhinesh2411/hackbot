package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

const ctxRole ctxKey = 2

func roleFrom(ctx context.Context) string {
	if v, ok := ctx.Value(ctxRole).(string); ok && v != "" {
		return v
	}
	return "admin" // legacy phase-1..4 tokens were single-operator admin
}

func (s *Server) authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublic(r) {
			next.ServeHTTP(w, r)
			return
		}
		role := roleFrom(r.Context())
		if !allowedForRole(role, r.Method, r.URL.Path) {
			writeErr(w, http.StatusForbidden, "forbidden", "role "+role+" cannot perform this action", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allowedForRole is the server-side route matrix. Field-level rules (DFIR notes,
// blue detected, patch status/assigned_to) are enforced in the handlers too.
func allowedForRole(role, method, path string) bool {
	if role == "admin" {
		return true
	}
	if path == "/api/me" || path == "/api/auth/login" || path == "/api/version" || path == "/api/healthz" {
		return true
	}
	if path == "/api/attack/techniques" {
		return true
	}
	if path == "/api/tool-definitions" {
		return (role == "offense" || role == "dfir") && method == http.MethodGet
	}
	if strings.HasPrefix(path, "/api/endpoints") {
		if method == http.MethodGet {
			return role == "offense" || role == "dfir"
		}
		return role == "offense"
	}
	if strings.HasPrefix(path, "/api/principals") {
		if method == http.MethodGet {
			return role == "offense" || role == "dfir"
		}
		return role == "offense"
	}
	if strings.HasPrefix(path, "/api/skills") || strings.HasPrefix(path, "/api/agent-definitions") {
		if method == http.MethodGet {
			return role == "offense" || role == "dfir"
		}
		return role == "offense"
	}
	if path == "/api/helper" {
		return method == http.MethodPost
	}
	if strings.HasPrefix(path, "/api/mcp-servers") {
		if method == http.MethodGet {
			return role == "offense" || role == "dfir"
		}
		return role == "offense"
	}
	if strings.HasPrefix(path, "/api/users") {
		return role == "dfir" && method == http.MethodGet
	}
	if strings.HasPrefix(path, "/api/audit") {
		return role == "dfir" && method == http.MethodGet
	}
	if strings.HasPrefix(path, "/api/logs") || path == "/api/operator/health" {
		return (role == "offense" || role == "dfir") && method == http.MethodGet
	}
	if strings.HasPrefix(path, "/api/approval-rules") {
		return role == "dfir" && method == http.MethodGet // read-only DFIR; admin writes
	}
	if strings.HasPrefix(path, "/api/approvals") {
		if role == "dfir" {
			return method == http.MethodGet
		}
		if role == "offense" {
			return method == http.MethodGet || method == http.MethodPost
		}
		return false
	}
	if strings.HasPrefix(path, "/api/llm-profiles") {
		if role == "dfir" {
			return method == http.MethodGet
		}
		return role == "offense"
	}
	if strings.HasPrefix(path, "/api/red-team/arsenal") || path == "/api/red-team/templates" {
		return (role == "offense" || role == "dfir") && method == http.MethodGet
	}
	if strings.HasPrefix(path, "/api/red-team-activities") {
		if method == http.MethodGet {
			return role == "offense" || role == "dfir"
		}
		return role == "offense"
	}
	if strings.HasPrefix(path, "/api/campaigns") {
		if role == "dfir" {
			return method == http.MethodGet
		}
		return role == "offense"
	}
	if strings.HasPrefix(path, "/api/tasks") {
		if role == "dfir" {
			if method == http.MethodGet {
				return true
			}
			// DFIR may only add incident_notes; the handler validates fields.
			return method == http.MethodPatch && isTaskObjectPath(path)
		}
		return role == "offense"
	}
	if strings.HasPrefix(path, "/api/sessions") || strings.HasPrefix(path, "/api/tool-calls") {
		return role == "offense" || (role == "dfir" && method == http.MethodGet)
	}
	if strings.HasPrefix(path, "/api/findings") {
		switch role {
		case "offense":
			return true
		case "dfir":
			return method == http.MethodGet || method == http.MethodPatch
		case "blue":
			return method == http.MethodGet || method == http.MethodPatch
		case "patch":
			if method == http.MethodGet || method == http.MethodPatch {
				return true
			}
			return method == http.MethodPost && strings.HasSuffix(path, "/retest")
		}
		return false
	}
	if strings.HasPrefix(path, "/api/retests") {
		return role == "offense" || (role == "dfir" || role == "patch") && method == http.MethodGet
	}
	if strings.HasPrefix(path, "/api/evidence") || strings.HasPrefix(path, "/api/replays") {
		if role == "offense" {
			return true
		}
		if method != http.MethodGet {
			return false
		}
		return role == "dfir" || role == "blue" || role == "patch"
	}
	if strings.HasPrefix(path, "/api/engagements") || strings.HasPrefix(path, "/api/assets") {
		if method == http.MethodGet {
			if strings.HasSuffix(path, "/report.md") || strings.HasSuffix(path, "/incident-timeline.md") || strings.HasSuffix(path, "/timeline.md") {
				return role == "dfir" || role == "offense"
			}
			return role == "dfir" || role == "blue" || role == "patch" || role == "offense"
		}
		return role == "offense"
	}
	if strings.HasPrefix(path, "/api/nodes") {
		if method == http.MethodPatch {
			return role == "dfir" || role == "blue" || role == "offense"
		}
		return false
	}
	if strings.HasPrefix(path, "/api/messages") {
		return role == "dfir" && method == http.MethodGet || role == "offense"
	}
	return false
}

func isTaskObjectPath(path string) bool {
	// /api/tasks/{uuid} only, not /start, /stop, /graph, etc.
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 3 || parts[0] != "api" || parts[1] != "tasks" {
		return false
	}
	_, err := uuid.Parse(parts[2])
	return err == nil
}

// auditWrites records every successful authenticated mutating API request.
// It intentionally stores no request body (provider keys/passwords never enter
// the audit table).
func (s *Server) auditWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublic(r) || r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		// The browser bridge calls this for every subresource; a normal audit
		// row would flood the audit table. Blocked requests get their own
		// tool_call/approval row and SSE event in browserScopeCheck instead.
		if strings.HasSuffix(r.URL.Path, "/browser-scope") {
			next.ServeHTTP(w, r)
			return
		}
		rw := &respWriter{ResponseWriter: w}
		next.ServeHTTP(rw, r)
		if rw.status == 0 {
			rw.status = http.StatusOK
		}
		if rw.status >= 300 || !strings.HasPrefix(r.URL.Path, "/api/") {
			return
		}
		role := roleFrom(r.Context())
		actor := userFrom(r.Context())
		rt, rid := auditResource(r.URL.Path)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.store.InsertAudit(ctx, actor, role, r.Method, r.URL.Path, rw.status, rt, rid, clientIP(r), nil); err != nil {
			s.log.Warn("audit write", "err", err, "path", r.URL.Path)
		}
	})
}

func auditResource(path string) (string, string) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 2 {
		return "", ""
	}
	rt := parts[1]
	if len(parts) >= 3 {
		if _, err := uuid.Parse(parts[2]); err == nil {
			return rt, parts[2]
		}
	}
	return rt, ""
}

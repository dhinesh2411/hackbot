package httpapi_test

import (
	"context"
	"net/http"
	"testing"
)

func makeEngagementWithScope(t *testing.T, e *env, name string, scope map[string]any) string {
	t.Helper()
	return str(e.expect(http.MethodPost, "/api/engagements", map[string]any{"name": name, "scope_rules": scope}, http.StatusCreated)["id"])
}
func makeTask(t *testing.T, e *env, engagementID string) string {
	t.Helper()
	return str(e.expect(http.MethodPost, "/api/tasks", map[string]any{"engagement_id": engagementID, "goal": "phase8c test", "approval_mode": "auto"}, http.StatusCreated)["id"])
}
func makeEvidence(t *testing.T, e *env, taskID string, req, resp map[string]any, url, method string, status int, principalID string) string {
	t.Helper()
	body := map[string]any{"task_id": taskID, "request": req, "response": resp, "method": method, "url": url, "status_code": status, "source": "tool"}
	if principalID != "" {
		body["principal_id"] = principalID
	}
	return str(e.expect(http.MethodPost, "/api/evidence", body, http.StatusCreated)["id"])
}
func makePrincipal(t *testing.T, e *env, engagementID, name string) string {
	t.Helper()
	return str(e.expect(http.MethodPost, "/api/engagements/"+engagementID+"/principals", map[string]any{"name": name, "role_label": "user", "auth_method": "form"}, http.StatusCreated)["id"])
}
func newEnvAs(t *testing.T, username, password, role string) *env {
	t.Helper()
	admin := newEnv(t)
	admin.expect(http.MethodPost, "/api/users", map[string]any{"username": username, "password": password, "role": role}, http.StatusCreated)
	e := &env{t: t, base: testBaseURL, http: &http.Client{}}
	out := e.expect(http.MethodPost, "/api/auth/login", map[string]any{"username": username, "password": password}, http.StatusOK)
	e.token = str(out["token"])
	return e
}

var _ = context.Background

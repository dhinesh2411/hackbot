package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func seededPrincipalSession(t *testing.T, e *env, eng, name string, state map[string]any) (string, map[string]any) {
	t.Helper()
	p := createLoginPrincipal(t, e, eng, map[string]any{"name": name})
	id := str(p["id"])
	e.expect(http.MethodPost, "/api/principals/"+id+"/session", map[string]any{"state": state}, http.StatusCreated)
	return id, p
}

func TestSessionRefreshMergesCookies(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1b1-refresh-merge")
	id, _ := seededPrincipalSession(t, e, eng, "refresh-merge", map[string]any{
		"cookies": []any{map[string]any{"name": "sid", "value": "old", "domain": "app.example.com", "path": "/", "expires": ""}},
		"headers": map[string]any{"X-Old": "1"},
		"storage": map[string]any{"origins": []any{map[string]any{"origin": "https://app.example.com", "localStorage": []any{map[string]any{"name": "k", "value": "v"}}}}},
	})
	out := e.expect(http.MethodPost, "/api/principals/"+id+"/session/refresh", map[string]any{
		"cookies": []any{
			map[string]any{"name": "sid", "value": "new", "domain": "app.example.com", "path": "/"},
			map[string]any{"name": "extra", "value": "x", "domain": "app.example.com", "path": "/"},
		},
		"headers": map[string]string{"X-New": "2"},
	}, http.StatusOK)
	if obj(out["session"])["status"] != "active" {
		t.Fatalf("refresh response: %#v", out)
	}
	raw := string(mustJSON(t, out))
	if strings.Contains(raw, "new") || strings.Contains(raw, "extra") || strings.Contains(raw, "X-New") {
		t.Fatalf("refresh response leaked state: %s", raw)
	}
	state := sessionStateMap(t, e, id)
	c := cookieByName(t, state, "sid")
	if c["value"] != "new" {
		t.Fatalf("rotated cookie: %#v", c)
	}
	cookieByName(t, state, "extra")
	headers, _ := state["headers"].(map[string]any)
	if headers["X-Old"] != "1" || headers["X-New"] != "2" {
		t.Fatalf("headers not merged: %#v", headers)
	}
}

func TestSessionRefreshDoesNotDropStorageState(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1b1-refresh-storage")
	storage := map[string]any{"origins": []any{map[string]any{
		"origin":       "https://app.example.com",
		"localStorage": []any{map[string]any{"name": "token", "value": "local-value"}},
	}}}
	id, _ := seededPrincipalSession(t, e, eng, "refresh-storage", map[string]any{
		"cookies": []any{}, "headers": map[string]any{}, "storage": storage,
	})
	e.expect(http.MethodPost, "/api/principals/"+id+"/session/refresh", map[string]any{
		"cookies": []any{map[string]any{"name": "sid", "value": "x", "domain": "app.example.com", "path": "/"}},
		"headers": map[string]string{"X-Test": "1"},
	}, http.StatusOK)
	state := sessionStateMap(t, e, id)
	got, _ := state["storage"].(map[string]any)
	origins, _ := got["origins"].([]any)
	if len(origins) != 1 {
		t.Fatalf("storage dropped: %#v", state["storage"])
	}
}

func TestSessionRefreshExpiryUpdate(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1b1-refresh-expiry")
	id, _ := seededPrincipalSession(t, e, eng, "refresh-expiry", map[string]any{
		"cookies": []any{map[string]any{"name": "sid", "value": "old", "domain": "app.example.com", "path": "/"}},
		"headers": map[string]any{}, "storage": map[string]any{"origins": []any{}},
	})
	expiry := time.Now().Add(90 * time.Second).UTC().Truncate(time.Second)
	out := e.expect(http.MethodPost, "/api/principals/"+id+"/session/refresh", map[string]any{
		"cookies": []any{map[string]any{
			"name": "sid", "value": "new", "domain": "app.example.com", "path": "/",
			"expires": expiry.Format(time.RFC3339),
		}},
	}, http.StatusOK)
	got := parseTimeField(t, obj(out["session"])["expires_at"])
	if d := got.Sub(expiry); d < -2*time.Second || d > 2*time.Second {
		t.Fatalf("expires_at = %s want ~%s (delta %s)", got, expiry, d)
	}
}

func TestSessionRefreshRBAC(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1b1-refresh-rbac")
	id, _ := seededPrincipalSession(t, e, eng, "refresh-rbac", map[string]any{
		"cookies": []any{map[string]any{"name": "sid", "value": "old", "domain": "app.example.com", "path": "/"}},
		"headers": map[string]any{}, "storage": map[string]any{},
	})
	for _, role := range []string{"offense", "dfir"} {
		u := newEnvAs(t, "refresh-"+role, "pass-"+role, role)
		u.expect(http.MethodPost, "/api/principals/"+id+"/session/refresh", map[string]any{
			"cookies": []any{map[string]any{"name": "sid", "value": "bad", "domain": "app.example.com", "path": "/"}},
		}, http.StatusForbidden)
	}
}

func TestSessionRefreshDeletesCookie(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1b1-refresh-delete")
	id, _ := seededPrincipalSession(t, e, eng, "refresh-delete", map[string]any{
		"cookies": []any{map[string]any{"name": "sid", "value": "old", "domain": "app.example.com", "path": "/"}},
		"headers": map[string]any{}, "storage": map[string]any{},
	})
	e.expect(http.MethodPost, "/api/principals/"+id+"/session/refresh", map[string]any{
		"cookies": []any{map[string]any{
			"name": "sid", "value": "", "domain": "app.example.com", "path": "/", "max_age": 0,
		}},
	}, http.StatusOK)
	state := sessionStateMap(t, e, id)
	if raw, _ := state["cookies"].([]any); len(raw) != 0 {
		t.Fatalf("deleted cookie remained: %#v", raw)
	}
}

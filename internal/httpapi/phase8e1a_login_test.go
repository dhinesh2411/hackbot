package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// loginScope returns an engagement scope that permits exactly one httptest
// server (127.0.0.1 on its ephemeral port).
func loginScope(t *testing.T, rawURL string) map[string]any {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	_, p, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(p)
	return map[string]any{
		"allowed_domains": []string{},
		"allowed_cidrs":   []string{"127.0.0.1/32"},
		"allowed_ports":   []int{port},
		"allowed_schemes": []string{"http"},
	}
}

func createLoginPrincipal(t *testing.T, e *env, eng string, body map[string]any) map[string]any {
	t.Helper()
	base := map[string]any{
		"name": "login-user", "username": "alice@example.com", "password": "SuperSecret!",
	}
	for k, v := range body {
		base[k] = v
	}
	return e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", base, http.StatusCreated)
}

func sessionState(t *testing.T, e *env, id string) (map[string]any, map[string]any) {
	t.Helper()
	out := e.expect(http.MethodGet, "/api/principals/"+id+"/session", nil, http.StatusOK)
	st, _ := out["state"].(map[string]any)
	headers, _ := st["headers"].(map[string]any)
	return out, headers
}

func TestHTTPJSONLoginToken(t *testing.T) {
	var got map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"token":"abc"}}`))
	}))
	defer ts.Close()

	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a-json", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"login_url": ts.URL + "/auth", "login_strategy": "http_json",
		"token_json_path": "data.token", "session_ttl_seconds": 120,
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	sess := obj(out["session"])
	if sess["status"] != "active" || sess["expires_at"] == nil {
		t.Fatalf("session metadata: %#v", sess)
	}
	if fmt.Sprint(got["username"]) != "alice@example.com" || fmt.Sprint(got["password"]) != "SuperSecret!" {
		t.Fatalf("login body keys/values wrong: %#v", got)
	}
	_, headers := sessionState(t, e, str(p["id"]))
	if headers["Authorization"] != "Bearer abc" {
		t.Fatalf("authorization header: %#v", headers)
	}
}

func TestBasicAuthLogin(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a-basic", map[string]any{
		"allowed_domains": []string{"app.example.com"},
		"allowed_schemes": []string{"https"},
	})
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"login_url": "https://app.example.com/login", "login_strategy": "basic",
	})
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice@example.com:SuperSecret!"))
	_, headers := sessionState(t, e, str(p["id"]))
	if headers["Authorization"] != want {
		t.Fatalf("stored authorization: %#v", headers)
	}
}

func TestLoginScopeDenied(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a-denied") // app.example.com only
	p := createLoginPrincipal(t, e, eng, map[string]any{"login_url": ts.URL, "login_strategy": "basic"})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusForbidden)
	if obj(out["error"])["code"] != "scope_denied" {
		t.Fatalf("error: %#v", out)
	}
	e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusNotFound)
}

func TestLoginRateLimit(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a-ratelimit", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"login_url": ts.URL, "login_strategy": "http_json", "token_json_path": "token",
	})
	id := str(p["id"])
	for i := 0; i < 3; i++ {
		e.expect(http.MethodPost, "/api/principals/"+id+"/login", map[string]any{}, http.StatusBadGateway)
	}
	out := e.expect(http.MethodPost, "/api/principals/"+id+"/login", map[string]any{}, http.StatusTooManyRequests)
	if obj(out["error"])["code"] != "rate_limited" {
		t.Fatalf("error: %#v", out)
	}
	n, err := testServer.Store().CountRecentLoginEvents(context.Background(), mustUUID(t, id))
	if err != nil || n != 4 {
		t.Fatalf("events = %d err=%v", n, err)
	}
	rows, err := testPool.Query(context.Background(), `SELECT result, reason FROM principal_login_events WHERE principal_id=$1 ORDER BY created_at`, mustUUID(t, id))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var blocked int
	for rows.Next() {
		var result, reason string
		if err := rows.Scan(&result, &reason); err != nil {
			t.Fatal(err)
		}
		if result == "blocked" && reason == "rate limit" {
			blocked++
		}
	}
	if blocked != 1 {
		t.Fatalf("blocked events = %d", blocked)
	}
}

func TestLoginEventsNoSecrets(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"token":"tok-very-secret"}`))
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a-events", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"login_url": ts.URL, "login_strategy": "http_json", "token_json_path": "token",
	})
	id := mustUUID(t, str(p["id"]))
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	rows, err := testPool.Query(context.Background(), `SELECT strategy, result, reason FROM principal_login_events WHERE principal_id=$1`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var strategy, result, reason string
		if err := rows.Scan(&strategy, &result, &reason); err != nil {
			t.Fatal(err)
		}
		joined := strategy + result + reason
		for _, secret := range []string{"alice@example.com", "SuperSecret!", "tok-very-secret"} {
			if strings.Contains(joined, secret) {
				t.Fatalf("login event leaked secret: %q", joined)
			}
		}
	}
}

func TestPrincipalLoginRBAC(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer ts.Close()
	admin := newEnv(t)
	eng := makeEngagementWithScope(t, admin, "phase8e1a-rbac", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, admin, eng, map[string]any{"login_url": ts.URL, "login_strategy": "basic"})
	for _, role := range []string{"offense", "dfir"} {
		u := newEnvAs(t, role+"-login", "pass-"+role, role)
		u.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusForbidden)
	}
}

func TestBearerStrategy(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1b1-bearer")
	static := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{
		"name": "bearer-static", "login_strategy": "bearer", "username": "", "password": "",
		"headers": map[string]string{"Authorization": "Bearer static-token"},
	}, http.StatusCreated)
	e.expect(http.MethodPost, "/api/principals/"+str(static["id"])+"/login", map[string]any{}, http.StatusOK)
	_, headers := sessionState(t, e, str(static["id"]))
	if headers["Authorization"] != "Bearer static-token" {
		t.Fatalf("static bearer header: %#v", headers)
	}
	fallback := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{
		"name": "bearer-password", "login_strategy": "bearer", "username": "", "password": "password-token",
	}, http.StatusCreated)
	e.expect(http.MethodPost, "/api/principals/"+str(fallback["id"])+"/login", map[string]any{}, http.StatusOK)
	_, headers = sessionState(t, e, str(fallback["id"]))
	if headers["Authorization"] != "Bearer password-token" {
		t.Fatalf("password bearer header: %#v", headers)
	}
}

func TestCookieStrategy(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1b1-cookie")
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{
		"name": "cookie-static", "login_strategy": "cookie", "username": "", "password": "",
		"headers": map[string]string{"Cookie": "sid=cookie-value; theme=dark"},
	}, http.StatusCreated)
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	_, headers := sessionState(t, e, str(p["id"]))
	if headers["Cookie"] != "sid=cookie-value; theme=dark" {
		t.Fatalf("cookie header: %#v", headers)
	}
}

func TestLoginURLNotRequiredForBearerCookie(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1b1-no-url")
	for _, strategy := range []string{"bearer", "cookie"} {
		body := map[string]any{"name": "no-url-" + strategy, "login_strategy": strategy}
		if strategy == "cookie" {
			body["headers"] = map[string]string{"Cookie": "sid=no-url"}
		} else {
			body["password"] = "no-url-token"
		}
		p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", body, http.StatusCreated)
		e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	}
}

func mustUUID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

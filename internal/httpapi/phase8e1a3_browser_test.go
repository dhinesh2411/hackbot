package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	principalsvc "github.com/dhinesh2411/hackbot/internal/principals"
)

func setBrowserBridge(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(h)
	testServer.SetBrowserBridge(ts.URL, "test-bridge-token")
	t.Cleanup(func() {
		testServer.SetBrowserBridge("", "")
		ts.Close()
	})
	return ts
}

func browserBridgeBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatalf("bridge body: %v", err)
	}
	return body
}

func browserState(cookieValue string) map[string]any {
	return map[string]any{
		"ok":  true,
		"url": "https://app.example.com/dashboard",
		"state": map[string]any{
			"cookies": []any{map[string]any{
				"name": "sid", "value": cookieValue, "domain": "app.example.com",
				"path": "/", "expires": float64(time.Now().Add(time.Hour).Unix()),
			}},
			"storage": map[string]any{"origins": []any{}},
		},
	}
}

func browserMacro(url, value string) []any {
	return []any{
		map[string]any{"action": "navigate", "url": url},
		map[string]any{"action": "fill", "selector": "#password", "value": value},
	}
}

func TestBrowserLoginSuccess(t *testing.T) {
	var got map[string]any
	ts := setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = browserBridgeBody(t, r)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(browserState("browser-ok"))
	}))
	_ = ts
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-ok")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-ok", "login_url": "https://app.example.com/login",
		"login_strategy": "browser", "login_macro": browserMacro("https://app.example.com/login", "{{password}}"),
		"success_selector": "#dashboard", "success_url_contains": "/dashboard", "failure_selector": "#error",
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	if got["action"] != "login" || got["principal_id"] != str(p["id"]) || got["success_selector"] != "#dashboard" ||
		got["success_url_contains"] != "/dashboard" || got["failure_selector"] != "#error" {
		t.Fatalf("bridge body: %#v", got)
	}
	if scope := obj(got["scope"]); scope["token"] == "" {
		t.Fatalf("bridge scope token missing: %#v", got["scope"])
	}
	if obj(out["session"])["status"] != "active" {
		t.Fatalf("session: %#v", out)
	}
	state := sessionStateMap(t, e, str(p["id"]))
	c := cookieByName(t, state, "sid")
	if c["value"] != "browser-ok" {
		t.Fatalf("cookie: %#v", c)
	}
}

func TestBrowserLoginFailureSelector(t *testing.T) {
	var calls int
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "login failure selector is visible"})
	}))
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-failure")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-failure", "login_url": "https://app.example.com/login",
		"login_strategy": "browser", "login_macro": browserMacro("https://app.example.com/login", "{{password}}"),
		"failure_selector": "#error",
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusBadGateway)
	if obj(out["error"])["code"] != "login_failed" {
		t.Fatalf("error: %#v", out)
	}
	if calls != 1 {
		t.Fatalf("bridge calls = %d", calls)
	}
	e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusNotFound)
	rows, err := testPool.Query(context.Background(), `SELECT result FROM principal_login_events WHERE principal_id=$1`, mustUUID(t, str(p["id"])))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var failed int
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			t.Fatal(err)
		}
		if result == "failed" {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("failed events = %d", failed)
	}
}

func TestBrowserLoginSuccessURLMismatch(t *testing.T) {
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "login success URL does not match"})
	}))
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-url")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-url", "login_url": "https://app.example.com/login",
		"login_strategy": "browser", "login_macro": browserMacro("https://app.example.com/login", "{{password}}"),
		"success_url_contains": "/dashboard",
	})
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusBadGateway)
	e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusNotFound)
}

func TestBrowserLoginPlaceholdersResolved(t *testing.T) {
	var got map[string]any
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = browserBridgeBody(t, r)
		_ = json.NewEncoder(w).Encode(browserState("placeholder-ok"))
	}))
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-placeholders")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-placeholders", "login_url": "https://app.example.com/login",
		"login_strategy": "browser",
		"login_macro":    browserMacro("https://app.example.com/login?user={{username}}", "{{password}}"),
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	if strings.Contains(string(mustJSON(t, out)), "alice@example.com") || strings.Contains(string(mustJSON(t, out)), "SuperSecret!") {
		t.Fatalf("login response leaked credentials: %v", out)
	}
	steps, _ := got["steps"].([]any)
	if len(steps) < 2 {
		t.Fatalf("steps: %#v", got["steps"])
	}
	nav := obj(steps[0])
	fill := obj(steps[1])
	if !strings.Contains(str(nav["url"]), "alice%40example.com") && !strings.Contains(str(nav["url"]), "alice@example.com") {
		t.Fatalf("username placeholder not resolved: %#v", nav)
	}
	if str(fill["value"]) != "SuperSecret!" {
		t.Fatalf("password placeholder not resolved: %#v", fill)
	}
	if strings.Contains(str(nav["url"]), "{{") || strings.Contains(str(fill["value"]), "{{") {
		t.Fatalf("unresolved placeholder reached bridge: %#v", got["steps"])
	}
	rows, err := testPool.Query(context.Background(), `SELECT strategy, result, reason FROM principal_login_events WHERE principal_id=$1`, mustUUID(t, str(p["id"])))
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
		if strings.Contains(joined, "alice@example.com") || strings.Contains(joined, "SuperSecret!") {
			t.Fatalf("login event leaked credentials: %q", joined)
		}
	}
}

func TestBrowserLoginUnresolvedPlaceholder(t *testing.T) {
	var calls int
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(browserState("unexpected"))
	}))
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-unresolved")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-unresolved", "login_url": "https://app.example.com/login",
		"login_strategy": "browser", "login_macro": browserMacro("https://app.example.com/login", "{{unknown}}"),
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusBadRequest)
	if obj(out["error"])["code"] != "validation_error" {
		t.Fatalf("error: %#v", out)
	}
	if calls != 0 {
		t.Fatalf("bridge calls = %d", calls)
	}
	e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusNotFound)
}

func TestBrowserTOTPPlaceholder(t *testing.T) {
	var got map[string]any
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = browserBridgeBody(t, r)
		_ = json.NewEncoder(w).Encode(browserState("totp-ok"))
	}))
	const secret = "JBSWY3DPEHPK3PXP"
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-totp")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-totp", "login_url": "https://app.example.com/login",
		"login_strategy": "browser", "totp_secret": secret,
		"login_macro": browserMacro("https://app.example.com/login", "{{totp}}"),
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	if obj(out["session"])["status"] != "active" {
		t.Fatalf("session: %#v", out)
	}
	steps, _ := got["steps"].([]any)
	if len(steps) < 2 {
		t.Fatalf("steps: %#v", got["steps"])
	}
	value := str(obj(steps[1])["value"])
	if len(value) != 6 || strings.Contains(value, "{{") {
		t.Fatalf("totp value = %q", value)
	}
	now := time.Now()
	ok := false
	for _, at := range []time.Time{now.Add(-30 * time.Second), now, now.Add(30 * time.Second)} {
		code, err := principalsvc.GenerateTOTP(secret, at)
		if err == nil && code == value {
			ok = true
			break
		}
	}
	if !ok {
		t.Fatalf("generated TOTP %q not in adjacent window", value)
	}
}

func TestBrowserTOTPNoSecret(t *testing.T) {
	var calls int
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(browserState("unexpected"))
	}))
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-totp-missing")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-totp-missing", "login_url": "https://app.example.com/login",
		"login_strategy": "browser",
		"login_macro":    browserMacro("https://app.example.com/login", "{{totp}}"),
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusBadRequest)
	if obj(out["error"])["code"] != "validation_error" {
		t.Fatalf("error: %#v", out)
	}
	if calls != 0 {
		t.Fatalf("bridge calls = %d", calls)
	}
	e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusNotFound)
}

func TestBrowserTOTPNotLoggedInEvents(t *testing.T) {
	var got map[string]any
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = browserBridgeBody(t, r)
		_ = json.NewEncoder(w).Encode(browserState("totp-event-ok"))
	}))
	const secret = "JBSWY3DPEHPK3PXP"
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-totp-events")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-totp-events", "login_url": "https://app.example.com/login",
		"login_strategy": "browser", "totp_secret": secret,
		"login_macro": browserMacro("https://app.example.com/login", "{{totp}}"),
	})
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	events := e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/login-events?limit=50", nil, http.StatusOK)
	raw := string(mustJSON(t, events))
	if strings.Contains(raw, secret) {
		t.Fatalf("events leaked TOTP secret: %s", raw)
	}
	steps, _ := got["steps"].([]any)
	if len(steps) > 1 {
		if code := str(obj(steps[1])["value"]); code != "" && strings.Contains(raw, code) {
			t.Fatalf("events leaked generated TOTP code: %s", raw)
		}
	}
}

func TestBrowserLiteralMacroNoCredentials(t *testing.T) {
	var calls int
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(browserState("literal-ok"))
	}))
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-literal")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-literal", "login_url": "https://app.example.com/login",
		"login_strategy": "browser", "username": "", "password": "",
		"login_macro": browserMacro("https://app.example.com/login", "literal-password"),
	})
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	if calls != 1 {
		t.Fatalf("bridge calls = %d", calls)
	}
}

func TestBrowserPlaceholderRequiresCredentials(t *testing.T) {
	var calls int
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(browserState("unexpected"))
	}))
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-placeholder-creds")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-placeholder-creds", "login_url": "https://app.example.com/login",
		"login_strategy": "browser", "username": "", "password": "",
		"login_macro": browserMacro("https://app.example.com/login", "{{password}}"),
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusBadRequest)
	if obj(out["error"])["code"] != "validation_error" {
		t.Fatalf("error: %#v", out)
	}
	if calls != 0 {
		t.Fatalf("bridge calls = %d", calls)
	}
}

func TestBrowserLoginStepURLScopeDenied(t *testing.T) {
	var calls int
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(browserState("unexpected"))
	}))
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3-browser-scope")
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "browser-scope", "login_url": "https://app.example.com/login",
		"login_strategy": "browser",
		"login_macro":    browserMacro("https://evil.example.com/login", "{{password}}"),
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusForbidden)
	if obj(out["error"])["code"] != "scope_denied" {
		t.Fatalf("error: %#v", out)
	}
	if calls != 0 {
		t.Fatalf("bridge calls = %d", calls)
	}
	e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusNotFound)
}

package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestTestPrincipalLoginUsesService(t *testing.T) {
	var calls int
	setBrowserBridge(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(browserState("test-login-ok"))
	}))
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3b-test-login")
	task := makeTask(t, e, eng)
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "test-login-literal", "login_url": "https://app.example.com/login",
		"login_strategy": "browser", "username": "", "password": "",
		"login_macro": browserMacro("https://app.example.com/login", "literal"),
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/test-login", map[string]any{"task_id": task}, http.StatusOK)
	if obj(out["session"])["status"] != "active" {
		t.Fatalf("test-login response: %#v", out)
	}
	if calls != 1 {
		t.Fatalf("bridge calls = %d", calls)
	}
	// A principal with no strategy, credentials, macro, or login URL must fail
	// cleanly through the service rather than falling back to the bridge.
	empty := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{"name": "test-login-empty"}, http.StatusCreated)
	code, _, raw := e.request(http.MethodPost, "/api/principals/"+str(empty["id"])+"/test-login", map[string]any{"task_id": task})
	if code == http.StatusOK {
		t.Fatalf("empty principal login unexpectedly succeeded: %s", raw)
	}
	if strings.Contains(raw, "SuperSecret!") {
		t.Fatalf("error leaked credentials: %s", raw)
	}
}

func TestLoginEventsAPIRedacted(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e1a3b-events")
	task := makeTask(t, e, eng)
	const username = "events-user@example.com"
	const password = "EventsSecret!"
	const totp = "JBSWY3DPEHPK3PXP"
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{
		"name": "events-principal", "username": username, "password": password,
		"totp_secret": totp, "login_url": "https://app.example.com/login",
		"login_strategy": "browser",
	}, http.StatusCreated)
	id := mustUUID(t, str(p["id"]))
	taskID := mustUUID(t, task)
	if err := testServer.Store().InsertLoginEvent(context.Background(), id, &taskID, "browser", "failed", "login failed"); err != nil {
		t.Fatal(err)
	}
	if err := testServer.Store().InsertLoginEvent(context.Background(), id, nil, "browser", "failed", "no task"); err != nil {
		t.Fatal(err)
	}
	out := e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/login-events?limit=50", nil, http.StatusOK)
	raw := string(mustJSON(t, out))
	for _, secret := range []string{username, password, totp, "token", "cookie", "cookie=", "csrf", "authorization"} {
		if strings.Contains(strings.ToLower(raw), strings.ToLower(secret)) {
			t.Fatalf("login events leaked %q: %s", secret, raw)
		}
	}
	items, _ := out["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items: %#v", out)
	}
	var ev map[string]any
	var nilTask bool
	for _, rawItem := range items {
		item := obj(rawItem)
		if item["task_id"] == task {
			ev = item
		}
		if item["task_id"] == nil {
			nilTask = true
		}
	}
	if ev == nil || ev["strategy"] != "browser" || ev["result"] != "failed" || ev["reason"] != "login failed" || ev["created_at"] == nil {
		t.Fatalf("event fields: %#v", out)
	}
	if !nilTask {
		t.Fatalf("nil task event missing: %#v", out)
	}
	// DFIR is read-only for login events and must not receive additional
	// sensitive fields.
	dfir := newEnvAs(t, "events-dfir", "dfir-pass", "dfir")
	dfir.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/login-events", nil, http.StatusOK)
}

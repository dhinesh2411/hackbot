package httpapi_test

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestBrowserScopeAcceptsInScopeWebSocketAndRejectsEvil(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase-a-websocket-scope")
	task := makeTask(t, e, eng)
	sess := e.expect(http.MethodPost, "/api/tasks/"+task+"/sessions", map[string]any{
		"agent_role": "worker", "model_profile": "local-deepseek/deepseek-v4.1-flash",
	}, http.StatusCreated)
	sessionID := str(sess["id"])
	if sessionID == "" {
		t.Fatal("session missing")
	}
	check := func(url string) map[string]any {
		return e.expect(http.MethodPost, "/api/tasks/"+task+"/browser-scope", map[string]any{
			"session_id": sessionID, "url": url, "method": "GET",
			"resource_type": "websocket", "action": "websocket",
		}, http.StatusOK)
	}
	allowed := check("wss://app.example.com/socket")
	if allowed["allowed"] != true {
		t.Fatalf("in-scope websocket denied: %#v", allowed)
	}
	denied := check("wss://evil.example.com/socket")
	if denied["allowed"] != false {
		t.Fatalf("out-of-scope websocket allowed: %#v", denied)
	}
}

func TestBrowserBridgeContextWebSocketScopeRoute(t *testing.T) {
	b, err := os.ReadFile("../../browser-bridge/server.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "context.routeWebSocket") {
		t.Fatal("browser bridge must install context.routeWebSocket")
	}
	if strings.Contains(src, "page.routeWebSocket") {
		t.Fatal("page-level routeWebSocket remains; popups can bypass scope")
	}
	if !strings.Contains(src, `browserScopeCheck(s, url, "websocket"`) {
		t.Fatal("websocket scope callback missing")
	}
}

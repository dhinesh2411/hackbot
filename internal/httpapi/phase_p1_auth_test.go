package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestHTTPFormMetaCSRFAndReferer(t *testing.T) {
	var sawToken, sawReferer, sawOrigin bool
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/login":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<html><head><meta name="csrf-token" content="meta-tok"></head>
<body><form action="/session" method="post"><input name="username"><input name="password" type="password"></form></body></html>`)
		case r.Method == http.MethodPost && r.URL.Path == "/session":
			sawToken = r.Header.Get("X-CSRF-Token") == "meta-tok"
			sawReferer = strings.Contains(r.Header.Get("Referer"), "/login")
			sawOrigin = r.Header.Get("Origin") == tsURLOrigin(ts.URL)
			_ = r.ParseForm()
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "meta-session", Path: "/"})
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("ok"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "p1-meta-csrf", loginScope(t, ts.URL))
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{
		"name": "meta-csrf", "login_url": ts.URL + "/login", "login_strategy": "http_form",
		"username": "u", "password": "p",
	}, http.StatusCreated)
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	if !sawToken || !sawReferer || !sawOrigin {
		t.Fatalf("meta/referer/origin missing: token=%v referer=%v origin=%v", sawToken, sawReferer, sawOrigin)
	}
	state := sessionStateMap(t, e, str(p["id"]))
	if cookieByName(t, state, "sid")["value"] != "meta-session" {
		t.Fatalf("cookie missing: %#v", state)
	}
}

func tsURLOrigin(raw string) string {
	u, _ := url.Parse(raw)
	if u == nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func TestHTTPJSONCapturesSetCookie(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/login" {
			http.NotFound(w, r)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "json-session", Path: "/"})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"token": "json-token"})
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "p1-json-cookie", loginScope(t, ts.URL))
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{
		"name": "json-cookie", "login_url": ts.URL + "/login", "login_strategy": "http_json",
		"token_json_path": "token", "username": "u", "password": "p",
	}, http.StatusCreated)
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	state := sessionStateMap(t, e, str(p["id"]))
	if cookieByName(t, state, "sid")["value"] != "json-session" {
		t.Fatalf("json login dropped Set-Cookie: %#v", state)
	}
}

func TestBearerRawTokenIsNormalized(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "p1-bearer-raw")
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{
		"name": "bearer-raw", "login_strategy": "bearer", "password": "raw-token",
	}, http.StatusCreated)
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	state := sessionStateMap(t, e, str(p["id"]))
	headers, _ := state["headers"].(map[string]any)
	if got := str(headers["Authorization"]); got != "Bearer raw-token" {
		t.Fatalf("raw bearer token not normalized: %q", got)
	}
}

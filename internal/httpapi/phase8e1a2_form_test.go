package httpapi_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func sessionStateMap(t *testing.T, e *env, id string) map[string]any {
	t.Helper()
	out := e.expect(http.MethodGet, "/api/principals/"+id+"/session", nil, http.StatusOK)
	st, _ := out["state"].(map[string]any)
	if st == nil {
		t.Fatalf("session state missing: %#v", out)
	}
	return st
}

func cookieByName(t *testing.T, state map[string]any, name string) map[string]any {
	t.Helper()
	raw, _ := state["cookies"].([]any)
	for _, v := range raw {
		c := obj(v)
		if c["name"] == name {
			return c
		}
	}
	t.Fatalf("cookie %q not found in %#v", name, raw)
	return nil
}

func parseTimeField(t *testing.T, v any) time.Time {
	t.Helper()
	s, _ := v.(string)
	tm, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatalf("time field %q: %v", s, err)
	}
	return tm
}

func TestHTTPFormLoginCSRFAndCookie(t *testing.T) {
	var posted url.Values
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/login":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<html><body><form action="/session" method="post">
<input type="hidden" name="csrf" value="tok-123">
<input type="text" name="username">
</form></body></html>`)
		case r.Method == http.MethodPost && r.URL.Path == "/session":
			_ = r.ParseForm()
			posted = r.PostForm
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/", MaxAge: 300})
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, "ok")
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-csrf", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "form-csrf", "login_url": ts.URL + "/login", "login_strategy": "http_form",
	})
	before := time.Now()
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	after := time.Now()
	if posted.Get("csrf") != "tok-123" || posted.Get("username") != "alice@example.com" || posted.Get("password") != "SuperSecret!" {
		t.Fatalf("posted form: %#v", posted)
	}
	expires := parseTimeField(t, obj(out["session"])["expires_at"])
	if expires.Before(before.Add(295*time.Second)) || expires.After(after.Add(305*time.Second)) {
		t.Fatalf("expires_at %s outside Max-Age window (before=%s after=%s)", expires, before, after)
	}
	state := sessionStateMap(t, e, str(p["id"]))
	c := cookieByName(t, state, "sid")
	if c["value"] != "abc" || c["domain"] != "127.0.0.1" || c["path"] != "/" || c["expires"] == "" {
		t.Fatalf("cookie metadata: %#v", c)
	}
}

func TestHTTPFormRelativeAction(t *testing.T) {
	var postHits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/login" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<form action="/session" method="post"><input type="hidden" name="csrf" value="relative"></form>`)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/session" {
			postHits++
			_ = r.ParseForm()
			if r.PostForm.Get("csrf") != "relative" {
				t.Errorf("csrf = %q", r.PostForm.Get("csrf"))
			}
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "rel", Path: "/"})
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-relative", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "form-relative", "login_url": ts.URL + "/login", "login_strategy": "http_form",
	})
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	if postHits != 1 {
		t.Fatalf("relative action POST hits = %d", postHits)
	}
}

func TestHTTPFormNoCookieFails(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/login" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<form action="/session" method="post"></form>`)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/session" {
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, `<p>welcome</p>`)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-nocookie", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "form-nocookie", "login_url": ts.URL + "/login", "login_strategy": "http_form",
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusBadGateway)
	if obj(out["error"])["code"] != "login_failed" {
		t.Fatalf("error: %#v", out)
	}
	e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusNotFound)
}

func TestHTTPFormRedirectOutOfScope(t *testing.T) {
	var evilHits int
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHits++
		w.WriteHeader(http.StatusOK)
	}))
	defer evil.Close()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/login" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<form action="/session" method="post"></form>`)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/session" {
			http.Redirect(w, r, evil.URL+"/steal", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-redirect", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "form-redirect", "login_url": ts.URL + "/login", "login_strategy": "http_form",
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusForbidden)
	if obj(out["error"])["code"] != "scope_denied" {
		t.Fatalf("error: %#v", out)
	}
	if evilHits != 0 {
		t.Fatalf("out-of-scope host was hit %d times", evilHits)
	}
	e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusNotFound)
}

func TestHTTPFormExpiryFromCookie(t *testing.T) {
	expiry := time.Now().Add(2 * time.Minute).UTC().Truncate(time.Second)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/login" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<form action="/session" method="post"></form>`)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/session" {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "exp", Path: "/", Expires: expiry})
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-expiry", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "form-expiry", "login_url": ts.URL + "/login", "login_strategy": "http_form",
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	got := parseTimeField(t, obj(out["session"])["expires_at"])
	if d := got.Sub(expiry); d < -2*time.Second || d > 2*time.Second {
		t.Fatalf("expires_at = %s want ~%s (delta %s)", got, expiry, d)
	}
	state := sessionStateMap(t, e, str(p["id"]))
	c := cookieByName(t, state, "sid")
	if c["expires"] == "" {
		t.Fatalf("cookie expires missing: %#v", c)
	}
}

func TestHTTPFormUpstream429(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/login" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<form action="/session" method="post"></form>`)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/session" {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-upstream429", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "form-429", "login_url": ts.URL + "/login", "login_strategy": "http_form",
	})
	out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusTooManyRequests)
	if obj(out["error"])["code"] != "upstream_blocked" {
		t.Fatalf("error: %#v", out)
	}
	e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusNotFound)
	rows, err := testPool.Query(context.Background(), `SELECT result, reason FROM principal_login_events WHERE principal_id=$1`, mustUUID(t, str(p["id"])))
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
		if result == "blocked" && strings.Contains(reason, "upstream") {
			blocked++
		}
	}
	if blocked != 1 {
		t.Fatalf("blocked events = %d", blocked)
	}
}

func TestBasicNoNetwork(t *testing.T) {
	var hits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-basic-offline", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "basic-offline", "login_url": ts.URL, "login_strategy": "basic",
	})
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	if hits != 0 {
		t.Fatalf("basic login made %d network requests", hits)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice@example.com:SuperSecret!"))
	_, headers := sessionState(t, e, str(p["id"]))
	if headers["Authorization"] != want {
		t.Fatalf("stored authorization: %#v", headers)
	}
}

func TestBasicVerifyLogin(t *testing.T) {
	var hits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if got := r.Header.Get("Authorization"); !strings.HasPrefix(got, "Basic ") {
			t.Errorf("basic verify header = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-basic-verify", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "basic-verify", "login_url": ts.URL, "login_strategy": "basic",
	})
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{"verify_login": true}, http.StatusOK)
	if hits != 1 {
		t.Fatalf("basic verify hits = %d", hits)
	}
}

func TestHTTPJSONNegativePaths(t *testing.T) {
	var evilHits int
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHits++
		w.WriteHeader(http.StatusOK)
	}))
	defer evil.Close()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"abc"}`))
		case "/no-token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"other":"x"}`))
		case "/500":
			w.WriteHeader(http.StatusInternalServerError)
		case "/429":
			w.WriteHeader(http.StatusTooManyRequests)
		case "/423":
			w.WriteHeader(http.StatusLocked)
		case "/redirect":
			http.Redirect(w, r, evil.URL+"/x", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-json-negative", loginScope(t, ts.URL))
	cases := []struct {
		name       string
		path       string
		tokenPath  string
		wantStatus int
		wantCode   string
	}{
		{name: "missing-token-path", path: "/token", wantStatus: http.StatusBadGateway, wantCode: "login_failed"},
		{name: "token-not-found", path: "/no-token", tokenPath: "token", wantStatus: http.StatusBadGateway, wantCode: "login_failed"},
		{name: "500", path: "/500", tokenPath: "token", wantStatus: http.StatusBadGateway, wantCode: "login_failed"},
		{name: "429", path: "/429", tokenPath: "token", wantStatus: http.StatusTooManyRequests, wantCode: "upstream_blocked"},
		{name: "423", path: "/423", tokenPath: "token", wantStatus: http.StatusTooManyRequests, wantCode: "upstream_blocked"},
		{name: "redirect", path: "/redirect", tokenPath: "token", wantStatus: http.StatusForbidden, wantCode: "scope_denied"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := map[string]any{
				"name": "json-" + tc.name, "login_url": ts.URL + tc.path,
				"login_strategy": "http_json",
			}
			if tc.tokenPath != "" {
				body["token_json_path"] = tc.tokenPath
			}
			p := createLoginPrincipal(t, e, eng, body)
			out := e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, tc.wantStatus)
			if obj(out["error"])["code"] != tc.wantCode {
				t.Fatalf("error: %#v", out)
			}
			e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusNotFound)
		})
	}
	if evilHits != 0 {
		t.Fatalf("out-of-scope redirect host hit %d times", evilHits)
	}
}

func TestHTTPFormSessionCookieRotation(t *testing.T) {
	var postCookie string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/login" {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "anon", Path: "/"})
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<form action="/session" method="post"></form>`)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/session" {
			postCookie = r.Header.Get("Cookie")
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "auth", Path: "/"})
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-rotation", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "form-rotation", "login_url": ts.URL + "/login", "login_strategy": "http_form",
	})
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	if !strings.Contains(postCookie, "sid=anon") {
		t.Fatalf("POST did not send the GET cookie: %q", postCookie)
	}
	state := sessionStateMap(t, e, str(p["id"]))
	c := cookieByName(t, state, "sid")
	if c["value"] != "auth" {
		t.Fatalf("rotated cookie value: %#v", c)
	}
}

func TestHTTPFormEscapedCSRF(t *testing.T) {
	var got string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/login" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<form action="/session" method="post"><input type="hidden" name="csrf&amp;token" value="a&amp;b"></form>`)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/session" {
			_ = r.ParseForm()
			got = r.PostForm.Get("csrf&token")
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "escaped", Path: "/"})
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8e1a2-escaped", loginScope(t, ts.URL))
	p := createLoginPrincipal(t, e, eng, map[string]any{
		"name": "form-escaped", "login_url": ts.URL + "/login", "login_strategy": "http_form",
	})
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/login", map[string]any{}, http.StatusOK)
	if got != "a&b" {
		t.Fatalf("escaped CSRF = %q", got)
	}
}

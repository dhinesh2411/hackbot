package httpapi_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestVerifierDoesNotFollowRedirects(t *testing.T) {
	var hits int32
	out := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&hits, 1); w.WriteHeader(200) }))
	defer out.Close()
	in := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, out.URL, http.StatusFound) }))
	defer in.Close()
	u, _ := url.Parse(in.URL)
	port, _ := strconv.Atoi(u.Port())
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8c-redirect", map[string]any{
		"allowed_domains": []string{}, "allowed_cidrs": []string{"127.0.0.1/32"},
		"allowed_ports": []int{port}, "allowed_schemes": []string{"http"},
	})
	task := makeTask(t, e, eng)
	ev := makeEvidence(t, e, task, map[string]any{"method": "GET", "url": in.URL + "/start"}, map[string]any{"status": 200, "body": "ok"}, in.URL+"/start", "GET", 200, "")
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{"task_id": task, "title": "redirect verification", "severity": "high", "poc": map[string]any{}, "evidence_id": ev}, http.StatusCreated)
	v := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{}, http.StatusOK)
	attempts, _ := v["attempts"].([]any)
	if len(attempts) == 0 {
		t.Fatalf("no attempts: %#v", v)
	}
	a := obj(attempts[0])
	if num(a["status"]) != 302 {
		t.Fatalf("attempt status=%v want 302: %#v", a["status"], a)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("out-of-scope listener got %d hits", hits)
	}
}

var csrfCounter int64

func TestVerifierNormalizedMatcherAndEndsSessions(t *testing.T) {
	in := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write([]byte(`{"ok":true,"csrf":"` + strconv.FormatInt(atomic.AddInt64(&csrfCounter, 1), 10) + `"}`))
	}))
	defer in.Close()
	u, _ := url.Parse(in.URL)
	port, _ := strconv.Atoi(u.Port())
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8c-normalized", map[string]any{"allowed_domains": []string{}, "allowed_cidrs": []string{"127.0.0.1/32"}, "allowed_ports": []int{port}, "allowed_schemes": []string{"http"}})
	task := makeTask(t, e, eng)
	ev := makeEvidence(t, e, task, map[string]any{"method": "GET", "url": in.URL + "/x", "headers": map[string]string{"Content-Type": "application/json"}}, map[string]any{"status": 200, "body": `{"ok":true,"csrf":"a"}`}, in.URL+"/x", "GET", 200, "")
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{"task_id": task, "title": "normalized matcher", "severity": "high", "poc": map[string]any{}, "evidence_id": ev}, http.StatusCreated)
	n := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{"mode": "normalized"}, http.StatusOK)
	if str(n["verification_status"]) != "eligible" {
		t.Fatalf("normalized not eligible: %#v", n)
	}
	x := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{"mode": "exact"}, http.StatusOK)
	if str(x["verification_status"]) != "failed" {
		t.Fatalf("exact should fail: %#v", x)
	}
	ss := e.expect(http.MethodGet, "/api/tasks/"+task+"/sessions", nil, http.StatusOK)
	for _, raw := range items(ss) {
		s := obj(raw)
		if str(s["model_profile"]) == "verifier" && str(s["status"]) == "running" {
			t.Fatalf("verifier session left running: %#v", s)
		}
	}
}

func TestVerifierCrossPrincipalExpectDifferent(t *testing.T) {
	in := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role := "user"
		if strings.Contains(r.Header.Get("Cookie"), "sid=admin") {
			role = "admin"
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"role":"%s"}`, role)
	}))
	defer in.Close()
	u, _ := url.Parse(in.URL)
	port, _ := strconv.Atoi(u.Port())
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8c-cross", map[string]any{"allowed_domains": []string{}, "allowed_cidrs": []string{"127.0.0.1/32"}, "allowed_ports": []int{port}, "allowed_schemes": []string{"http"}})
	user := makePrincipal(t, e, eng, "user")
	admin := makePrincipal(t, e, eng, "admin")
	e.expect(http.MethodPost, "/api/principals/"+user+"/session", map[string]any{"state": map[string]any{"cookies": []any{map[string]any{"name": "sid", "value": "user"}}}}, http.StatusCreated)
	e.expect(http.MethodPost, "/api/principals/"+admin+"/session", map[string]any{"state": map[string]any{"cookies": []any{map[string]any{"name": "sid", "value": "admin"}}}}, http.StatusCreated)
	task := makeTask(t, e, eng)
	ev := makeEvidence(t, e, task, map[string]any{"method": "GET", "url": in.URL + "/me"}, map[string]any{"status": 200, "body": `{"role":"user"}`}, in.URL+"/me", "GET", 200, user)
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{"task_id": task, "title": "IDOR cross", "severity": "high", "poc": map[string]any{}, "evidence_id": ev, "vulnerability_class": "IDOR"}, http.StatusCreated)
	d := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{"principal_id": admin, "expect": "different"}, http.StatusOK)
	if str(d["verification_status"]) != "eligible" {
		t.Fatalf("expect different not eligible: %#v", d)
	}
	s := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{"principal_id": admin, "expect": "same"}, http.StatusOK)
	if str(s["verification_status"]) != "failed" {
		t.Fatalf("expect same should fail: %#v", s)
	}
}

func TestVerifierPendingApprovalNotEligible(t *testing.T) {
	in := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer in.Close()
	u, _ := url.Parse(in.URL)
	port, _ := strconv.Atoi(u.Port())
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8c-pending", map[string]any{"allowed_domains": []string{}, "allowed_cidrs": []string{"127.0.0.1/32"}, "allowed_ports": []int{port}, "allowed_schemes": []string{"http"}})
	task := str(e.expect(http.MethodPost, "/api/tasks", map[string]any{"engagement_id": eng, "goal": "pending verify", "approval_mode": "manual"}, http.StatusCreated)["id"])
	ev := makeEvidence(t, e, task, map[string]any{"method": "POST", "url": in.URL + "/write", "headers": map[string]string{"Content-Type": "application/json"}, "body": map[string]any{"x": 1}}, map[string]any{"status": 200, "body": `{"ok":true}`}, in.URL+"/write", "POST", 200, "")
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{"task_id": task, "title": "pending verify", "severity": "high", "poc": map[string]any{}, "evidence_id": ev}, http.StatusCreated)
	v := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{}, http.StatusOK)
	if str(v["verification_status"]) != "unverified" {
		t.Fatalf("pending should be unverified: %#v", v)
	}
}

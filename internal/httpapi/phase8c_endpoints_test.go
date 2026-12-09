package httpapi_test

import (
	"net/http"
	"testing"
)

func makeEngagement(t *testing.T, e *env, name string) string {
	t.Helper()
	out := e.expect(http.MethodPost, "/api/engagements", map[string]any{
		"name": name,
		"scope_rules": map[string]any{
			"allowed_domains": []string{"app.example.com", "api.example.com"},
			"allowed_cidrs":   []string{}, "allowed_ports": []int{80, 443, 8443},
			"allowed_schemes": []string{"http", "https"},
		},
	}, http.StatusCreated)
	return str(out["id"])
}

func TestEndpointHostKeyAndQueryParams(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8c-host")
	out := e.expect(http.MethodPost, "/api/engagements/"+eng+"/endpoints/import", map[string]any{"source": "httpx", "records": []any{
		map[string]any{"url": "https://app.example.com/login", "method": "GET"},
		map[string]any{"url": "https://api.example.com/login", "method": "GET"},
		map[string]any{"url": "https://app.example.com/search?q=a", "method": "GET"},
		map[string]any{"url": "https://app.example.com/search?q=b", "method": "GET"},
	}}, http.StatusOK)
	if num(out["accepted"]) != 4 {
		t.Fatalf("accepted=%v", out["accepted"])
	}
	list := e.expect(http.MethodGet, "/api/engagements/"+eng+"/endpoints", nil, http.StatusOK)
	n := 0
	for _, raw := range items(list) {
		ep := obj(raw)
		if str(ep["path"]) == "/login" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("expected 2 /login hosts, got %d", n)
	}
	for _, raw := range items(list) {
		ep := obj(raw)
		if str(ep["path"]) == "/search" {
			if ep["params"] == nil {
				t.Fatalf("params missing: %#v", ep)
			}
		}
	}
}

func TestEndpointTestNullPrincipalDedupe(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8c-null")
	e.expect(http.MethodPost, "/api/engagements/"+eng+"/endpoints/import", map[string]any{"source": "httpx", "records": []any{map[string]any{"url": "https://app.example.com/login"}}}, http.StatusOK)
	list := e.expect(http.MethodGet, "/api/engagements/"+eng+"/endpoints", nil, http.StatusOK)
	ep := str(obj(items(list)[0])["id"])
	for i := 0; i < 2; i++ {
		e.expect(http.MethodPost, "/api/endpoints/"+ep+"/tests", map[string]any{"vulnerability_class": "XSS", "result": "tested_clean"}, http.StatusCreated)
	}
	m := e.expect(http.MethodGet, "/api/engagements/"+eng+"/coverage-matrix", nil, http.StatusOK)
	n := 0
	// Matrix returns tests under "tests".
	for _, raw := range m["tests"].([]any) {
		tt := obj(raw)
		if str(tt["endpoint_id"]) == ep && str(tt["vulnerability_class"]) == "XSS" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("expected 1 null-principal test, got %d", n)
	}
}

func TestEndpointTestPrincipalDeleteCascade(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8c-cascade")
	e.expect(http.MethodPost, "/api/engagements/"+eng+"/endpoints/import", map[string]any{"source": "httpx", "records": []any{map[string]any{"url": "https://app.example.com/x"}}}, http.StatusOK)
	list := e.expect(http.MethodGet, "/api/engagements/"+eng+"/endpoints", nil, http.StatusOK)
	ep := str(obj(items(list)[0])["id"])
	pid := makePrincipal(t, e, eng, "cascade-user")
	e.expect(http.MethodPost, "/api/endpoints/"+ep+"/tests", map[string]any{"vulnerability_class": "XSS", "result": "tested_clean"}, http.StatusCreated)
	e.expect(http.MethodPost, "/api/endpoints/"+ep+"/tests", map[string]any{"vulnerability_class": "XSS", "principal_id": pid, "result": "tested_clean"}, http.StatusCreated)
	e.expect(http.MethodDelete, "/api/principals/"+pid, nil, http.StatusNoContent)
	m := e.expect(http.MethodGet, "/api/engagements/"+eng+"/coverage-matrix", nil, http.StatusOK)
	n := 0
	for _, raw := range m["tests"].([]any) {
		tt := obj(raw)
		if str(tt["endpoint_id"]) == ep && str(tt["vulnerability_class"]) == "XSS" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("zero-principal row missing/duplicate: %d", n)
	}
}

func TestTaskEndpointImportLimit(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8c-limit")
	task := makeTask(t, e, eng)
	recs := make([]any, 5001)
	for i := range recs {
		recs[i] = map[string]any{"url": "https://app.example.com/x"}
	}
	e.expect(http.MethodPost, "/api/tasks/"+task+"/endpoints/import", map[string]any{"source": "httpx", "records": recs}, http.StatusBadRequest)
}

func TestTaskEndpointImportAuth(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8c-import-auth")
	task := makeTask(t, e, eng)
	rec := map[string]any{"source": "httpx", "records": []any{map[string]any{"url": "https://app.example.com/x"}}}
	e.expect(http.MethodPost, "/api/tasks/"+task+"/endpoints/import", rec, http.StatusOK)
	dfir := newEnvAs(t, "dfir-import", "dfir-pass", "dfir")
	dfir.expect(http.MethodPost, "/api/tasks/"+task+"/endpoints/import", rec, http.StatusForbidden)
}

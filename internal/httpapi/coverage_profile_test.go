package httpapi_test

import (
	"net/http"
	"testing"
)

func TestCoverageProfiles(t *testing.T) {
	e := newEnv(t)
	eng := e.expect(http.MethodPost, "/api/engagements", map[string]any{
		"name": "coverage-profile", "coverage_profile": "quick",
		"scope_rules": map[string]any{"allowed_domains": []string{"app.example.com"}, "allowed_schemes": []string{"https"}},
	}, http.StatusCreated)
	id := str(eng["id"])
	defer e.expect(http.MethodDelete, "/api/engagements/"+id+"?confirm=true", nil, http.StatusNoContent)
	if str(eng["coverage_profile"]) != "quick" {
		t.Fatalf("create profile = %v", eng)
	}

	// One endpoint is enough to compare matrix totals.
	e.expect(http.MethodPost, "/api/evidence", map[string]any{
		"task_id": mustTask(t, e, id), "method": "GET", "url": "https://app.example.com/a",
		"source": "tool", "request": map[string]any{"method": "GET", "url": "https://app.example.com/a"},
		"response": map[string]any{"status": 200},
	}, http.StatusCreated)

	m := e.expect(http.MethodGet, "/api/engagements/"+id+"/coverage-matrix", nil, http.StatusOK)
	if got := len(m["classes"].([]any)); got != 6 {
		t.Fatalf("quick classes = %d want 6: %v", got, m["classes"])
	}
	if str(m["coverage_profile"]) != "quick" {
		t.Fatalf("matrix profile = %v", m["coverage_profile"])
	}
	task := mustTask(t, e, id)
	detail := e.expect(http.MethodGet, "/api/tasks/"+task, nil, http.StatusOK)
	if num(detail["matrix_total"]) != 6 {
		t.Fatalf("quick matrix_total = %v want 6", detail["matrix_total"])
	}

	e.expect(http.MethodPatch, "/api/engagements/"+id, map[string]any{"coverage_profile": "deep"}, http.StatusOK)
	m2 := e.expect(http.MethodGet, "/api/engagements/"+id+"/coverage-matrix", nil, http.StatusOK)
	if got := len(m2["classes"].([]any)); got != 20 {
		t.Fatalf("deep classes = %d want 20", got)
	}
	detail2 := e.expect(http.MethodGet, "/api/tasks/"+task, nil, http.StatusOK)
	if num(detail2["matrix_total"]) != 20 {
		t.Fatalf("deep matrix_total = %v want 20", detail2["matrix_total"])
	}

	e.expect(http.MethodPatch, "/api/engagements/"+id, map[string]any{"coverage_profile": "nope"}, http.StatusBadRequest)
}

func mustTask(t *testing.T, e *env, eng string) string {
	t.Helper()
	return str(e.expect(http.MethodPost, "/api/tasks", map[string]any{
		"engagement_id": eng, "goal": "profile matrix", "approval_mode": "semi",
	}, http.StatusCreated)["id"])
}

func TestCoverageTriage(t *testing.T) {
	e := newEnv(t)
	eng := e.expect(http.MethodPost, "/api/engagements", map[string]any{
		"name": "coverage-triage", "coverage_profile": "quick",
		"scope_rules": map[string]any{"allowed_domains": []string{"app.example.com"}, "allowed_schemes": []string{"https"}},
	}, http.StatusCreated)
	id := str(eng["id"])
	defer e.expect(http.MethodDelete, "/api/engagements/"+id+"?confirm=true", nil, http.StatusNoContent)

	e.expect(http.MethodPost, "/api/engagements/"+id+"/endpoints/import", map[string]any{
		"source": "js",
		"records": []any{
			map[string]any{"method": "GET", "url": "https://app.example.com/a"},
			map[string]any{"method": "GET", "url": "https://app.example.com/b?q=1"},
			map[string]any{"method": "POST", "url": "https://app.example.com/c"},
		},
	}, http.StatusOK)

	out := e.expect(http.MethodPost, "/api/engagements/"+id+"/coverage/triage", nil, http.StatusOK)
	if num(out["inserted"]) != 3 {
		t.Fatalf("triage inserted = %v want 3: %v", out["inserted"], out)
	}
	m := e.expect(http.MethodGet, "/api/engagements/"+id+"/coverage-matrix", nil, http.StatusOK)
	tests, _ := m["tests"].([]any)
	triaged := 0
	for _, raw := range tests {
		tt := obj(raw)
		if str(tt["result"]) == "inconclusive" {
			triaged++
			if c := str(tt["vulnerability_class"]); c != "SQLi" && c != "XSS" && c != "SSRF" {
				t.Fatalf("unexpected triaged class %q", c)
			}
		}
	}
	if triaged != 3 {
		t.Fatalf("triaged tests = %d want 3: %v", triaged, tests)
	}
	// A second run must not overwrite or duplicate existing tests.
	again := e.expect(http.MethodPost, "/api/engagements/"+id+"/coverage/triage", nil, http.StatusOK)
	if num(again["inserted"]) != 0 {
		t.Fatalf("second triage inserted = %v want 0", again["inserted"])
	}
}

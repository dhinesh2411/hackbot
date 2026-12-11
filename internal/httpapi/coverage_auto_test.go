package httpapi_test

import (
	"net/http"
	"testing"
)

func TestCoverageAutoUpdate(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "coverage-auto")
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)
	task := str(e.expect(http.MethodPost, "/api/tasks", map[string]any{
		"engagement_id": eng, "goal": "coverage auto", "approval_mode": "semi",
	}, http.StatusCreated)["id"])

	// Any tool evidence creates the endpoint inventory row.
	ev := e.expect(http.MethodPost, "/api/evidence", map[string]any{
		"task_id": task, "method": "GET", "url": "https://app.example.com/api/users?x=1",
		"source":   "tool",
		"request":  map[string]any{"method": "GET", "url": "https://app.example.com/api/users?x=1"},
		"response": map[string]any{"status": 200},
	}, http.StatusCreated)
	eps := e.expect(http.MethodGet, "/api/engagements/"+eng+"/endpoints", nil, http.StatusOK)
	if num(eps["total"]) != 1 {
		t.Fatalf("endpoint auto-create = %v", eps)
	}

	// Explicit clean coverage on a class.
	e.expect(http.MethodPost, "/api/evidence", map[string]any{
		"task_id": task, "method": "GET", "url": "https://app.example.com/api/users",
		"source":   "tool",
		"coverage": map[string]any{"vulnerability_class": "IDOR", "result": "tested_clean"},
		"request":  map[string]any{"method": "GET", "url": "https://app.example.com/api/users"},
		"response": map[string]any{"status": 403},
	}, http.StatusCreated)

	// A finding marks its endpoint × class × principal as vulnerable and the
	// finding keeps its endpoint identity for reports/API reads.
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": task, "title": "Reflected XSS in users", "severity": "high",
		"evidence_id": idOf(ev), "vulnerability_class": "XSS", "param": "x",
	}, http.StatusCreated)
	if str(f["vulnerability_class"]) != "XSS" {
		t.Fatalf("finding class = %v", f)
	}
	got := e.expect(http.MethodGet, "/api/findings/"+idOf(f), nil, http.StatusOK)
	if str(got["endpoint"]) != "app.example.com" || str(got["path"]) != "/api/users" || str(got["vulnerability_class"]) != "XSS" {
		t.Fatalf("finding identity lost: %v", got)
	}

	m := e.expect(http.MethodGet, "/api/engagements/"+eng+"/coverage-matrix", nil, http.StatusOK)
	tests, _ := m["tests"].([]any)
	var cleanIDOR, vulnXSS bool
	for _, raw := range tests {
		tt := obj(raw)
		if str(tt["vulnerability_class"]) == "IDOR" && str(tt["result"]) == "tested_clean" {
			cleanIDOR = true
		}
		if str(tt["vulnerability_class"]) == "XSS" && str(tt["result"]) == "tested_vulnerable" {
			vulnXSS = true
		}
	}
	if !cleanIDOR || !vulnXSS {
		t.Fatalf("coverage tests missing cleanIDOR=%v vulnXSS=%v: %v", cleanIDOR, vulnXSS, tests)
	}

	detail := e.expect(http.MethodGet, "/api/tasks/"+task, nil, http.StatusOK)
	// 1 endpoint × 8 classes × 1 unauthenticated identity.
	if num(detail["matrix_total"]) != 8 || num(detail["matrix_tested"]) < 2 {
		t.Fatalf("task matrix = total %v tested %v", detail["matrix_total"], detail["matrix_tested"])
	}
}

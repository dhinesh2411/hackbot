package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestReportHTMLAndAnnotationAndMemory(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "report-html", map[string]any{
		"allowed_domains": []string{"app.example.com"}, "allowed_schemes": []string{"https"},
	})
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)
	task := makeTask(t, e, eng)

	httpURL := "https://app.example.com/api/users?id=1"
	ev := makeEvidence(t, e, task, map[string]any{
		"method": "GET", "url": httpURL,
		"headers": map[string]string{"Accept": "application/json"},
	}, map[string]any{"status": 200, "body": `{"id":1,"email":"a@example.com"}`, "headers": map[string]string{"Content-Type": "application/json"}}, httpURL, "GET", 200, "")

	// Screenshot evidence with a tiny PNG, then annotate it.
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	shot := e.expect(http.MethodPost, "/api/evidence", map[string]any{
		"task_id": task, "method": "SCREENSHOT", "url": httpURL, "source": "tool",
		"request":  map[string]any{"method": "SCREENSHOT", "url": httpURL},
		"response": map[string]any{"status": 200, "body": png, "mime": "image/png", "encoding": "base64"},
	}, http.StatusCreated)
	shotID := idOf(shot)
	e.expect(http.MethodPatch, "/api/evidence/"+shotID+"/annotations", map[string]any{
		"annotations": []any{map[string]any{"x": 0.1, "y": 0.2, "w": 0.3, "h": 0.25, "label": "IDOR endpoint", "color": "red"}},
	}, http.StatusOK)

	find := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": task, "title": "IDOR on user profile", "severity": "high",
		"evidence_id": ev, "endpoint": "https://app.example.com", "method": "GET", "path": "/api/users",
		"vulnerability_class": "IDOR", "cvss_score": 7.5, "cvss_vector": "CVSS:3.1/AV:N/AC:L/PR:L/UI:N/S:U/C:H/I:N/A:N",
		"cwe": "CWE-639", "remediation": "Enforce object ownership checks server-side.",
		"status": "verified",
		"poc": map[string]any{
			"description": "The profile endpoint returns another user's record by ID.",
			"impact":      "Cross-account PII disclosure.",
			"steps":       []string{"Send the request with a victim id.", "Observe the returned email."},
		},
	}, http.StatusCreated)
	fid := idOf(find)

	// Learning memory was auto-created from the finding and can be listed/added.
	mems := e.expect(http.MethodGet, "/api/engagements/"+eng+"/memories", nil, http.StatusOK)
	if num(mems["total"]) < 1 {
		t.Fatalf("auto finding memory missing: %v", mems)
	}
	e.expect(http.MethodPost, "/api/engagements/"+eng+"/memories", map[string]any{
		"kind": "note", "title": "Operator note", "content": "Repeat IDOR checks on every numeric id.",
	}, http.StatusCreated)

	// Human-readable PoC endpoint.
	poc := e.expect(http.MethodGet, "/api/findings/"+fid+"/poc", nil, http.StatusOK)
	if steps, _ := poc["steps"].([]any); len(steps) != 2 {
		t.Fatalf("poc steps = %v", poc)
	}
	if !strings.Contains(str(poc["curl"]), "curl -sS -X GET") || !strings.Contains(str(poc["curl"]), "/api/users?id=1") {
		t.Fatalf("poc curl = %v", poc["curl"])
	}

	// Task HTML report (print mode) includes TCS logo, screenshot annotations, steps, curl and CVSS.
	code, body, hdr := e.raw(http.MethodGet, "/api/tasks/"+task+"/report.html?print=1")
	if code != http.StatusOK || !strings.HasPrefix(hdr.Get("Content-Type"), "text/html") {
		t.Fatalf("report.html = %d %q", code, hdr.Get("Content-Type"))
	}
	for _, want := range []string{
		"TCS", "data:image/png;base64,", "IDOR on user profile", "/api/users?id=1",
		"Steps to Reproduce", "curl -sS -X GET", "Enforce object ownership checks server-side.",
		"CVSS", "7.5", "IDOR endpoint", "2-of-2 verified", "window.print()",
		"INTERIM REPORT", "task status: queued",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("report.html missing %q", want)
		}
	}
	// The annotation label is inside the screenshot overlay.
	if !strings.Contains(body, "ann-box ann-red") {
		t.Errorf("report.html missing annotation overlay")
	}

	// Single-finding HTML report works too.
	code, body, _ = e.raw(http.MethodGet, "/api/findings/"+fid+"/report.html?print=1")
	if code != http.StatusOK || !strings.Contains(body, "IDOR on user profile") || !strings.Contains(body, "TCS") {
		t.Fatalf("finding report.html = %d", code)
	}

	// Engagement HTML report also works.
	code, body, _ = e.raw(http.MethodGet, "/api/engagements/"+eng+"/report.html")
	if code != http.StatusOK || !strings.Contains(body, "Security Assessment Findings Report") || !strings.Contains(body, "TCS") {
		t.Fatalf("engagement report.html = %d", code)
	}

	// Annotations reject out-of-range coordinates.
	bad := e.expect(http.MethodPatch, "/api/evidence/"+shotID+"/annotations", map[string]any{
		"annotations": []any{map[string]any{"x": 0.9, "y": 0.9, "w": 0.5, "h": 0.5, "label": "bad"}},
	}, http.StatusBadRequest)
	if errCode(bad) != "validation_error" {
		t.Fatalf("bad annotation = %v", bad)
	}
}

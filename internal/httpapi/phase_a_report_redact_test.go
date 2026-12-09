package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func reportRedactionFixture(t *testing.T, e *env, name string) (taskID, evidenceID string, secrets []string) {
	t.Helper()
	eng := makeEngagement(t, e, name)
	task := makeTask(t, e, eng)
	url := "https://app.example.com/api/items?access_token=QUERY_SECRET&safe=ok"
	secrets = []string{
		"QUERY_SECRET", "AUTH_SECRET", "COOKIE_SECRET", "PASS_SECRET", "TOKEN_SECRET",
		"SET_COOKIE_SECRET", "RESP_TOKEN_SECRET", "CSRF_SECRET", "POC_PASSWORD_SECRET",
		"POC_CLIENT_SECRET", "FORM_SECRET", "SESSION_TOKEN_SECRET", "XACCESS_SECRET",
		"JWT_SECRET", "OTPCODE_SECRET", "SAML_SECRET", "RAW_TOKEN_SECRET_1234567890",
	}
	ev := makeEvidence(t, e, task,
		map[string]any{
			"method": "POST", "url": url,
			"headers": map[string]string{"Authorization": "Bearer AUTH_SECRET", "Cookie": "sid=COOKIE_SECRET",
				"X-Access-Token": "XACCESS_SECRET", "X-Safe": "safe-header"},
			"body": `{"password":"PASS_SECRET","token":"TOKEN_SECRET","session_token":"SESSION_TOKEN_SECRET","jwt":"JWT_SECRET","otp_code":"OTPCODE_SECRET","saml_assertion":"SAML_SECRET","safe":"safe-body"}`,
		},
		map[string]any{
			"status":  200,
			"headers": map[string]string{"Set-Cookie": "sid=SET_COOKIE_SECRET; Path=/", "X-Safe": "safe-response-header"},
			"body":    `{"access_token":"RESP_TOKEN_SECRET","csrf":"CSRF_SECRET","safe":"safe-response"}`,
		}, url, "POST", 200, "")
	poc := map[string]any{
		"summary":   "safe-poc",
		"password":  "POC_PASSWORD_SECRET",
		"nested":    map[string]any{"client_secret": "POC_CLIENT_SECRET", "ok": "safe-poc-nested"},
		"raw":       "password=FORM_SECRET&safe=form-safe",
		"raw_token": "RAW_TOKEN_SECRET_1234567890",
	}
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": task, "title": "redaction fixture", "severity": "high", "poc": poc, "evidence_id": ev,
	}, http.StatusCreated)
	if str(f["id"]) == "" {
		t.Fatal("finding not created")
	}
	return task, ev, secrets
}

func TestTaskReportRedactsCredentials(t *testing.T) {
	e := newEnv(t)
	task, ev, secrets := reportRedactionFixture(t, e, "phase-a-task-redact")
	detail := e.expect(http.MethodGet, "/api/evidence/"+ev, nil, http.StatusOK)
	sha := str(detail["sha256"])
	if sha == "" {
		t.Fatal("evidence sha missing")
	}
	code, body, _ := e.raw(http.MethodGet, "/api/tasks/"+task+"/report.md")
	if code != http.StatusOK {
		t.Fatalf("report status %d", code)
	}
	for _, secret := range secrets {
		if strings.Contains(body, secret) {
			t.Fatalf("task report leaked %q", secret)
		}
	}
	for _, safe := range []string{"[REDACTED]", "safe-body", "safe-response", "safe-poc", "safe-poc-nested"} {
		if !strings.Contains(body, safe) {
			t.Fatalf("task report missing %q", safe)
		}
	}
	if !strings.Contains(body, sha) {
		t.Fatalf("task report dropped evidence sha %q", sha)
	}
}

func TestEngagementReportRedactsCredentials(t *testing.T) {
	e := newEnv(t)
	_, ev, secrets := reportRedactionFixture(t, e, "phase-a-engagement-redact")
	// Look up the engagement report through the task's engagement.
	detail := e.expect(http.MethodGet, "/api/evidence/"+ev, nil, http.StatusOK)
	taskID := str(detail["task_id"])
	task := e.expect(http.MethodGet, "/api/tasks/"+taskID, nil, http.StatusOK)
	engID := str(task["engagement_id"])
	code, body, _ := e.raw(http.MethodGet, "/api/engagements/"+engID+"/report.md")
	if code != http.StatusOK {
		t.Fatalf("engagement report status %d", code)
	}
	for _, secret := range secrets {
		if strings.Contains(body, secret) {
			t.Fatalf("engagement report leaked %q", secret)
		}
	}
	if !strings.Contains(body, "[REDACTED]") || !strings.Contains(body, "safe-body") {
		t.Fatal("engagement report missing redaction/safe content")
	}
}

func TestReportShowsPrincipalAndEndpoint(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase-a-report-context")
	task := makeTask(t, e, eng)
	pid := makePrincipal(t, e, eng, "report-user")
	url := "https://app.example.com/api/users/7?x=1"
	ev := makeEvidence(t, e, task,
		map[string]any{"method": "GET", "url": url, "headers": map[string]string{}, "body": nil},
		map[string]any{"status": 200, "body": `{"safe":"ok"}`}, url, "GET", 200, pid)
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": task, "title": "report context", "severity": "high", "poc": map[string]any{}, "evidence_id": ev,
	}, http.StatusCreated)
	fid := mustUUID(t, str(f["id"]))
	_ = testServer.Store().SetFindingFingerprint(context.Background(), fid, "fp-report-1")
	_ = testServer.Store().SetFindingVerification(context.Background(), fid, "eligible", "2-of-2 consistent", []byte("[]"))
	code, body, _ := e.raw(http.MethodGet, "/api/tasks/"+task+"/report.md")
	if code != http.StatusOK {
		t.Fatalf("report status %d", code)
	}
	for _, want := range []string{"Principal: report-user", "Endpoint: `GET app.example.com/api/users/7`", "Verification: eligible (2-of-2 consistent)", "Fingerprint: `fp-report-1`"} {
		if !strings.Contains(body, want) {
			t.Fatalf("report missing %q:\n%s", want, body)
		}
	}
}

func TestReportPDFRenders(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase-a-report-pdf")
	task := makeTask(t, e, eng)
	code, body, hdr := e.raw(http.MethodGet, "/api/tasks/"+task+"/report.pdf")
	if code != http.StatusOK {
		t.Fatalf("pdf status %d", code)
	}
	if hdr.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(body, "%PDF-1.4") {
		t.Fatalf("not a pdf: %s", hdr.Get("Content-Type"))
	}
	if len(body) < 500 {
		t.Fatalf("pdf too small: %d", len(body))
	}
}

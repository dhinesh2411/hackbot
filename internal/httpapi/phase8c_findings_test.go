package httpapi_test

import (
	"net/http"
	"testing"
)

func TestCreateFindingWithPrincipalAndFingerprint(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8c-find", map[string]any{
		"allowed_domains": []string{"app.example.com"}, "allowed_cidrs": []string{},
		"allowed_ports": []int{8443}, "allowed_schemes": []string{"https"},
	})
	task := makeTask(t, e, eng)
	pid := makePrincipal(t, e, eng, "user-a")
	ev := makeEvidence(t, e, task,
		map[string]any{"method": "GET", "url": "https://app.example.com:8443/api/users/7?x=1", "headers": map[string]string{"Content-Type": "application/json"}, "body": nil},
		map[string]any{"status": 200, "body": "{}"}, "https://app.example.com:8443/api/users/7?x=1", "GET", 200, pid)
	body := map[string]any{"task_id": task, "title": "IDOR on user object", "severity": "high", "poc": map[string]any{}, "evidence_id": ev}
	f := e.expect(http.MethodPost, "/api/findings", body, http.StatusCreated)
	if str(f["principal_id"]) != pid || str(f["endpoint"]) != "app.example.com:8443" || str(f["method"]) != "GET" || str(f["path"]) != "/api/users/7" || str(f["fingerprint"]) == "" {
		t.Fatalf("bad finding: %#v", f)
	}
	f2 := e.expect(http.MethodPost, "/api/findings", body, http.StatusOK)
	if str(f2["id"]) != str(f["id"]) {
		t.Fatalf("dedupe failed: %v vs %v", f["id"], f2["id"])
	}
	co := e.expect(http.MethodGet, "/api/findings/"+str(f["id"])+"/contributions", nil, http.StatusOK)
	if len(items(co)) < 1 {
		t.Fatalf("contributions=%v", co)
	}
}

func TestFindingDuplicateEmptyEvidenceDoesNotReplace(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8c-dup", map[string]any{"allowed_domains": []string{"app.example.com"}, "allowed_cidrs": []string{}, "allowed_ports": []int{443}, "allowed_schemes": []string{"https"}})
	task := makeTask(t, e, eng)
	url := "https://app.example.com/api/dup"
	strong := makeEvidence(t, e, task, map[string]any{"method": "GET", "url": url}, map[string]any{"status": 200, "body": "REAL_SECRET"}, url, "GET", 200, "")
	body := map[string]any{"task_id": task, "title": "IDOR dup", "severity": "high", "poc": map[string]any{}, "evidence_id": strong, "vulnerability_class": "IDOR"}
	f := e.expect(http.MethodPost, "/api/findings", body, http.StatusCreated)
	empty := makeEvidence(t, e, task, map[string]any{"method": "GET", "url": url}, map[string]any{"status": 404, "body": ""}, url, "GET", 404, "")
	f2 := e.expect(http.MethodPost, "/api/findings", map[string]any{"task_id": task, "title": "IDOR dup", "severity": "high", "poc": map[string]any{}, "evidence_id": empty, "vulnerability_class": "IDOR"}, http.StatusOK)
	if str(f2["id"]) != str(f["id"]) {
		t.Fatalf("dedupe failed")
	}
	if str(f2["evidence_id"]) != strong {
		t.Fatalf("empty evidence replaced real: %#v", f2)
	}
}

func TestFindingSeverityUpgradeOnDuplicate(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "phase8c-sev", map[string]any{"allowed_domains": []string{"app.example.com"}, "allowed_cidrs": []string{}, "allowed_ports": []int{443}, "allowed_schemes": []string{"https"}})
	task := makeTask(t, e, eng)
	url := "https://app.example.com/api/sev"
	ev := makeEvidence(t, e, task, map[string]any{"method": "GET", "url": url}, map[string]any{"status": 200, "body": "REAL"}, url, "GET", 200, "")
	base := map[string]any{"task_id": task, "title": "IDOR sev", "severity": "low", "poc": map[string]any{}, "evidence_id": ev, "vulnerability_class": "IDOR"}
	f := e.expect(http.MethodPost, "/api/findings", base, http.StatusCreated)
	hi := e.expect(http.MethodPost, "/api/findings", map[string]any{"task_id": task, "title": "IDOR sev", "severity": "critical", "poc": map[string]any{}, "evidence_id": ev, "vulnerability_class": "IDOR"}, http.StatusOK)
	if str(hi["id"]) != str(f["id"]) || str(hi["severity"]) != "critical" {
		t.Fatalf("severity upgrade failed: %#v", hi)
	}
	lo := e.expect(http.MethodPost, "/api/findings", map[string]any{"task_id": task, "title": "IDOR sev", "severity": "low", "poc": map[string]any{}, "evidence_id": ev, "vulnerability_class": "IDOR"}, http.StatusOK)
	if str(lo["severity"]) != "critical" {
		t.Fatalf("severity downgraded: %#v", lo)
	}
}

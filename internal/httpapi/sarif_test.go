package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestSARIFAndReportFields(t *testing.T) {
	e := newEnv(t)
	eng := e.expect(http.MethodPost, "/api/engagements", map[string]any{
		"name": "SARIF lab",
		"scope_rules": map[string]any{
			"allowed_domains": []string{"app.example.com"},
			"allowed_schemes": []string{"https"},
		},
	}, http.StatusCreated)
	engID := idOf(eng)
	prof := e.expect(http.MethodPost, "/api/llm-profiles", map[string]any{
		"name": "sarif-test", "format": "openai-compatible",
		"base_url": "http://127.0.0.1:1", "model": "test", "api_key": "sk-test-sarif",
	}, http.StatusCreated)
	task := e.expect(http.MethodPost, "/api/tasks", map[string]any{
		"engagement_id": engID, "goal": "sarif export",
		"llm_profile_id": idOf(prof), "budget_tokens": 1000, "budget_turns": 10,
	}, http.StatusCreated)
	taskID := idOf(task)

	ev := e.expect(http.MethodPost, "/api/evidence", map[string]any{
		"task_id": taskID, "method": "GET", "url": "https://app.example.com/search?q=x",
		"source":   "tool",
		"request":  map[string]any{"method": "GET", "url": "https://app.example.com/search?q=x"},
		"response": map[string]any{"status": 200, "body": "<script>alert(1)</script>"},
	}, http.StatusCreated)

	f := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": taskID, "title": "Reflected XSS", "severity": "high",
		"evidence_id": idOf(ev),
		"cvss_vector": "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:P/VC:H/VI:H/VA:N/SC:N/SI:N/SA:N",
		"cvss_score":  8.7,
		"vrt":         "Cross-Site Scripting (XSS)",
		"cwe":         "CWE-79",
		"remediation": "Encode the q parameter before writing it into HTML.",
	}, http.StatusCreated)
	if num(f["cvss_score"]) != 8 || str(f["cwe"]) != "CWE-79" || str(f["vrt"]) == "" {
		t.Fatalf("finding fields = %v", f)
	}

	code, raw, _ := e.raw(http.MethodGet, "/api/tasks/"+taskID+"/report.sarif")
	if code != http.StatusOK {
		t.Fatalf("sarif status = %d", code)
	}
	var doc struct {
		Version string `json:"version"`
		Runs    []struct {
			Tool struct {
				Driver struct {
					Name  string `json:"name"`
					Rules []struct {
						ID string `json:"id"`
					} `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			Results []struct {
				RuleID    string                `json:"ruleId"`
				Level     string                `json:"level"`
				Message   struct{ Text string } `json:"message"`
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
					} `json:"physicalLocation"`
				} `json:"locations"`
				Properties map[string]any `json:"properties"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("sarif json: %v\n%s", err, raw)
	}
	if doc.Version != "2.1.0" || len(doc.Runs) != 1 || len(doc.Runs[0].Results) != 1 {
		t.Fatalf("sarif shape = %+v", doc)
	}
	res := doc.Runs[0].Results[0]
	if res.RuleID != "CWE-79" || res.Level != "error" {
		t.Fatalf("sarif result = %+v", res)
	}
	if len(res.Locations) != 1 || !strings.Contains(res.Locations[0].PhysicalLocation.ArtifactLocation.URI, "app.example.com") {
		t.Fatalf("sarif location = %+v", res.Locations)
	}
	if res.Properties["cvss_score"] == nil || res.Properties["remediation"] == nil {
		t.Fatalf("sarif properties = %+v", res.Properties)
	}

	_, body, _ := e.raw(http.MethodGet, "/api/tasks/"+taskID+"/report.md")
	if !strings.Contains(body, "CVSS: 8.7") || !strings.Contains(body, "CWE-79") || !strings.Contains(body, "Encode the q parameter") {
		t.Fatalf("report missing fields:\n%s", body)
	}
}

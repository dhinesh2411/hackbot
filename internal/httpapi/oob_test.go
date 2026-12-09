package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestOOBCollector(t *testing.T) {
	e := newEnv(t)

	eng := e.expect(http.MethodPost, "/api/engagements", map[string]any{
		"name": "OOB lab",
		"scope_rules": map[string]any{
			"allowed_domains": []string{"app.example.com"},
			"allowed_schemes": []string{"https"},
		},
	}, http.StatusCreated)
	engID := idOf(eng)

	prof := e.expect(http.MethodPost, "/api/llm-profiles", map[string]any{
		"name": "oob-test", "format": "openai-compatible",
		"base_url": "http://127.0.0.1:1", "model": "test", "api_key": "sk-test-oob",
	}, http.StatusCreated)

	task := e.expect(http.MethodPost, "/api/tasks", map[string]any{
		"engagement_id": engID, "goal": "blind callback test",
		"llm_profile_id": idOf(prof), "budget_tokens": 1000, "budget_turns": 10,
	}, http.StatusCreated)
	taskID := idOf(task)

	tok := e.expect(http.MethodPost, "/api/tasks/"+taskID+"/oob", map[string]any{
		"label": "blind-ssrf",
	}, http.StatusCreated)
	token := str(tok["token"])
	callback := str(tok["url"])
	if token == "" || !strings.Contains(callback, "/oob/"+token) {
		t.Fatalf("token response = %v", tok)
	}

	// The callback is public (no bearer) and any method/sub-path is captured.
	req, err := http.NewRequest(http.MethodPost, callback+"/exfil?src=test", strings.NewReader("callback-body"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-OOB-Test", "yes")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("callback status = %d", resp.StatusCode)
	}

	list := e.expect(http.MethodGet, "/api/tasks/"+taskID+"/oob", nil, http.StatusOK)
	tokens, _ := list["tokens"].([]any)
	hits, _ := list["hits"].([]any)
	if len(tokens) != 1 || len(hits) != 1 {
		t.Fatalf("oob list = %v", list)
	}
	hit := obj(hits[0])
	if str(hit["method"]) != http.MethodPost || str(hit["body"]) != "callback-body" || str(hit["query"]) != "src=test" {
		t.Fatalf("hit = %v", hit)
	}
	if num(tokens[0].(map[string]any)["hits"]) != 1 {
		t.Fatalf("token hit count = %v", tokens[0])
	}

	ev := e.expect(http.MethodPost, "/api/tasks/"+taskID+"/oob/hits/"+str(hit["id"])+"/evidence", nil, http.StatusCreated)
	if str(ev["source"]) != "oob" || str(ev["method"]) != http.MethodPost {
		t.Fatalf("oob evidence = %v", ev)
	}

	f := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": taskID, "title": "Blind SSRF callback", "severity": "high",
		"evidence_id": idOf(ev),
	}, http.StatusCreated)
	if str(f["evidence_id"]) != idOf(ev) {
		t.Fatalf("finding evidence = %v", f)
	}

	// Unknown tokens are not recorded.
	bad, _ := http.Get(testBaseURL + "/oob/does-not-exist")
	if bad == nil || bad.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown token status = %v", bad)
	}
	if bad != nil {
		bad.Body.Close()
	}
}

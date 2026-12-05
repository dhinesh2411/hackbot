package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/cryptoutil"
	"github.com/dhinesh2411/hackbot/internal/opencode"
	"github.com/dhinesh2411/hackbot/internal/orchestrator"
)

type scriptedRunner struct {
	t          *testing.T
	mu         sync.Mutex
	rounds     map[string]int
	outOfScope bool
}

func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, e := range env {
		if k, v, ok := strings.Cut(e, "="); ok {
			m[k] = v
		}
	}
	return m
}

func (r *scriptedRunner) api(ctx context.Context, base, token, method, path string, body any) (int, map[string]any) {
	r.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rdr)
	if err != nil {
		r.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (r *scriptedRunner) Run(ctx context.Context, spec opencode.SessionSpec, sink opencode.Sink) (opencode.Result, error) {
	env := envMap(spec.Env)
	base, token := env["HACKBOT_API_URL"], env["HACKBOT_API_TOKEN"]
	taskID, sessionID := env["HACKBOT_TASK_ID"], env["HACKBOT_SESSION_ID"]
	sink.OnSessionID("fake-" + spec.SessionID.String())
	sink.OnUsage(opencode.Usage{InputTokens: 1000, OutputTokens: 100, Turns: 1})
	res := opencode.Result{OpenCodeSessionID: "fake-" + spec.SessionID.String(), Usage: opencode.Usage{InputTokens: 1000, OutputTokens: 100, Turns: 1}}
	outDir := filepath.Join(spec.Workspace, "output")
	_ = os.MkdirAll(outDir, 0o700)

	switch spec.Agent {
	case "planner":
		r.mu.Lock()
		r.rounds[taskID]++
		round := r.rounds[taskID]
		r.mu.Unlock()
		if round == 1 {
			code, task := r.api(ctx, base, token, http.MethodGet, "/api/tasks/"+taskID, nil)
			if code != 200 {
				r.t.Fatalf("load task: %d", code)
			}
			eng := str(task["engagement_id"])
			code, assets := r.api(ctx, base, token, http.MethodGet, "/api/engagements/"+eng+"/assets", nil)
			if code != 200 || len(items(assets)) == 0 {
				r.t.Fatalf("load assets: %d %v", code, assets)
			}
			assetID := str(obj(items(assets)[0])["id"])
			doc := map[string]any{"intents": []any{map[string]any{
				"goal":      "Fetch http://127.0.0.1:19090/api/users and record a high finding",
				"rationale": "exercise the gate and evidence path",
				"asset_ids": []string{assetID},
			}}}
			b, _ := json.Marshal(doc)
			if err := os.WriteFile(filepath.Join(outDir, "intents.json"), b, 0o600); err != nil {
				r.t.Fatal(err)
			}
			res.Text = "planned 1 intent"
		} else {
			if err := os.WriteFile(filepath.Join(outDir, "intents.json"), []byte(`{"intents":[]}`), 0o600); err != nil {
				r.t.Fatal(err)
			}
			res.Text = "no new intents"
		}
	case "worker":
		// (a) out-of-scope target: must be 403 and never become a pending human approval.
		code, out := r.api(ctx, base, token, http.MethodPost, "/api/tasks/"+taskID+"/tool-calls", map[string]any{
			"session_id": sessionID, "tool_name": "hackbot_http_request",
			"input": map[string]any{"method": "GET", "url": "http://127.0.0.1:19091/out"},
		})
		if code != 403 || errCode(out) != "scope_denied" {
			r.t.Fatalf("out-of-scope gate = %d %v", code, out)
		}
		r.mu.Lock()
		r.outOfScope = true
		r.mu.Unlock()

		// (b) in-scope GET auto-approved, then (c) evidence + high finding.
		code, out = r.api(ctx, base, token, http.MethodPost, "/api/tasks/"+taskID+"/tool-calls", map[string]any{
			"session_id": sessionID, "tool_name": "hackbot_http_request",
			"input": map[string]any{"method": "GET", "url": "http://127.0.0.1:19090/api/users"},
		})
		if code != 200 || str(out["decision"]) != "auto_approved" {
			r.t.Fatalf("in-scope gate = %d %v", code, out)
		}
		callID := str(out["tool_call_id"])
		code, ev := r.api(ctx, base, token, http.MethodPost, "/api/evidence", map[string]any{
			"request":  map[string]any{"method": "GET", "url": "http://127.0.0.1:19090/api/users"},
			"response": map[string]any{"status": 200, "body": `[{"id":1,"email":"a@example.test"}]`},
			"method":   "GET", "url": "http://127.0.0.1:19090/api/users",
			"status_code": 200, "source": "tool",
		})
		if code != 201 {
			r.t.Fatalf("evidence = %d %v", code, ev)
		}
		evID := str(ev["id"])
		code, finding := r.api(ctx, base, token, http.MethodPost, "/api/findings", map[string]any{
			"task_id": taskID, "node_id": env["HACKBOT_INTENT_NODE_ID"],
			"title": "Lab user list exposed", "severity": "high",
			"poc":         map[string]any{"curl": "curl http://127.0.0.1:19090/api/users"},
			"evidence_id": evID, "status": "unverified",
		})
		if code != 201 {
			r.t.Fatalf("finding = %d %v", code, finding)
		}
		code, _ = r.api(ctx, base, token, http.MethodPatch, "/api/tool-calls/"+callID, map[string]any{
			"status": "completed", "output": map[string]any{"status": 200}, "evidence_id": evID,
		})
		if code != 200 {
			r.t.Fatalf("complete tool call = %d", code)
		}
		rep := map[string]any{
			"facts": []any{map[string]any{
				"claim": "GET /api/users returned user data", "evidence_id": evID,
			}},
			"hints":      []any{map[string]any{"text": "try the POST endpoint next"}},
			"new_assets": []any{},
		}
		b, _ := json.Marshal(rep)
		if err := os.WriteFile(filepath.Join(outDir, "worker_report.json"), b, 0o600); err != nil {
			r.t.Fatal(err)
		}
		res.Text = "worker done"
	default:
		r.t.Fatalf("unexpected agent %q", spec.Agent)
	}
	return res, nil
}

func TestOrchestratorPlannerLoop(t *testing.T) {
	e := newEnv(t)
	created := e.expect(http.MethodPost, "/api/engagements", map[string]any{
		"name": "orchestrator-test",
		"scope_rules": map[string]any{
			"allowed_cidrs":   []string{"127.0.0.1/32"},
			"allowed_ports":   []int{19090},
			"allowed_schemes": []string{"http"},
		},
	}, http.StatusCreated)
	engID := idOf(created)
	e.expect(http.MethodPost, "/api/engagements/"+engID+"/assets", map[string]any{
		"type": "ip", "value": "127.0.0.1",
	}, http.StatusCreated)
	profile := e.expect(http.MethodPost, "/api/llm-profiles", map[string]any{
		"name": "fake-native-" + uuid.NewString()[:8], "format": "native", "base_url": "", "model": "fake/model",
	}, http.StatusCreated)
	profID := idOf(profile)
	task := e.expect(http.MethodPost, "/api/tasks", map[string]any{
		"engagement_id": engID, "goal": "exercise the planner loop",
		"llm_profile_id": profID, "budget_tokens": 1000000, "budget_turns": 100,
		"max_workers": 2, "role_profiles": map[string]any{"worker": profID},
	}, http.StatusCreated)
	taskID := idOf(task)

	cipher, err := cryptoutil.New(bytes.Repeat([]byte{0x22}, 32))
	if err != nil {
		t.Fatal(err)
	}
	token, err := testServer.ServiceToken()
	if err != nil {
		t.Fatal(err)
	}
	runner := &scriptedRunner{t: t, rounds: map[string]int{}}
	mgr := orchestrator.New(testServer.Store(), orchestrator.Config{
		WorkDir: t.TempDir(), APIURL: testBaseURL, SessionTimeout: 10 * time.Second,
		PlannerTimeout: 10 * time.Second, MaxPlannerRounds: 3, MaxIntentsPerRound: 2,
		FindingThreshold: "high", ApprovalTimeout: time.Minute,
	}, cipher, runner, token, testServer.PublishEvent, slog.New(slog.NewTextHandler(io.Discard, nil)))
	mgr.SetAPIURL(testBaseURL)
	testServer.SetTaskRunner(mgr)

	e.expect(http.MethodPost, "/api/tasks/"+taskID+"/start", nil, http.StatusAccepted)

	deadline := time.Now().Add(20 * time.Second)
	var status string
	for time.Now().Before(deadline) {
		tk := e.expect(http.MethodGet, "/api/tasks/"+taskID, nil, http.StatusOK)
		status = str(tk["status"])
		if status == "completed" || status == "failed" || status == "cancelled" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if status != "completed" {
		t.Fatalf("task status = %q", status)
	}
	if !runner.outOfScope {
		t.Fatal("worker did not attempt the out-of-scope call")
	}

	sessions := e.expect(http.MethodGet, "/api/tasks/"+taskID+"/sessions", nil, http.StatusOK)
	roles := map[string]int{}
	for _, it := range items(sessions) {
		roles[str(obj(it)["agent_role"])]++
	}
	if roles["planner"] < 2 || roles["worker"] < 1 {
		t.Fatalf("sessions = %v", roles)
	}

	tcs := e.expect(http.MethodGet, "/api/tasks/"+taskID+"/tool-calls?limit=100", nil, http.StatusOK)
	var sawBlocked, sawCompleted bool
	for _, it := range items(tcs) {
		tc := obj(it)
		switch str(tc["status"]) {
		case "scope_blocked":
			sawBlocked = true
			if !strings.Contains(str(tc["target"]), "19091") {
				t.Fatalf("blocked target = %v", tc["target"])
			}
		case "completed":
			sawCompleted = true
			if str(tc["evidence_id"]) == "" {
				t.Fatalf("completed call missing evidence: %v", tc)
			}
		}
	}
	if !sawBlocked || !sawCompleted {
		t.Fatalf("tool calls missing outcomes: %v", tcs)
	}

	aps := e.expect(http.MethodGet, "/api/approvals?status=all&task_id="+taskID, nil, http.StatusOK)
	var deniedSystem, approvedRule bool
	for _, it := range items(aps) {
		a := obj(it)
		if str(a["decision"]) == "denied" && str(a["decided_by"]) == "system" {
			deniedSystem = true
		}
		if str(a["decision"]) == "approved" && str(a["decided_by"]) == "rule" {
			approvedRule = true
		}
		if str(a["decision"]) == "pending" {
			t.Fatalf("unexpected pending approval: %v", a)
		}
	}
	if !deniedSystem || !approvedRule {
		t.Fatalf("approvals = %v", aps)
	}

	fs := e.expect(http.MethodGet, "/api/findings?task_id="+taskID, nil, http.StatusOK)
	if len(items(fs)) != 1 {
		t.Fatalf("findings = %v", fs)
	}
	f := obj(items(fs)[0])
	if str(f["severity"]) != "high" || str(f["evidence_id"]) == "" {
		t.Fatalf("finding = %v", f)
	}
	ev := e.expect(http.MethodGet, "/api/evidence/"+str(f["evidence_id"]), nil, http.StatusOK)
	if str(ev["url"]) != "http://127.0.0.1:19090/api/users" {
		t.Fatalf("evidence = %v", ev)
	}

	usage := e.expect(http.MethodGet, "/api/tasks/"+taskID+"/usage", nil, http.StatusOK)
	if num(obj(usage["totals"])["tokens"]) <= 0 {
		t.Fatalf("usage = %v", usage)
	}

	preview := e.expect(http.MethodGet, "/api/tasks/"+taskID+"/opencode-config?role=worker", nil, http.StatusOK)
	if str(preview["model"]) != "fake/model" {
		t.Fatalf("preview model = %v", preview["model"])
	}
	cfgText, _ := json.Marshal(preview["config"])
	if !strings.Contains(string(cfgText), "hackbot_http_request") || !strings.Contains(string(cfgText), `"*":"deny"`) {
		t.Fatalf("preview config = %s", cfgText)
	}

	graph := e.expect(http.MethodGet, "/api/tasks/"+taskID+"/graph", nil, http.StatusOK)
	types := map[string]int{}
	for _, n := range graph["nodes"].([]any) {
		types[str(obj(n)["type"])]++
	}
	if types["goal"] != 1 || types["intent"] < 1 || types["fact"] < 1 {
		t.Fatalf("graph node types = %v", types)
	}

	code, _, _ := e.raw(http.MethodGet, "/ui/tasks/"+taskID)
	if code != http.StatusOK {
		t.Fatalf("ui status = %d", code)
	}
}

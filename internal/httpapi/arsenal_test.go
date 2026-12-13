package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// fakeStartRunner satisfies httpapi.TaskRunner for the start-path test. It
// records nothing and lets the HTTP handler return 202.
type fakeStartRunner struct{}

func (fakeStartRunner) Start(uuid.UUID) error { return nil }
func (fakeStartRunner) Stop(uuid.UUID) error  { return nil }
func (fakeStartRunner) Pause(uuid.UUID) error { return nil }
func (fakeStartRunner) PreviewConfig(context.Context, uuid.UUID, string) (string, json.RawMessage, error) {
	return "", json.RawMessage("{}"), nil
}
func (fakeStartRunner) ResolvedAgents(context.Context, uuid.UUID) (json.RawMessage, error) {
	return json.RawMessage("{}"), nil
}
func (fakeStartRunner) Helper(context.Context, *uuid.UUID, string) (string, error) { return "", nil }
func (fakeStartRunner) RetestFinding(context.Context, uuid.UUID) (*model.FindingRetest, error) {
	return &model.FindingRetest{}, nil
}

func TestRedTeamArsenal(t *testing.T) {
	e := newEnv(t)

	list := e.expect(http.MethodGet, "/api/red-team/arsenal?limit=5", nil, http.StatusOK)
	if num(list["total"]) < 900 {
		t.Fatalf("arsenal total = %v", list["total"])
	}
	if len(items(list)) != 5 {
		t.Fatalf("arsenal page = %v", list)
	}
	facets := obj(list["facets"])
	if num(facets["total"]) < 900 || num(facets["native"]) < 20 {
		t.Fatalf("facets = %v", facets)
	}
	if str(list["source"]) == "" {
		t.Fatalf("arsenal source empty")
	}

	native := e.expect(http.MethodGet, "/api/red-team/arsenal?q=nmap&native=1&limit=20", nil, http.StatusOK)
	foundNative := false
	for _, raw := range items(native) {
		it := obj(raw)
		if str(it["tool_slug"]) == "nmap" && str(it["adapter"]) == "native" {
			foundNative = true
		}
	}
	if !foundNative {
		t.Fatalf("native nmap missing: %v", native)
	}

	item := e.expect(http.MethodGet, "/api/red-team/arsenal/adstrike", nil, http.StatusOK)
	if str(item["adapter"]) != "external" || str(item["phase"]) != "privilege_escalation" {
		t.Fatalf("adstrike item = %v", item)
	}
	e.expect(http.MethodGet, "/api/red-team/arsenal/does-not-exist", nil, http.StatusNotFound)

	templates := e.expect(http.MethodGet, "/api/red-team/templates", nil, http.StatusOK)
	if num(templates["total"]) < 6 {
		t.Fatalf("templates = %v", templates)
	}

	eng := makeEngagement(t, e, "arsenal-playbook")
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)

	code, body, hdr := e.raw(http.MethodGet, "/api/red-team/arsenal/nmap/playbook.md?engagement_id="+eng)
	if code != http.StatusOK || !strings.HasSuffix(hdr.Get("Content-Type"), "text/markdown; charset=utf-8") {
		t.Fatalf("playbook = %d %q\n%s", code, hdr.Get("Content-Type"), body)
	}
	for _, want := range []string{"Playbook: Nmap", "Authorization and scope", "arsenal-playbook", "Native adapter", "scope gate", "hackbot_record_finding"} {
		if !strings.Contains(body, want) {
			t.Errorf("playbook missing %q", want)
		}
	}

	enabled := e.expect(http.MethodPost, "/api/engagements/"+eng+"/arsenal/nmap/enable", nil, http.StatusOK)
	if num(enabled["enabled"]) < 1 {
		t.Fatalf("enable response = %v", enabled)
	}
	tools := e.expect(http.MethodGet, "/api/engagements/"+eng+"/tools", nil, http.StatusOK)
	nmapOn := false
	for _, raw := range items(tools) {
		it := obj(raw)
		if str(it["slug"]) == "nmap" && it["enabled"] == true {
			nmapOn = true
		}
	}
	if !nmapOn {
		t.Fatalf("nmap not enabled in toolset: %v", tools)
	}
	bad := e.expect(http.MethodPost, "/api/engagements/"+eng+"/arsenal/pyrit/enable", nil, http.StatusBadRequest)
	if errCode(bad) != "validation_error" {
		t.Fatalf("external enable = %v", bad)
	}
	tier3 := e.expect(http.MethodPost, "/api/engagements/"+eng+"/arsenal/sherlock/enable", nil, http.StatusBadRequest)
	if errCode(tier3) != "validation_error" {
		t.Fatalf("tier-3 enable = %v", tier3)
	}
}

func TestRedTeamPlanTemplate(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "arsenal-plan-template")
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)

	out := e.expect(http.MethodPost, "/api/red-team-activities/plan", map[string]any{
		"engagement_id": eng, "objective": "Prove AI agent data leakage",
		"template": "ai-red-team",
	}, http.StatusOK)
	if str(out["template"]) != "ai-red-team" {
		t.Fatalf("plan template = %v", out)
	}
	phases := out["phases"].([]any)
	if len(phases) != 7 {
		t.Fatalf("plan phases = %d", len(phases))
	}
	first := obj(phases[0])
	if len(first["technique_ids"].([]any)) == 0 || len(first["tool_slugs"].([]any)) == 0 {
		t.Fatalf("plan phase missing tactics/tools: %v", first)
	}
	hasAI := false
	for _, slug := range first["tool_slugs"].([]any) {
		if str(slug) == "pyrit" || str(slug) == "giskard-oss" {
			hasAI = true
		}
	}
	if !hasAI {
		t.Fatalf("AI template did not recommend AI tools: %v", first)
	}

	act := e.expect(http.MethodPost, "/api/engagements/"+eng+"/red-team-activities", map[string]any{
		"name": "AI runbook", "objective": "Prove AI agent data leakage",
		"adversary_profile": "AI/LLM agent", "authorization_ref": "ROE-AI-1",
		"phases": phases, "status": "active",
	}, http.StatusCreated)
	code, body, _ := e.raw(http.MethodGet, "/api/red-team-activities/"+idOf(act)+"/runbook.md")
	if code != http.StatusOK {
		t.Fatalf("runbook status = %d", code)
	}
	for _, want := range []string{"Operation runbook: AI runbook", "Phase 1", "Checklist", "pyrit", "Scope:", "Stop conditions"} {
		if !strings.Contains(body, want) {
			t.Errorf("runbook missing %q", want)
		}
	}
}

func TestFullAutoActivatesRedTeamActivity(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "full-auto-activity")
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)

	act := e.expect(http.MethodPost, "/api/engagements/"+eng+"/red-team-activities", map[string]any{
		"name": "draft no-auth activity", "objective": "prove impact",
	}, http.StatusCreated)
	actID := idOf(act)
	if str(act["status"]) != "draft" {
		t.Fatalf("activity status = %v", act)
	}

	task := e.expect(http.MethodPost, "/api/tasks", map[string]any{
		"engagement_id": eng, "goal": "full auto activity start",
		"approval_mode": "full-auto", "red_team_activity_id": actID,
		"budget_tokens": 1000, "budget_turns": 5,
	}, http.StatusCreated)
	if str(task["approval_mode"]) != "auto" {
		t.Fatalf("alias approval_mode = %v", task)
	}
	// Human aliases normalise too.
	human := e.expect(http.MethodPost, "/api/tasks", map[string]any{
		"engagement_id": eng, "goal": "human mode alias", "approval_mode": "human",
	}, http.StatusCreated)
	if str(human["approval_mode"]) != "manual" {
		t.Fatalf("human alias = %v", human)
	}
	e.expect(http.MethodPost, "/api/tasks", map[string]any{
		"engagement_id": eng, "goal": "bad mode", "approval_mode": "sometimes",
	}, http.StatusBadRequest)

	testServer.SetTaskRunner(fakeStartRunner{})
	defer testServer.SetTaskRunner(nil)
	e.expect(http.MethodPost, "/api/tasks/"+idOf(task)+"/start", nil, http.StatusAccepted)

	after := e.expect(http.MethodGet, "/api/red-team-activities/"+actID, nil, http.StatusOK)
	if str(after["status"]) != "active" {
		t.Fatalf("activity was not auto-activated: %v", after)
	}
	if str(after["authorization_ref"]) == "" {
		t.Fatalf("activity authorization not filled: %v", after)
	}
	if len(after["phases"].([]any)) != 7 {
		t.Fatalf("activity phases not generated: %v", after["phases"])
	}
}

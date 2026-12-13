package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestRedTeamActivity(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "red-team-activity")
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)

	plan := e.expect(http.MethodPost, "/api/red-team-activities/plan", map[string]any{
		"engagement_id": eng, "objective": "Foothold to objective data",
		"adversary_profile": "FIN7-like",
	}, http.StatusOK)
	phases, _ := plan["phases"].([]any)
	if len(phases) < 5 {
		t.Fatalf("plan phases = %v", plan)
	}

	// Activation without authorization/phases is rejected.
	draft := e.expect(http.MethodPost, "/api/engagements/"+eng+"/red-team-activities", map[string]any{
		"name": "draft activity", "objective": "draft",
	}, http.StatusCreated)
	draftID := idOf(draft)
	bad := e.expect(http.MethodPatch, "/api/red-team-activities/"+draftID, map[string]any{"status": "active"}, http.StatusBadRequest)
	if errCode(bad) != "validation_error" {
		t.Fatalf("activation without auth = %v", bad)
	}
	if msg := str(obj(bad["error"])["message"]); !strings.Contains(msg, "authorization_ref") {
		t.Fatalf("activation error must name the missing field: %q", msg)
	}

	activity := e.expect(http.MethodPost, "/api/engagements/"+eng+"/red-team-activities", map[string]any{
		"name": "authorized activity", "objective": "Foothold to objective data",
		"adversary_profile": "FIN7-like", "rules_of_engagement": "No DoS; no data retention.",
		"authorization_ref": "ROE-123", "phases": phases, "status": "active",
	}, http.StatusCreated)
	activityID := idOf(activity)

	task := e.expect(http.MethodPost, "/api/tasks", map[string]any{
		"engagement_id": eng, "goal": "Execute activity recon phase",
		"red_team_activity_id": activityID, "approval_mode": "semi",
	}, http.StatusCreated)
	_ = idOf(task)
	if str(task["red_team_activity_id"]) != activityID {
		t.Fatalf("task activity = %v", task)
	}

	list := e.expect(http.MethodGet, "/api/tasks?activity_id="+activityID, nil, http.StatusOK)
	if num(list["total"]) != 1 {
		t.Fatalf("activity tasks = %v", list)
	}
	detail := e.expect(http.MethodGet, "/api/red-team-activities/"+activityID, nil, http.StatusOK)
	if len(detail["tasks"].([]any)) != 1 {
		t.Fatalf("activity detail = %v", detail)
	}

	code, body, _ := e.raw(http.MethodGet, "/api/red-team-activities/"+activityID+"/report.md")
	if code != http.StatusOK || !strings.Contains(body, "authorized activity") || !strings.Contains(body, "ROE-123") {
		t.Fatalf("activity report = %d\n%s", code, body)
	}

	// Invalid ATT&CK ID rejected.
	badPlan := e.expect(http.MethodPost, "/api/engagements/"+eng+"/red-team-activities", map[string]any{
		"name": "bad plan", "phases": []any{map[string]any{"phase": "recon", "goal": "x", "technique_ids": []string{"T9999"}}},
	}, http.StatusBadRequest)
	if errCode(badPlan) != "validation_error" {
		t.Fatalf("invalid technique = %v", badPlan)
	}
}

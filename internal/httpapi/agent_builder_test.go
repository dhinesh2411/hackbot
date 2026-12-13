package httpapi_test

import (
	"net/http"
	"testing"
)

func TestAgentBuilderAndTaskAttachment(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "agent-builder")
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)

	// Target context: a WordPress asset should steer the deterministic fallback
	// (and the LLM prompt) toward the WordPress tool subset.
	e.expect(http.MethodPost, "/api/engagements/"+eng+"/assets", map[string]any{
		"type": "domain", "value": "wordpress.example.com",
	}, http.StatusCreated)

	draftOut := e.expect(http.MethodPost, "/api/helper", map[string]any{
		"engagement_id": eng, "kind": "agent",
		"message": "Build a worker for the WordPress target focused on plugin enumeration and XSS.",
	}, http.StatusOK)
	draft := obj(draftOut["draft"])
	if str(draft["name"]) == "" || str(draft["base_role"]) != "worker" {
		t.Fatalf("agent draft = %v", draftOut)
	}
	toolIDs, _ := draft["tool_ids"].([]any)
	if len(toolIDs) == 0 {
		t.Fatalf("target-aware draft selected no tools: %v", draft)
	}

	task := makeTask(t, e, eng)
	agent := e.expect(http.MethodPost, "/api/agent-definitions", map[string]any{
		"name": "wp-xss-worker", "base_role": "worker",
		"system_prompt": "Focus on WordPress plugin enumeration and reflected XSS; stay in scope.",
		"tool_ids":      toolIDs,
		"skill_ids":     []any{},
	}, http.StatusCreated)
	agentID := idOf(agent)

	// Attach to the worker role.
	attached := e.expect(http.MethodPut, "/api/tasks/"+task+"/agents", map[string]any{
		"role": "worker", "agent_definition_id": agentID,
	}, http.StatusOK)
	items := obj(attached["items"])
	if str(obj(items["worker"])["id"]) != agentID {
		t.Fatalf("task agent attachment = %v", attached)
	}

	// Base-role mismatch is rejected.
	bad := e.expect(http.MethodPut, "/api/tasks/"+task+"/agents", map[string]any{
		"role": "planner", "agent_definition_id": agentID,
	}, http.StatusBadRequest)
	if errCode(bad) != "validation_error" {
		t.Fatalf("mismatch response = %v", bad)
	}

	// Unknown tool IDs are rejected at save time.
	badAgent := e.expect(http.MethodPost, "/api/agent-definitions", map[string]any{
		"name": "bad-tool-agent", "base_role": "worker", "system_prompt": "x",
		"tool_ids": []any{"11111111-1111-4111-8111-111111111111"},
	}, http.StatusBadRequest)
	if errCode(badAgent) != "validation_error" {
		t.Fatalf("unknown tool response = %v", badAgent)
	}

	// Detach.
	detached := e.expect(http.MethodPut, "/api/tasks/"+task+"/agents", map[string]any{
		"role": "worker",
	}, http.StatusOK)
	if len(obj(detached["items"])) != 0 {
		t.Fatalf("task agent not detached: %v", detached)
	}
}

package httpapi_test

import (
	"net/http"
	"testing"
)

func TestZeroBudgetMeansUnlimited(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "zero-budget")
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)

	task := e.expect(http.MethodPost, "/api/tasks", map[string]any{
		"engagement_id": eng, "goal": "unlimited budget",
		"budget_tokens": 0, "budget_turns": 0,
	}, http.StatusCreated)
	id := idOf(task)
	if num(task["budget_tokens"]) != 0 || num(task["budget_turns"]) != 0 {
		t.Fatalf("zero budget became default: %v", task)
	}

	updated := e.expect(http.MethodPatch, "/api/tasks/"+id, map[string]any{
		"budget_tokens": 0, "budget_turns": 0,
	}, http.StatusOK)
	if num(updated["budget_tokens"]) != 0 || num(updated["budget_turns"]) != 0 {
		t.Fatalf("zero budget update became default: %v", updated)
	}
}

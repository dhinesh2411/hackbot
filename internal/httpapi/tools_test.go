package httpapi_test

import (
	"net/http"
	"testing"
)

func TestAdditionalBountyToolsSeeded(t *testing.T) {
	e := newEnv(t)
	out := e.expect(http.MethodGet, "/api/tool-definitions", nil, http.StatusOK)
	want := map[string]string{
		"naabu": "needs_approval", "tlsx": "safe", "subzy": "needs_approval",
		"crlfuzz": "needs_approval", "urlfinder": "safe", "shortscan": "needs_approval",
		"cdncheck": "safe", "grpcurl": "needs_approval",
	}
	seen := map[string]bool{}
	for _, raw := range out["items"].([]any) {
		tool := obj(raw)
		slug := str(tool["slug"])
		risk, ok := want[slug]
		if !ok {
			continue
		}
		seen[slug] = true
		if str(tool["risk_tier"]) != risk {
			t.Fatalf("%s risk = %v want %s", slug, tool["risk_tier"], risk)
		}
		inv, _ := tool["invocation"].(map[string]any)
		if len(inv) == 0 || str(inv["command"]) == "" {
			t.Fatalf("%s has no invocation template: %v", slug, tool["invocation"])
		}
		if tool["default_enabled"] != false {
			t.Fatalf("%s should be opt-in", slug)
		}
	}
	for slug := range want {
		if !seen[slug] {
			t.Fatalf("missing seeded tool %s", slug)
		}
	}
}

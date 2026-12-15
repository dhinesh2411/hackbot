package orchestrator

import (
	"strings"
	"testing"

	"github.com/dhinesh2411/hackbot/internal/store"
)

func TestPlannerPromptIncludesMatrix(t *testing.T) {
	matrix := coverageMatrixBlock(store.CoverageMatrixSummary{
		Total: 4, Tested: 1, Untested: 3,
		TopUntested: []store.CoverageMatrixRow{{
			Host: "app.example.com", Method: "GET", Path: "/api/users",
			VulnerabilityClass: "IDOR", PrincipalName: "user-a",
		}},
	})
	prompt := plannerInstruction(1, "find IDOR", `{}`, "assets", "facts", "intents", 2, "steer", "coverage", matrix, "Prior engagement memory: IDOR on /api/users")
	for _, want := range []string{"Untested endpoint matrix", "Top untested", "GET app.example.com/api/users [IDOR] principal=user-a", "do not repeat", "Prior engagement memory"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("planner prompt missing %q:\n%s", want, prompt)
		}
	}
}

package orchestrator

import (
	"strings"
	"testing"

	"github.com/dhinesh2411/hackbot/internal/model"
)

func TestRetestPromptIncludesBypassAndVerdicts(t *testing.T) {
	p := buildRetestPrompt(&model.Finding{Title: "IDOR on orders", Severity: "high", Status: "patched"}, &model.Evidence{Method: "GET", URL: "https://app.example.com/orders/1"})
	for _, want := range []string{"Normal retest", "Fix-bypass check", "bypass_found", "alternate object IDs"} {
		if !strings.Contains(p, want) {
			t.Fatalf("retest prompt missing %q:\n%s", want, p)
		}
	}
	for _, verdict := range []string{"still_reproducible", "fixed", "cannot_confirm", "bypass_found"} {
		if !retestVerdictRE.MatchString("retest_verdict: " + verdict) {
			t.Fatalf("verdict regex misses %s", verdict)
		}
	}
}

package approval

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

func rule(name string, prio int, mt, patternJSON, tool, effect string, auto *string) model.ApprovalRule {
	return model.ApprovalRule{
		ID: uuid.New(), Name: name, Priority: prio, MatchType: mt,
		Pattern: patternText(patternJSON), PatternJSON: json.RawMessage(patternJSON),
		ToolPattern: tool, Effect: effect, AutoDecision: auto, Enabled: true,
	}
}

func patternText(p string) string {
	var s string
	if json.Unmarshal([]byte(p), &s) == nil {
		return s
	}
	return ""
}

func appr(s string) *string { return &s }

func TestPriorityAndFirstMatchWins(t *testing.T) {
	rules := []model.ApprovalRule{
		rule("allow-read", 100, "regex", `"^(GET|HEAD) "`, "*", EffectAutoApprove, appr("approve")),
		rule("deny-delete", 10, "string", `"DELETE "`, "*", EffectDeny, appr("deny")),
	}
	in := Input{ToolName: "hackbot_http_request", Canonical: "DELETE https://x.example.com/1", FullInput: `{"method":"DELETE"}`}
	got := Evaluate(rules, in)
	if !got.Matched || got.Effect != EffectDeny || got.RuleName != "deny-delete" {
		t.Fatalf("got %+v", got)
	}
	in.Canonical = "GET https://x.example.com/1"
	if got = Evaluate(rules, in); !got.Matched || got.Effect != EffectAutoApprove {
		t.Fatalf("got %+v", got)
	}
}

func TestToolGlob(t *testing.T) {
	rules := []model.ApprovalRule{
		rule("bash-only", 1, "string", `"curl"`, "bash", EffectAutoApprove, appr("approve")),
	}
	if got := Evaluate(rules, Input{ToolName: "hackbot_http_request", Canonical: "curl https://x"}); got.Matched {
		t.Fatalf("rule matched wrong tool: %+v", got)
	}
	if got := Evaluate(rules, Input{ToolName: "bash", Canonical: "curl https://x"}); !got.Matched {
		t.Fatalf("rule did not match bash: %+v", got)
	}
}

func TestArgvPrefixStrict(t *testing.T) {
	rules := []model.ApprovalRule{
		rule("nmap-host", 5, "argv_prefix", `["nmap","host.example.com"]`, "*", EffectAutoApprove, appr("approve")),
	}
	cases := []struct {
		cmd  string
		want bool
	}{
		{"nmap -sV host.example.com", true},
		{"/usr/bin/nmap -sS host.example.com", true},
		// A separate flag value is not a flag and remains significant:
		{"/usr/bin/nmap -sS -p 443 host.example.com", false},
		{"nmap host.example.com", true},
		{"FOO=bar nmap -sV host.example.com", true},
		{"nmap -sV other.example.com", false},
		{"nmap -sV host.example.com | tee out.txt", false}, // pipe
		{"nmap -sV host.example.com > out.txt", false},     // redirect
		{"cd /tmp && nmap host.example.com", false},        // separator
		{"nmap host.example.com &", false},                 // background
		{"nmap $(cat hosts.txt)", false},                   // substitution
		{"nmap $TARGET", false},                            // variable expansion
		{"bash -c 'nmap host.example.com'", false},         // interpreter
		{"python3 -c 'print(1)'", false},                   // interpreter
		{"nmap -sV host.example.com extra arg", true},      // first N only
	}
	for _, tc := range cases {
		got := Evaluate(rules, Input{ToolName: "hackbot_run_command", Canonical: tc.cmd, Command: tc.cmd})
		if got.Matched != tc.want {
			t.Errorf("%q matched=%v want %v", tc.cmd, got.Matched, tc.want)
		}
	}
}

func TestArgvPrefixFlagOnlyPatternNeverMatches(t *testing.T) {
	rules := []model.ApprovalRule{
		rule("flags-only", 1, "argv_prefix", `["-sV"]`, "*", EffectAutoApprove, appr("approve")),
	}
	if got := Evaluate(rules, Input{ToolName: "hackbot_run_command", Command: "nmap -sV host"}); got.Matched {
		t.Fatalf("flag-only pattern matched: %+v", got)
	}
}

func TestArgvPrefixMaxTokens(t *testing.T) {
	rules := []model.ApprovalRule{
		rule("too-long", 1, "argv_prefix", `["a","b","c","d","e","f","g","h","i"]`, "*", EffectAutoApprove, appr("approve")),
	}
	if got := Evaluate(rules, Input{ToolName: "hackbot_run_command", Command: "a b c d e f g h i j"}); got.Matched {
		t.Fatal("9-token pattern matched")
	}
}

func TestStringMatchesFullInput(t *testing.T) {
	rules := []model.ApprovalRule{
		rule("evidence-token", 1, "string", `"evidence_id"`, "*", EffectAutoApprove, appr("approve")),
	}
	in := Input{ToolName: "hackbot_submit_worker_report", Canonical: `hackbot_submit_worker_report {"facts":[]}`,
		FullInput: `{"facts":[{"claim":"x","evidence_id":"abc"}]}`}
	if got := Evaluate(rules, in); !got.Matched {
		t.Fatalf("full-input string did not match: %+v", got)
	}
}

func TestLegacyRequireApprovalMatchesAndPauses(t *testing.T) {
	rules := []model.ApprovalRule{
		rule("legacy", 1, "string", `"curl"`, "*", EffectRequireApproval, nil),
	}
	got := Evaluate(rules, Input{ToolName: "bash", Canonical: "curl https://x"})
	if !got.Matched || got.Effect != EffectRequireApproval {
		t.Fatalf("got %+v", got)
	}
}

func TestInvalidRegexNeverMatches(t *testing.T) {
	rules := []model.ApprovalRule{
		rule("broken", 1, "regex", `"(["`, "*", EffectAutoApprove, appr("approve")),
	}
	got := Evaluate(rules, Input{ToolName: "http_request", Canonical: "GET https://x"})
	if got.Matched || got.Effect != EffectRequireApproval {
		t.Fatalf("broken regex matched: %+v", got)
	}
	if got.Err == "" {
		t.Fatal("expected rule error to be surfaced")
	}
}

func TestNoRulesRequiresApproval(t *testing.T) {
	got := Evaluate(nil, Input{ToolName: "bash", Canonical: "curl https://x"})
	if got.Matched || got.Effect != EffectRequireApproval {
		t.Fatalf("got %+v", got)
	}
}

func TestDisabledIgnored(t *testing.T) {
	r := rule("off", 1, "string", `"curl"`, "*", EffectAutoApprove, appr("approve"))
	r.Enabled = false
	if got := Evaluate([]model.ApprovalRule{r}, Input{ToolName: "bash", Canonical: "curl https://x"}); got.Matched {
		t.Fatalf("disabled rule matched: %+v", got)
	}
}

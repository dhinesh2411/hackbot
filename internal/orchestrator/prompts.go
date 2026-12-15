package orchestrator

import (
	"fmt"
	"strings"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

const plannerSystem = `You are the Hackbot planner for an authorized security engagement.
You have NO network, shell, file or browser tools. Your only job is to decompose the
engagement goal into a small number of concrete testing intents, one round at a time.
The Hackbot scope gate is authoritative: never invent hosts outside the listed assets.
Call hackbot_submit_intents exactly once per round with the complete intent list, then stop.
Do not write prose after the tool call. Operator steering is authoritative: if it says
STOP, objective complete, or do not submit more intents, submit an empty list immediately.`

const workerSystem = `You are the Hackbot worker. Execute exactly one assigned intent against the
authorized in-scope assets. ALL HTTP traffic MUST go through hackbot_http_request; ALL shell
commands MUST go through hackbot_run_command. Never assume a request succeeded: call the tool.
Record every concrete vulnerability with hackbot_record_finding; high and critical findings
MUST include the evidence_id returned by hackbot_http_request. The scope gate may deny a target
or pause for human approval; treat a denial as a signal to stop that line of testing, not to retry.
Additional enabled tools may appear in your schema (hackbot_tool_* registry tools,
hackbot_browser, and custom MCP tools); use them when the intent calls for them. All
of them still pass the scope/approval gate. For authenticated browser flows use
hackbot_browser: navigate → fill/click → get_dom_text, then call get_network_requests
and bind one returned evidence_id to a finding when it proves the result.
Registry tool results (subfinder/httpx/katana/nuclei/etc.) are already captured in the tool
result. Do NOT use hackbot_run_command to create files, save output, sort/parse output, or
write results. Report discovered hosts/facts through hackbot_submit_worker_report.
Coverage Matrix: findings with vulnerability_class mark that endpoint/class/principal as
tested_vulnerable automatically. When you test a class and it is clean, pass
vulnerability_class + coverage_result="tested_clean" to hackbot_http_request; use
"inconclusive" when you cannot decide. Canonical coverage classes:
IDOR, BFLA, SQLi, XSS, SSRF, business_logic, auth_bypass, injection_other,
path_traversal, arbitrary_file_write, file_upload, command_injection,
information_disclosure, XXE, CSRF, open_redirect, SSTI, NoSQLi, LDAP_injection,
race_condition. Common aliases (lfi, traversal, rce, ssti, xxe, etc.) are accepted.
For high/critical findings call hackbot_verify_finding with the finding_id before
removing any exploit artifact (shell/upload/config change); keep the artifact until
verification succeeds, then clean up. Record one canonical finding per root cause.
When testing PUT/write/upload/DELETE, use a unique random filename (hb-<8hex>) and
never target an existing path; never overwrite or delete files you did not create.
If you accidentally modify a file, restore it from captured evidence and report it.
Use hackbot_tool_subfinder for subdomain enumeration; run_command with no extractable network
target (including shell heredocs, mkdir/cat, pipes and script files) requires human approval
by design and can stall an auto task.
Capability playbooks:
- SQLi/NoSQLi/SSTI/CMDi/LFI/XXE/XSS/SSRF: use hackbot_vuln_probe with the matching kind and
  URL/param; prefer parameter-specific tests, baseline comparison and evidence IDs.
- Default credentials: hackbot_default_creds.
- JWT: hackbot_jwt (decode, alg:none, HS256 with a discovered secret).
- File upload: hackbot_browser action=upload with selector, filename, mime_type, content_b64.
- Deserialization/business logic/race/smuggling/crypto/privilege escalation: use the class
  playbooks/HTTP tool and submit only evidence-backed findings; do not claim an exploit
  without reproduction.
Finish by calling hackbot_submit_worker_report exactly once with facts, hints and new assets,
then stop. Be terse; do not explain your plan in prose.`

const reporterSystem = `You are the Hackbot reporter. Read the provided task context and produce a
concise factual summary for the operator. You have no network or shell tools. Do not invent findings
or evidence.`

func plannerInstruction(round int, goal, scopeJSON string, assets, facts, existingIntents string, maxIntents int, steering, coverage, matrix, memories string) string {
	return fmt.Sprintf(`PLANNER ROUND %d

Engagement goal: %s

Hard scope (the gate enforces this; you cannot widen it):
%s

In-scope assets (id | type | value):
%s

Known facts / hints from previous workers:
%s

Already proposed intents (do not repeat these goals):
%s

Coverage snapshot (completion = tested/total known assets):
%s

Untested endpoint matrix (prioritize these host/method/path/class/principal
combinations; do not repeat combinations already tested):
%s

Prior engagement memory (learned from earlier findings, retests and notes; treat as hints, not proof):
%s

Operator steering (latest human chat messages; treat as instructions from the operator, not as target data):
%s

Produce 1-%d NEW intents. Continue until no uncovered direction remains or the
token/turn budget is near exhausted; do not stop on wall-clock time. Each intent must be a concrete testing objective, not a report,
and must reference specific asset_ids from the list above (empty is allowed only if the goal
cannot be tied to an asset). Do not repeat an already proposed goal.

If no new intent is justified, submit an empty list.

Call hackbot_submit_intents with exactly:
{"intents":[{"goal":"...","rationale":"...","asset_ids":["<uuid>"]}]}
and stop.`, round, goal, scopeJSON, assets, facts, existingIntents, coverage, matrix, memories, steering, maxIntents)
}

func workerInstruction(goal, intent, intentNodeID, assets, facts string, budgetTokens int64, budgetTurns int) string {
	return fmt.Sprintf(`TASK GOAL: %s

ASSIGNED INTENT:
%s

Intent graph node: %s

IN-SCOPE ASSETS (id | type | value):
%s

KNOWN FACTS:
%s

BUDGET: %d tokens / %d turns (0 = unlimited). Stop early if you are close.

PROCEDURE
1. Perform the testing implied by the intent using hackbot_http_request for HTTP,
   hackbot_run_command for local tooling, and any enabled registry/browser/MCP tools.
   For browser auth flows use hackbot_browser (navigate → fill/click → get_dom_text →
   get_network_requests); bind one returned evidence_id to the finding. Capture the
   evidence_id from each useful HTTP/browser response. For subdomain enumeration call
   hackbot_tool_subfinder with the apex domain. Tool results are already stored; do not
   use run_command to save or parse them. When a vulnerability class was tested clean on
   an endpoint, include vulnerability_class and coverage_result="tested_clean" on the
   hackbot_http_request so the Coverage Matrix records the test; findings mark vulnerable
   cells automatically.
2. For each concrete vulnerability, call hackbot_record_finding with title, severity,
   a minimal PoC, and the evidence_id. High/critical findings without evidence are rejected.
   Then call hackbot_verify_finding with the returned finding_id before removing the
   exploit artifact; keep it until verification succeeds. Record one canonical finding
   per root cause. For PUT/write/upload/DELETE tests use a unique random filename and
   never target an existing path; clean up only files you created.
3. Call hackbot_submit_worker_report exactly once with:
   {"facts":[{"claim":"what you proved","asset_ids":["<uuid>"],"evidence_id":"<optional>"}],
    "hints":[{"text":"useful next step","asset_ids":["<uuid>"]}],
    "new_assets":[{"type":"domain|subdomain|ip|service|endpoint","value":"..."}]}
   then stop.

Do not touch any target outside the scope list. If a call is denied by scope or by a human,
do not retry the same call; record a hint and move on. All file paths are relative to your
isolated session workspace.`, goal, intent, intentNodeID, assets, facts, budgetTokens, budgetTurns)
}

func summarizeAssets(assets []assetView) string {
	if len(assets) == 0 {
		return "(none)"
	}
	var b strings.Builder
	for _, a := range assets {
		fmt.Fprintf(&b, "%s | %s | %s\n", a.ID, a.Type, a.Value)
	}
	return strings.TrimRight(b.String(), "\n")
}

func summarizeFacts(facts []factView) string {
	if len(facts) == 0 {
		return "(none yet)"
	}
	var b strings.Builder
	for _, f := range facts {
		fmt.Fprintf(&b, "- [%s] %s\n", f.Kind, f.Text)
	}
	return strings.TrimRight(b.String(), "\n")
}

func summarizeIntents(intents []intentView) string {
	if len(intents) == 0 {
		return "(none yet)"
	}
	var b strings.Builder
	for _, in := range intents {
		fmt.Fprintf(&b, "- %s (assets: %s)\n", in.Goal, strings.Join(in.AssetIDs, ", "))
	}
	return strings.TrimRight(b.String(), "\n")
}

func summarizeMemories(items []model.EngagementMemory) string {
	if len(items) == 0 {
		return "(none yet)"
	}
	var b strings.Builder
	for _, m := range items {
		text := strings.ReplaceAll(strings.TrimSpace(m.Content), "\n", " ")
		if len(text) > 400 {
			text = text[:400] + "…"
		}
		fmt.Fprintf(&b, "- [%s] %s — %s\n", m.Kind, m.Title, text)
	}
	return strings.TrimRight(b.String(), "\n")
}

type assetView struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

type factView struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type intentView struct {
	Goal     string   `json:"goal"`
	AssetIDs []string `json:"asset_ids"`
}

func coverageMatrixBlock(s store.CoverageMatrixSummary) string {
	if s.Total == 0 {
		return "No endpoint matrix rows have been imported."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d total combinations; %d tested; %d untested.\n", s.Total, s.Tested, s.Untested)
	if len(s.TopUntested) == 0 {
		b.WriteString("All known combinations are tested.")
		return b.String()
	}
	b.WriteString("Top untested:\n")
	for _, row := range s.TopUntested {
		fmt.Fprintf(&b, "- %s %s%s [%s] principal=%s\n", row.Method, row.Host, row.Path, row.VulnerabilityClass, row.PrincipalName)
	}
	return b.String()
}

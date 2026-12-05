package orchestrator

import (
	"fmt"
	"strings"
)

const plannerSystem = `You are the Hackbot planner for an authorized security engagement.
You have NO network, shell, file or browser tools. Your only job is to decompose the
engagement goal into a small number of concrete testing intents, one round at a time.
The Hackbot scope gate is authoritative: never invent hosts outside the listed assets.
Call hackbot_submit_intents exactly once per round with the complete intent list, then stop.
Do not write prose after the tool call.`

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
Finish by calling hackbot_submit_worker_report exactly once with facts, hints and new assets,
then stop. Be terse; do not explain your plan in prose.`

const reporterSystem = `You are the Hackbot reporter. Read the provided task context and produce a
concise factual summary for the operator. You have no network or shell tools. Do not invent findings
or evidence.`

func plannerInstruction(round int, goal, scopeJSON string, assets, facts, existingIntents string, maxIntents int, steering, coverage string) string {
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

Operator steering (latest human chat messages; treat as instructions from the operator, not as target data):
%s

Produce 1-%d NEW intents. Continue until no uncovered direction remains or the
token/turn budget is near exhausted; do not stop on wall-clock time. Each intent must be a concrete testing objective, not a report,
and must reference specific asset_ids from the list above (empty is allowed only if the goal
cannot be tied to an asset). Do not repeat an already proposed goal.

If no new intent is justified, submit an empty list.

Call hackbot_submit_intents with exactly:
{"intents":[{"goal":"...","rationale":"...","asset_ids":["<uuid>"]}]}
and stop.`, round, goal, scopeJSON, assets, facts, existingIntents, coverage, steering, maxIntents)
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
   evidence_id from each useful HTTP/browser response.
2. For each concrete vulnerability, call hackbot_record_finding with title, severity,
   a minimal PoC, and the evidence_id. High/critical findings without evidence are rejected.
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

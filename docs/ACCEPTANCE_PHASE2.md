# Phase 2 acceptance — real lab run

**Date:** 2026-12-05
**Environment:** Go 1.26 binary, Postgres 16, opencode 2.1.2, lab target
`http://127.0.0.1:19090` (Python), scope: `127.0.0.1/32`, port `19090`, scheme `http`.
**Model profile:** an explicitly created `native` profile
`opencode-go/deepseek-v4.1-flash`. This is **not** a repository default; no
provider/model is seeded in migrations.

## Task

- Task ID: `7d5c1508-9af5-4a53-95b6-dfe4bb3dc653`
- Goal: three required checks (GET, POST with human approval, one out-of-scope
  attempt), then an empty planner round.
- Budget: 500,000 tokens / 100 turns; max workers 2.
- Observed: **completed**, 12,882 tokens, 9 turns, 5 sessions
  (2 planners + 3 workers), 1 finding, 0 pending approvals.

## Acceptance criteria

| # | Criterion | Observed |
|---|---|---|
| a | Out-of-scope tool call auto-denied and never reaches a human | `hackbot_http_request` → `http://127.0.0.1:19091/out` is `scope_blocked`, `approved=false`; approval `decision=denied`, `decided_by=system`, `rule_matched=scope_gate`; the automated human approver never saw it (`pending_oos=0`). |
| b | Unmatched tool call blocks, then resumes after human approval | In-scope `POST http://127.0.0.1:19090/api/users` created a `pending` approval; the approver approved it (`decided_by=human`, `decided_by_user=admin`); the tool call is `completed` and the lab returned 201. |
| c | Worker finding carries a real evidence_id with inspectable request/response | Finding `Lab user list exposed`, severity `high`, `evidence_id=5898ec6e-…`; evidence is `GET http://127.0.0.1:19090/api/users`, response includes `alice@example.test`, SHA-256 stored. |
| d | Planner stops dispatching when no new intents are produced | Two planner sessions; round 2 submitted `{"intents":[]}`; exactly 3 worker sessions; task `completed` with no extra workers after round 2. |

## Additional observations

- Tool calls: 9 total — 2 planner submits, 3 worker reports, 2 GETs (one
  auto-approved by the seeded `auto-approve-http-read` rule), 1 human-approved
  POST, 1 scope-blocked out-of-scope GET, 1 `record_finding`.
- Approvals: 9 records; 7 auto-approved by rules, 1 human, 1 system denial.
- Graph: 1 goal, 3 intents, 3 facts, 3 hints, 9 edges, 12 anchors.
- Usage: 12,882 / 500,000 tokens, 9 / 100 turns (task + `llm_usage` agree).
- Coverage: the intent node is anchored to assets, and the finding references
  that node, so the tested-asset view counts it.
- UI: `/ui/tasks/{id}` rendered the task, sessions, planner text, tool calls,
  budget, scope-violation counter and findings; a separate pending-approval
  task was loaded in Chromium and the **Approve** button was clicked, resulting
  in `decision=approved`, `decided_by=human`, `decided_by_user=admin`.
- Screenshots (local, not committed): `/tmp/opencode/ui-task.png`,
  `/tmp/opencode/ui-pending.png`, `/tmp/opencode/ui-approved.png`.

## Reproduce (deterministic, no LLM)

`TestOrchestratorPlannerLoop` in `internal/httpapi/orchestrator_test.go` uses a
scripted runner and the real API/gate/evidence/finding path. It asserts the same
(a)-(d) properties, usage, graph and config preview. Run:

```bash
go test ./internal/httpapi -run TestOrchestratorPlannerLoop -v
```

The live run above additionally exercises opencode, the plugin, the real model,
and the UI.

## Caveats

- The lab target and model profile are test fixtures, not seeded data.
- The out-of-scope attempt is a deliberately out-of-port URL; the gate denies it
  before any connection.
- The prompt asked for exactly three intents and an empty follow-up round; the
  planner complied. Other models may propose follow-ups (deduped and capped by
  `MaxPlannerRounds`).

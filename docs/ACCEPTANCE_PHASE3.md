# Phase 3 acceptance — full UI walkthrough

**Date:** 2026-12-05
**Stack:** Go 1.26 API + embedded Next.js 15.5 static export, Postgres 16,
opencode 2.1.2, Chromium headless for the walkthrough.
**Lab target:** `http://127.0.0.1:19090/api/users` (GET 200 user list, POST 201).
**Scope:** `127.0.0.1/32`, port `19090`, scheme `http` only.

## The engagement

- Engagement: **UI Acceptance 625640** (`a8fbb301-8994-49e0-8e69-d13c93846622`).
- Assets added via the UI: `ip 127.0.0.1`, `endpoint http://127.0.0.1:19090/api/users` — **both tested**.
- LLM profile created via the UI: **DeepSeek UI 625640**, format `native`,
  model `opencode-go/deepseek-v4.1-flash` (an explicit test profile; no default
  is seeded in the repo/migrations).
- Task created and started via the UI: `b78cbe3a-b3af-4dc3-b282-1a537d8f3cf3`
  (goal: GET + high finding with evidence, POST requiring human approval, stop).
- Result: **completed**, 13,645 tokens / 9 turns, 4 sessions
  (2 planner + 2 worker), 2 high findings, 0 pending approvals.
- Human approvals: the two in-scope POSTs appeared on the **Approvals** page and
  were approved with the UI buttons (`decided_by=human`, `decided_by_user=admin`).
  Scope-denied calls never appeared in the queue.

## End-to-end steps

| Step | UI action | Verified result |
|---|---|---|
| 1 | Login + create engagement + edit/scope-save | Engagement persisted with the scope JSON; scope tester works. |
| 2 | Assets → add IP + endpoint | Both assets in the tree; coverage graph shows them. |
| 3 | LLM Profiles → create native profile | Profile saved; key field remains write-only. |
| 4 | Tasks → create with profile, budgets, max workers, start | Task navigated to detail and ran. |
| 5 | Task detail → session tree + SSE | Live event dot, planner/worker tree, expandable tool calls with `UNTRUSTED_TOOL_OUTPUT` boundaries. |
| 6 | Approvals → pending POST → **Approve** | Both gated POSTs resumed; history shows human/rule/system decisions. |
| 7 | Findings → open finding | Two high findings; evidence request/response includes `alice@example.test`; exploration chain goal → intent → facts → finding. |
| 8 | Assets → Coverage graph | 2 green tested nodes; click shows anchored intents/facts/hints and task links. |
| 9 | Engagements → Download report .md | 6,749-byte standalone report with finding, evidence excerpt and chain. |
| 10 | Traffic → open capture → Replay through gate | New evidence produced through the same gate; result evidence link. |
| 11 | Approvals → Rules → test + create | Candidate rule test returned `auto_approve`/matched; rule created. |
| 12 | LLM Profiles → stub provider refresh + test | `Fetched models (2)` and **PASS** with endpoint/latency (stub `127.0.0.1:19100`). |
| 13 | Logs → tail | Task-scoped `INFO task finished` line with live tail. |
| 14 | Finding → Retest | Reporter-labelled session (worker toolset) completed with `verdict=still_reproducible` and a fresh evidence id; finding status unchanged (human decides). |

## Decisions requested up front

- **Coverage/exploration graph library:** `@xyflow/react` (React Flow) + `dagre`
  layered layout. Chosen for reliable click-through, static-export compatibility
  and no WebGL/canvas dependency. The same component renders the asset coverage
  graph and per-task exploration graph.
- **Report format:** **Markdown-only** for phase 3. Per-engagement and per-task
  reports are standalone (severity groups, evidence excerpts, exploration chain).
  PDF is deferred; `GET /api/tasks/{id}/report.pdf` returns 501.

## Bug fixes made while wiring the UI (flagged per instruction)

- Go `//go:embed out` excludes `_next` by default — changed to `all:out`
  (the static UI would otherwise return `index.html` for JS/CSS).
- Plugin evidence now carries `task_id`; the evidence list also resolves legacy
  rows through `tool_calls`/`findings` so Traffic shows them.
- Log entries now stringify UUID attrs, so engagement/task log filters work.
- Added the explicitly requested phase-3 features: multi-LLM worker assignment
  (A,B rotation / ordered failover), pause/resume quick actions, retests and
  gate-respecting replays. Gate ordering and denial semantics were not changed.

## Screenshots (local, not committed)

`/tmp/opencode/p3-1-engagement.png`, `p3-2-assets.png`, `p3-3-profile.png`,
`p3-4-task-start.png`, `p3-12-findings.png`, `p3-13-finding-detail.png`,
`p3-14-coverage.png` (early), `p3-18-traffic.png`, `p3-19-traffic-detail.png`,
`p3-20-logs.png`, `p3-21-profile-test.png`,
`p3-23-traffic-drawer.png`, `p3-24-replay.png`, `p3-25-rule-test.png`,
`p3-26-llm-config.png`, `p3-27-finding-retest.png`, `p3-28-coverage-final.png`.

## Verification commands

```bash
go test ./...
go test -race ./internal/httpapi/...
go vet ./... && gofmt -l .
cd web && npx tsc --noEmit && npm run build
```

All green. No acceptance step required touching Postgres directly.

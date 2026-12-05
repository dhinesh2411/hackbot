# Phase 7 acceptance

Date: 2026-12-06. Live app: `http://127.0.0.1:8080`.
Container: `hackbot-hackbot-1` (recreated with the Phase 7 adaptive env and the
existing opencode mounts), Postgres `hackbot-postgres-1`. Migration
`0012_phase7_skills_agents_debug.sql` applied (`already_applied=12`).

## 1. UI stability

Root causes and fixes are recorded in [`UI_STABILITY_AUDIT.md`](UI_STABILITY_AUDIT.md).
The actual causes were: every `useApi` tick set `loading=true` and replaced live
cards with the Loading placeholder; task detail ran polling concurrently with
SSE; and live event/log rows used array-index keys while prepending.

Live Chromium check on task `8e4881a0-eb39-4193-aa75-666df5f9ff6d`:
`loading_samples=[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]`, no console errors, chat
panel and debug button present. SSE reconnect does not remount the page tree.

## 2. Chat + steering

- Chat/context panel is on task detail: status, coverage, latest planner
  reasoning, last 5 tool calls, fixed-height message region, stable message IDs.
- Messages are persisted in `task_messages` and scoped by task.
- Planner wake-up receives the latest human messages as operator steering.
  Verified in the exact planner debug snapshot:
  `steering_in_planner_debug=True` for
  "Operator steering: focus only on the login page title, then stop."

## 3. AI helper (read + draft only)

- Global collapsible `HelperPanel` on every screen.
- Context is fetched through the same role-scoped APIs as the UI; findings are
  deliberately summarized (title, severity, status, detected, technique IDs),
  never PoC/evidence payloads.
- Backed by a tool-less opencode helper when available; deterministic read/draft
  fallback otherwise.
- Verified live with engine `opencode read-only helper`:
  - Agent draft returned a full prompt/tool subset; `agents_after_draft=0`.
  - Explicit operator edit/save produced `agents_after=1`.
  - MCP draft from an operator-supplied existing URL returned a config; the MCP
    count stayed 2 after draft and became 3 only after explicit save
    (`ai-http-draft`, disabled).
  - Helper correctly refused to invent a server when no existing server/URL
    was supplied.

## 4. Agent page live resolution and custom agents

`GET /api/tasks/{id}/agents/resolved` returns planner/worker/reporter from the
same resolver used at session start. The page refreshes it after assignment
changes. Custom agents are saved definitions only; they do not silently change a
running task.

## 5. Skills

- Skills/import/edit/source/AI-draft UI and CRUD/import API are live.
- Created `phase7-worker-proof` (`9a924811-e8e6-476b-bbaf-b68a2997703c`) and
  attached it to the worker role of task `8e4881a0-...`.
- Worker session debug proves it reached the model:
  `skill_in_prompt=True`, `skills=[{name: phase7-worker-proof, source:
  imported}]`, tools `[hackbot_browser, hackbot_record_finding,
  hackbot_submit_worker_report]`.
- Skills are appended to the role system prompt and written under
  `.opencode/skills/<slug>/SKILL.md`; the `skill` tool is allowed only when a
  skill is attached.

## 6. Exact tool/session debug

`session_debug` stores system prompt, user prompt, tool list, skills and model at
session start. `GET /api/tasks/{id}/session-debug?role=planner|worker|reporter`
and the task-detail debug button expose it. The debug view is the authority for
"did my toolset/skill reach the model".

## 7. Coverage completion

- Backend computes `coverage_tested / coverage_total` from the existing coverage
  view and returns `coverage_total`, `coverage_tested`, `coverage_percent` on
  task detail. No timers are involved.
- Live UI: loaded at `77.8% (7/9 assets tested)`, then a mid-task asset
  discovery plus a task event produced
  `1 new asset(s) discovered — coverage adjusted` and
  `70.0% (7/10 assets tested)`. Raw counts are always shown.
- The denominator growth is explained inline; the number drop is not silent.

## 8. Adaptive run loop

- New container env: session `2h`, planner `1h`, planner rounds `200` (safety
  backstop), default task budget `4,000,000` tokens / `1,000` turns, hard
  ceiling `20,000,000` / `5,000`.
- A task created without budget fields received `4,000,000/1,000`.
- Mid-run raise on task `8e4881a0-...` to `8,000,000/2,000` succeeded; task
  detail exposes remaining headroom and the editor.
- Planner prompt includes the coverage snapshot and explicit instruction to
  continue until no uncovered direction or budget exhaustion; no wall-clock task
  stop. The 200-round count is only a stuck-loop safety backstop.

## Verification commands

```bash
go test ./... -count=1
go test -race ./...
go vet ./...
npx tsc --noEmit
npm run build
```

Result at acceptance: all green (`internal/httpapi`, `internal/opencode`,
`internal/approval`, `internal/auth`, etc.); two explicit task/agent/MCP/coverage
probes ran against the live app. The test assets/tasks added for acceptance are
marked `phase7-*`/`coverage live probe` and can be removed without touching the
existing `kilo.ai` engagement.

## Known limits / decisions

- Helper findings context is summaries only (no raw PoC/evidence), even for
  admin, because blue/DFIR/patch may be in the room. The helper still uses the
  caller's role-scoped APIs for engagement/task/asset visibility.
- Custom agent definitions are saved but are not yet selectable live worker
  roles; that would be a later orchestrator change.
- Empty scope remains default-deny. Phase 6 tier-3 tools remain disabled.
- AI helper drafts never save; every agent/skill/MCP/scope/approval draft
  requires an explicit human save.

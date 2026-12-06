# Hackbot repository guide

## Commands

```bash
make build            # static binary at bin/hackbot (builds web/out first)
make run              # go run ./cmd/hackbot
go test ./...         # unit + integration (embedded Postgres, no Docker)
go test -race ./...   # broker/SSE race check
go vet ./...
gofmt -l -w .
./scripts/smoke.sh    # against a running server
./scripts/seed_demo.sh # DEMO - engagement (psql or Go fallback; schema required)
```

Integration tests need either embedded Postgres (default; first run downloads
~80 MB to `.cache/embedded-pg`) or `HACKBOT_TEST_DATABASE_URL`. Set
`HACKBOT_SKIP_DB_TESTS=1` to skip DB tests. Never require real LLM providers in
tests.

## Invariants (do not regress)

1. **Scope before rules.** The hard gate in `gateToolCall` evaluates
   `scope.EvaluateAll` before approval rules. No rule may auto-approve an
   out-of-scope target. Malformed scope fails closed.
2. **The plugin is the only tool path.** opencode agents render with `"*": "deny"`
   and only the role's exact `hackbot_*` tools allowed. Never re-enable
   `bash`/`webfetch`/`read`/`edit`/`execute` (Code Mode has its own `fetch`).
   Every tool calls `POST /api/tasks/{id}/tool-calls` before executing; pending
   calls block the plugin until a decision. Internal tools are auto-approved by
   rule and are exempt from target extraction.
3. **No default model.** A task must reference an enabled `llm_profiles` row.
   Don't seed DeepSeek/OpenAI-compatible defaults; the operator confirms configs
   via `GET /api/tasks/{id}/opencode-config?role=…`.
4. **Usage is DB-backed.** `llm_usage` is upserted per session; budgets are
   checked before planner rounds/workers and during a session. Don't bypass it.
5. **No SQL outside `internal/store`.** Handlers call typed store methods.
6. **All enum values live in `internal/model`** and are mirrored by DB CHECK
   constraints. Update both together.
7. **Migrations are forward-only.** Never edit an applied file; add
   `000N_description.sql`. Check sums are enforced by the runner.
8. **Secrets never leave the server.** `llm_profiles.api_key_encrypted` is never
   selected into API models; only `api_key_last4`/`has_api_key`. Never log
   request bodies, child-process env, or full provider URLs with credentials.
9. **Evidence is immutable and hashed.** New capture paths must write through
   `store.CreateEvidence` (SHA-256 over request‖0x00‖response).
10. **Approvals are terminal once decided.** 409 on a second decision.
11. **SSE is a notification channel, not the source of truth.** Every event must
   be reconstructible over REST.

## Layout rules

- `internal/httpapi` — HTTP only: decode, validate, call store, map errors.
- `internal/scope` — pure target parsing/matching; no DB, no HTTP.
- `internal/toolcall` — pure normalization/extraction; conservative by design.
- `internal/approval` — pure rule evaluation.
- `internal/opencode` — config renderer, workspace, CLI driver, embedded plugin.
  Keep provider knowledge out of the driver; it belongs in `llm_profiles`.
- `internal/orchestrator` — planner/worker loop, graph writeback, budgets.
- `internal/httpapi` — new runner routes/UI live here; the orchestrator must not
  import `httpapi` (publish via the `Publisher` callback).
- `db/migrations` — schema only; seed policy goes in a migration with
  `ON CONFLICT DO NOTHING`.

## Testing expectations

- New gate/scope/rule behavior needs a table-driven unit test **and** an API
  integration assertion when it changes the gate response.
- `TestOrchestratorPlannerLoop` runs the full planner → worker → graph loop with
  a scripted runner; keep it green. `go test -race ./internal/httpapi` is
  required after concurrency changes.
- Plugin changes must pass `node --check` (covered by `TestPluginSourceSyntax`)
  and be smoke-tested against a real opencode session before claiming success.
- New endpoints need: happy path, auth-required, validation failure, and
  not-found/conflict where applicable.
- Keep the phase-1 smoke script green; it proves the real binary end to end.

## Documentation

Update `docs/SCHEMA.md` for any schema change (including the addition list),
`docs/API.md` for any route/response change, `docs/ARCHITECTURE.md` for gate
ordering/threat-model changes, and `docs/OPENCODE_AGENTS.md` for any change to
role permissions, prompts, provider rendering or the plugin contract.

## Phase 4 (hardening/resilience)

### Invariants added

- **Session timeouts are enforced.** `opencode.SessionSpec.Timeout` → context
  deadline → process-group SIGKILL; a timeout is a failed session, never a
  forever-running child. Do not reintroduce a timeout value that is only read.
- **Profile chain failover.** Planner/reporter: explicit role → task default →
  ordered worker list. Worker: fixed role (chain of one) → ordered list →
  default. Rotation changes the start but failure still tries the rest. All
  profiles exhausted ⇒ `tasks.status=stalled` with `tasks.error`; never
  silently complete a run where every worker failed.
- **Heartbeats.** Every active session publishes `session.heartbeat` every 10 s
  even without tool calls; the UI must keep this event in its SSE list.
- **SSE resume.** Broker/log events carry monotonic IDs; reconnect with
  `last_event_id`/`Last-Event-ID` replays the bounded ring. Do not remove IDs or
  the client's last-id tracking.
- **DB retry/reconcile.** Critical store writes use bounded transient retries;
  `ReconcileOrphanRuns` runs at boot. A final DB failure must still leave a
  terminal task/error, not a permanently running row.
- **Secrets.** `TestEndToEnd` asserts profile create/list/detail responses never
  contain `api_key`/raw keys. Keep the write-only fields.
- **Demo data is labelled.** All seed rows are `DEMO -`; never merge them into a
  competition report or present them as live evidence.

### Phase-4 failure tests

- `TestCLIRunnerTimeoutKillsSession` (bounded kill), `TestBrokerReplayResume` /
  `TestBufferSubscribeFromResumes` (SSE/log resume), `TestSeedDemoSQL`
  (clean-schema seed), `TestPluginUsesManualRedirects` (no redirect scope
  bypass), `TestScopeAdversarialHostForms`, profile secret assertions.
- Manual acceptance: fake opencode kill, 429 failover/exhaustion, Postgres
  stop/restart mid-worker, gate write during outage, clean DB seed UI walk, timed
  real-model rehearsal. See `docs/ACCEPTANCE_PHASE4.md`.

## Phase 3 (UI + graphs + replay/retest)

### Build / verify

```bash
make web                         # Next.js static export -> web/out (required by embed)
cd web && npx tsc --noEmit       # strict TypeScript
cd web && npm run build          # static export; then make build embeds it
go test ./... && go test -race ./internal/httpapi/...
```

- The UI is a static export embedded at `/`; there is no Next server and no
  separate `/ui` app. `/ui/tasks/{id}` redirects to `/tasks/detail?id=…`.
- `web/embed.go` **must** use `//go:embed all:out`; plain `out` silently drops
  `_next/*`, and the SPA then serves HTML for JS/CSS. A fresh checkout needs
  `make web` before `go build`/`go test` (or `make build`, which does it).
- The Go SPA fallback must never swallow `/api/*`; API auth stays mandatory while
  the HTML/assets are public.

### Product/invariants added in phase 3

- **Multi-LLM worker assignment:** ordered `task_llm_profiles`; a fixed
  `task_profiles.worker` wins over the list; rotation is A,B,A,B across intents,
  off means ordered failover. `PUT /api/tasks/{id}/llm` replaces atomically and
  must not interrupt in-flight calls (the manager reads the plan per round).
- **Replay is gate-first.** `POST /api/evidence/{id}/replay` creates a normal
  tool call/approval and executes only after auto-approval or a human decision.
  Never add a direct replay path that skips the gate.
- **Retest is reporter-labelled, worker-toolset.** `POST /api/findings/{id}/retest`
  runs an opencode session with `agent_role=reporter`, `--agent worker`, writes a
  `finding_retests` verdict/evidence. Phase 5 allows the retester completion to
  change `findings.status` **only** when the current status is
  `retest_requested` (`fixed → verified_fixed`, `still_reproducible → reopened`).
  The patch role cannot self-certify those states. Legacy/non-workflow retests
  still leave status unchanged.
- **Evidence task scope:** new captures send `task_id`; Traffic resolves legacy
  rows via linked `tool_calls`/`findings`. Don't filter Traffic only on
  `evidence.task_id`.
- **Logs:** in-memory 2,000-line ring + SSE; UUID attrs must be stringified or
  engagement/task filters miss them. Stdout remains the durable copy.
- **UI choices:** `@xyflow/react` + `dagre` graphs; reports are Markdown-only in
  phase 3 (PDF 501/deferred). Every list/detail needs loading/empty/error states;
  SSE screens reconnect without clearing their buffers or scroll.

### Phase-3 docs/tests

- [docs/ACCEPTANCE_PHASE3.md](docs/ACCEPTANCE_PHASE3.md) and
  [docs/ACCEPTANCE_PHASE4.md](docs/ACCEPTANCE_PHASE4.md) record the real UI
  walkthrough (engagement → approvals → finding/evidence → coverage → report →
  replay → retest → rules/logs/profile test).
- Keep `TestOrchestratorPlannerLoop` green; exercise task-LLM PUT, coverage graph,
  evidence replay, retest, profile test and rule test in integration/API checks.
- After any driver/orchestrator change, run the failure probes in
  `docs/ACCEPTANCE_PHASE4.md` (timeout, 429 chain, Stop, Postgres blip) before
  claiming readiness.


## Phase 5 (RBAC, campaigns, DFIR/blue/patch)

### Invariants added

1. **Server-side role matrix.** `internal/httpapi/rbac.go` is the control;
   `AppShell` nav filtering is cosmetic. Every role-restricted write also has a
   handler field check (DFIR `incident_notes`, blue `detected`, patch
   `status`/`assigned_to`). Never add a role-only UI gate without the API gate.
2. **Audit every successful authenticated mutating API call.** `auditWrites`
   records actor/role/method/path/status/resource/remote/timestamp. Never store
   request bodies, API keys, passwords or JWTs in `audit_log`.
3. **Patch cannot self-certify.** Patch may move `unverified|verified|open →
   assigned` and `assigned → patched`; only a completed retest can set
   `verified_fixed`/`reopened`. The retest handler sets `retest_requested`; the
   retester manager applies the verdict only for that status.
4. **Blue sanitization is server-side.** Blue gets `poc={}` and evidence
   `request={}`/`response={}` even on direct API calls. `sanitized=1` is opt-in
   for other roles. Never rely on the UI to hide exploit strings.
5. **DFIR is read-only + notes/timeline.** DFIR writes only `incident_notes` on
   tasks/findings/nodes; approval rules/users writes are 403.
6. **ATT&CK is static.** `internal/attack/techniques.json` is a bundled lookup;
   do not add a runtime ATT&CK API call. Kill-chain stages are a display mapping.
7. **Notifications are one call/event.** No retry loop or preferences system;
   `approvals.notified_at` keeps stale-approval notifications at-most-once.
8. **Bootstrap admin.** `httpapi.New` upserts the config admin; the last enabled
   admin cannot be demoted/disabled/deleted.
9. **No engine/gate changes.** Phase 5 is additive; scope-before-rules, the
   plugin-only tool path, evidence immutability and approval terminality remain.

### Verification

```bash
go test ./...
go test -race ./internal/httpapi/...
go vet ./... && gofmt -l .
cd web && npx tsc --noEmit && npm run build
# Server role matrix + campaign/retest/notification probes:
# see docs/ACCEPTANCE_PHASE5.md
```

Role users used in acceptance: `offense1`, `dfir1`, `blue1`, `patch1` with
`<role>-demo-123` passwords; bootstrap admin from `.env`. These are demo
accounts, not production.

### Phase-5 docs

- [docs/ACCEPTANCE_PHASE5.md](docs/ACCEPTANCE_PHASE5.md) — role probes, campaign
  IDs, kill-chain counts, sanitization/retest/notification results.
- [docs/API.md](docs/API.md) — phase-5 routes/fields/role matrix.
- [docs/SCHEMA.md](docs/SCHEMA.md) — migration 0009.
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — phase-5 enforcement/data flow.

## Phase 6 (tool registry, scope UX, theme, browser, MCP)

### Invariants added

1. **Registry is static; tier-3 is disabled.** `tool_definitions` is seeded in
   migration 0010 (42 rows: 17 tier-1, 19 tier-2, 6 tier-3). Tier-3 rows exist
   for later but must not be enabled/integrated in phase 6. Don't add a
   marketplace/discovery UI.
2. **Task toolset is a snapshot.** `engagement_tool_settings` persists explicit
   true/false for every tier-1/2 definition; `tasks.tool_ids` is copied at task
   creation. Never mutate a running task's toolset. The Toolset screen only
   affects new tasks.
3. **Risk feeds the gate, scope still first.** Safe auto-approves; needs_approval
   uses rules/human; destructive requires a human in manual mode. Full-auto
   (`tasks.approval_mode=auto`) skips approval pauses but never scope. Custom MCP
   defaults to needs_approval.
4. **Browser actions are gated.** `hackbot_browser` navigate/click/fill/read
   calls go through the Phase 2 gate; navigate checks the target URL and
   click/fill check the current page URL. Browser-only toolsets suppress core
   `hackbot_http_request`/`hackbot_run_command` (record/report remain) so curl/
   shell cannot substitute for the browser; a custom MCP server disables the
   suppression.
5. **Browser network evidence is first-class.** `get_network_requests` posts
   page request/response records to `/api/evidence` with `source=browser`
   (migration 0011). Keep the normal SHA-256/evidence_id binding; never add a
   direct replay path that bypasses the gate.
6. **Scope editor emits the existing scope JSON.** Excludes always win; URL path
   prefixes are boundary-aware and fail closed when unknown. Empty scope blocks
   engagement/task creation (default deny) — never allow-all. The task preview
   must use the compiled scope, not a client-only guess.
7. **MCP config is role-scoped.** Enabled servers merge into opencode `mcp` only
   for `allowed_agent_roles`; custom tool calls pass through the plugin gate.
   Test connection performs initialize + tools/list; default risk is
   needs_approval until reclassified.
8. **Theme is CSS variables.** Don't hardcode palette colors in components;
   graphs/JSON/evidence/logs must use the `--graph-*`/`--json-*`/surface
   variables so both themes stay legible. Default dark, persisted in
   localStorage.
9. **No engine/scope/approval/evidence semantic changes** beyond the phase-6
   tool registry, approval mode, browser evidence source, and browser-only core
   suppression. Scope-before-rules, plugin-only tool path, immutable evidence and
   approval terminality remain.

### Verification

```bash
go test ./...
go test -race ./internal/httpapi/...
go vet ./... && gofmt -l .
cd web && npx tsc --noEmit && npm run build
node --check internal/opencode/plugin/hackbot.js
# live: docker app health, browser bridge health, MCP test connection
```

### Phase-6 docs

- [docs/ACCEPTANCE_PHASE6.md](docs/ACCEPTANCE_PHASE6.md) — registry/risk counts,
  scope/asset preview, theme computed colors, browser login/evidence/scope
  denial, MCP test/worker-only/first-call hold.
- [docs/API.md](docs/API.md) — toolset/MCP/scope/browser/approval-mode routes.
- [docs/SCHEMA.md](docs/SCHEMA.md) — migrations 0010/0011.
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — phase-6 tool/browser/MCP/theme.
- [docs/RUNBOOK.md](docs/RUNBOOK.md) — toolset, scope, bridge, MCP, theme.

## Phase 7 (stability, helper, skills, coverage, adaptive loop)

- UI live data is SSE-primary; polling only when disconnected. `useApi` must keep
  stale data mounted during refresh. Do not reintroduce a Loading swap or a
  concurrent polling loop.
- Chat/steering is persisted `task_messages`; planner wake-up reads the latest
  human messages. Keep tests for this path.
- Helper endpoints are read/draft only. Do not add execute/save tools to the
  helper; findings context is summarized. Drafts require explicit operator save.
- Skills are task-role attachments; session start appends them to the system
  prompt, writes `.opencode/skills/<slug>/` and enables the `skill` tool.
- `session_debug` is the exact prompt/tool/skill snapshot. Keep it updated when
  session construction changes.
- Coverage = tested/total anchors; show raw counts and a note on denominator
  growth. The run loop is budget/coverage driven; round count is a safety cap.
- Do not place the primary working tree in `/tmp`; preserve a backup because
  environment restarts can wipe it.

## Phase 8a (scope-gate hardening)

- Browser scope must be enforced at the Playwright context route for EVERY
  HTTP(S) request, not only the action gate; the scope callback creates
  audit rows and the bridge fails closed / rechecks page.url after actions.
- `hackbot_run_command` opaque commands (zero targets, interpreter/script,
  shell meta, direct script file) must never auto-approve, including in
  full-auto. This is option (b); do not claim OS-level containment.

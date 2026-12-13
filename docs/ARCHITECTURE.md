# Hackbot architecture

## Components

```
┌──────────────┐   REST + SSE    ┌─────────────────────────┐    SQL     ┌────────────┐
│  Next.js UI  │────────────────▶│      Hackbot API (Go)   │───────────▶│ Postgres   │
│  (phase 2)   │◀────────────────│  gate · rules · broker  │◀───────────│  (pool)    │
└──────────────┘                 │  store · report export  │            └────────────┘
                                 └───────────▲─────────────┘
                                             │ REST gate / decisions
                                 ┌───────────┴─────────────┐
                                 │  Orchestrator (phase 2)  │
                                 │  planner → workers       │
                                 └───────────┬─────────────┘
                                             │ CLI / SDK
                                 ┌───────────▼─────────────┐
                                 │  opencode sessions       │
                                 │  planner / worker / rep. │
                                 └───────────┬─────────────┘
                                             │ only through the gate
                                             ▼
                                  authorized in-scope targets
```

| Component | Responsibility | Phase |
|---|---|---|
| `cmd/hackbot` | config, migrations, HTTP server, approval janitor, graceful shutdown | 1 ✅ |
| `internal/httpapi` | REST, SSE broker, gate, report export | 1 ✅ |
| `internal/scope` | target parsing + fail-closed allow/deny engine | 1 ✅ |
| `internal/toolcall` | canonical tool string, argv tokens, network target extraction | 1 ✅ |
| `internal/approval` | rule evaluation (string / RE2 / argv-prefix) | 1 ✅ |
| `internal/store` | all SQL; typed models; sentinel errors | 1 ✅ |
| `internal/opencode` | config renderer, isolated workspace, CLI driver, event parser, embedded gating plugin | 2 ✅ |
| Orchestrator | planner → intents → workers → graph writeback, budgets, usage | 2 ✅ |
| Gating plugin | native `hackbot_*` tools + `execute.before/after`, default-deny permissions | 2 ✅ |
| Minimal task console | `/ui/tasks/{id}`: sessions, tool calls, planner text, approvals | 2 ✅ |
| Full Next.js UI | tasks, graph, findings, assets, approvals, profiles, HITL chat | done |

## Phase 2 runner

```
POST /api/tasks/{id}/start
        │
        ▼
Orchestrator (in-process goroutine)
  ├─ ensure goal node
  ├─ planner session ── opencode run --agent planner --format json
  │     └─ hackbot_submit_intents  (gated, auto-approved)
  ├─ intent nodes + anchors + goal→intent edges
  ├─ worker sessions (≤ tasks.max_workers) ── opencode run --agent worker
  │     ├─ hackbot_http_request   → gate → fetch → evidence → output
  │     ├─ hackbot_run_command   → gate → sanitized shell → output
  │     ├─ hackbot_record_finding→ gate → findings (evidence threshold)
  │     └─ hackbot_submit_worker_report
  ├─ facts/hints/new assets → graph, anchors, edges
  └─ re-invoke planner with updated graph; stop at zero new intents / budget
```

Each session gets an isolated `XDG_CONFIG_HOME` (so the operator's global
opencode agents/MCPs are not loaded) and the real `HOME` for native provider
auth. The plugin is written to `.opencode/plugins/hackbot/index.js`; the
workspace is removed after the session. Native model ids come from
`llm_profiles` (no defaults), and `llm_usage` tracks per-session tokens/turns.

## The interception gate (implemented)

The gate is the only path that creates executable tool calls.

```
opencode plugin wants to run a tool
        │  (native hackbot_* tool; built-in tools are denied)
        ▼
POST /api/tasks/{id}/tool-calls  {session_id, tool_name, input}
        │
        ├─ 1. session belongs to task?             no  → 400
        ├─ 2. toolcall.Parse → canonical/targets
        ├─ 3. scope.Compile(engagement.scope_rules)  fail → 403 fail-closed
        ├─ 4. scope.EvaluateAll(targets)              deny → 403 scope_denied
        │                                               (tool_call=scope_blocked,
        │                                                approval denied by system)
        ├─ 5. approval.Evaluate(rules)                deny → 403 rule_denied
        │                                              auto → 200 approved (by rule)
        │                                              none → 202 pending + SSE
        ▼
human approves/denies (or 30-min janitor expires)
        │
        ▼
bridge executes the tool, then PATCH /api/tool-calls/{id}
        │
        ├─ POST /api/evidence     (request/response + sha256)
        └─ POST /api/findings     (evidence_id, graph node, PoC)
```

Ordering is a security property: **scope is evaluated before rules**, so an
`auto_approve` rule can never widen an engagement's scope. A malformed stored
scope fails closed (deny + audit row). The plugin blocks the opencode tool call
while the approval is pending; a denied/expired approval returns a tool error to
the model rather than executing.

### Approval lifecycle

```
                 ┌────────── rule: auto_approve ──────────┐
                 ▼                                        │
 (created) ──▶ pending ──human approved──▶ approved ──▶ tool_call approved
                 │  │                                   │
                 │  └──human denied──────▶ denied ─────▶ tool_call denied
                 └─────expires_at───────▶ expired ────▶ tool_call denied
```

Terminal decisions cannot be changed (409). The janitor runs every 30 seconds
and expires overdue rows in one data-modifying CTE; it also publishes
`approval.expired`.

### SSE broker

`httpapi.Broker` is an in-process fan-out with 32-event buffers per subscriber
and task/engagement filters. Slow consumers drop events; REST is the source of
truth. This keeps phase 1 dependency-free but means **one API process**.

## Data flow / audit model

- A session is an agent run. `sessions.parent_session_id` builds the tree;
  `opencode_session_id` maps to opencode.
- A tool call is one attempted action. `scope_verdict` stores the per-target
  verdict JSON; `target` is a human-readable summary; `status` tracks lifecycle.
- An approval is an immutable decision record (`rule`, `human`, or `system`).
- An exploration node is a claim/goal/intent/fact/finding/hint. Edges encode how
  it was produced; anchors tie it to assets.
- A finding references a node and (optionally) evidence. A finding is a claim
  made by an agent; “verified” is a human/automation decision, not automatic.
- Coverage is derived from anchored fact/finding nodes, so “tested” always has
  graph evidence.

## Migrations and operations

- Migrations are embedded (`db/embed.go`) and applied at boot unless
  `HACKBOT_MIGRATE=false`. A Postgres advisory lock serializes concurrent
  instances; each file runs in a transaction; version + SHA-256 checksum are
  stored in `schema_migrations`. Editing an applied file aborts startup.
- The server logs JSON with request IDs; request bodies are never logged.
- Graceful shutdown waits up to 10 s. SSE streams end with the server.
- `/api/healthz` pings the DB and returns 503 if it is down.
- `-migrate-only` applies migrations and exits (useful in CI/init containers).

## Security model

### Assets

| Asset | Where | Protection |
|---|---|---|
| Admin password | env → bcrypt hash in memory | never stored in DB; rate-limited login |
| JWT HMAC secret | env | ≥32 chars; dev mode uses an ephemeral secret |
| Provider API keys | `llm_profiles.api_key_encrypted` | AES-256-GCM + AAD; never returned by API |
| Evidence / PoCs | `evidence`, `findings` | DB access control + backups; may contain secrets |
| Session tokens | client | bearer header; SSE-only query fallback |

### Controls implemented

- Fail-closed scope: empty/malformed scope cannot authorize anything.
- Userinfo/host confusion (`http://allowed@evil`) is parsed by `net/url` and
  judged on the real host.
- IP/CIDR containment, port and scheme restrictions, deny-wins semantics.
- Rules default to human approval; destructive shell commands hard-denied.
- Scope cannot be bypassed by rules.
- API keys encrypted and write-only from the API's perspective.
- `fetch-models` blocks link-local metadata endpoints and caps response size.
- Single admin login with fixed-window failure limiting.

### Known limitations (must be closed before untrusted use)

1. **DNS rebinding / literal-only matching.** The gate does not resolve DNS. An
   allowed hostname could resolve to an internal address. Mitigation: resolve
   and verify A/AAAA against allowed CIDRs at execution time, pin the resolved IP
   in the egress proxy, and enforce a network firewall. Phase 4.
2. **Shell interpreter evasion.** `toolcall.Parse` extracts URLs, IPs, CIDRs,
   `host:port` and bare domains from shell tokens. `python -c "...requests..."`,
   encoded payloads, or nested shells can hide targets. Such calls fall through
   to human approval, but the gate cannot prove their targets. Mitigation: keep
   the plugin as the only allowed tool path and run workers under an egress
   allowlist/container (phase 4).
3. **No OS-level worker sandbox yet.** The phase-2 plugin default-denies all
   built-in tools, Code Mode's `execute`, and only allows the gated `hackbot_*`
   tools; shell children get a sanitized env. This is process-level isolation,
   not a container. Phase 4 should run each worker in a container with only
   proxy egress and a DNS-pinned allowlist.
4. **Single admin, no attribution.** All decisions are `human`; there is no
   per-user identity or RBAC. Fine for one competition operator, not for teams.
5. **In-memory SSE broker.** Multiple API replicas would not share events. Add
   Postgres `LISTEN/NOTIFY` (or a broker service) before scaling out.
6. **Regex auto-approve rules are admin-controlled bypasses.** They are audited
   (`rule_matched`) and still scope-gated, but review them like firewall rules.
   `argv_prefix` is intentionally strict (single simple command, no interpreters).
7. **`fetch-models` allows private/localhost base URLs by design** (local
   relays). Only link-local/metadata is blocked; DNS is not resolved.
8. **No built-in TLS.** Terminate TLS at a reverse proxy; do not expose the API
   directly.
9. **Stateless JWTs cannot be revoked** before expiry. Use a short TTL and rotate
   `HACKBOT_JWT_SECRET` to invalidate all sessions.
10. **Evidence can contain secrets/PII.** Protect DB backups and exports; the
    report exporter includes raw evidence.

## Scaling path

- Keep the API stateless apart from the SSE broker; move broker events to
  Postgres `LISTEN/NOTIFY` or Redis when running >1 replica.
- The orchestrator should be a worker process with a DB-backed lease per task
  (`SELECT … FOR UPDATE SKIP LOCKED`) so tasks survive API restarts.
- Per-task opencode workspaces on a shared volume; clean them after evidence and
  transcripts are persisted.
- Budgets and turn limits are DB counters, not in-memory.

## Roadmap

| Phase | Scope |
|---|---|
| 1 (done) | schema, migrations, auth, CRUD, scope gate, approvals+SSE, evidence, findings, coverage, profiles, Markdown report |
| 2 (done) | opencode driver + isolated config, gating plugin (native tools, default deny), planner/worker loop, graph writeback, usage budgets, live console, real lab acceptance |
| 3 (done) | full Next.js UI, graphs, replay/retest, rules/history, logs, Markdown reports |
| 4 (done) | bounded sessions/process-group kill, profile failover/stalled, SSE resume, DB retry/reconcile, health, demo seed, runbook |
| 5 (done) | RBAC/users/audit, campaigns + static ATT&CK kill chain, DFIR notes/timeline, blue sanitization/detection, patch workflow/retest automation, webhook notifications |
| 6 (done) | tool registry/toolset, structured scope UX + path prefixes, light/dark theme, Playwright browser tool, custom MCP configs, task manual/full-auto |
| 7 | PDF, recording proxy, worker egress sandbox/DNS pinning, multi-instance broker, SSO/tenancy, retention policy |

---

## Phase 3 — product surface

```
Browser (Next.js static export, embedded at /)
  ├─ AppShell: auth + persistent engagement context + nine sections
  ├─ Tasks detail: session tree, SSE events, LLM editor, graph
  ├─ Assets: tree + React Flow/dagre coverage + per-task graph
  ├─ Findings/Traffic: evidence viewer, gate replay, retest
  ├─ Approvals: pending/history/rules + tester
  ├─ Agents: resolved role models + fixed worker override
  ├─ LLM Profiles: CRUD, refresh models, connection test
  └─ Logs: bounded ring + SSE tail
        │ fetch/EventSource (JWT)
        ▼
Go API ── Postgres
  ├─ replay executor: stored request → normal gate → HTTP → evidence
  ├─ retester: reporter-labelled opencode session (worker toolset) → verdict
  ├─ coverage graph endpoint, engagement report, log ring
  └─ multi-LLM worker plan: fixed override / rotation / ordered failover
```

- The Next.js app uses `output: "export"`; the Go binary embeds `web/out` with
  `all:out` and serves routes with `index.html` fallback. No Next server, no
  second port. API paths are never swallowed by the SPA.
- Graphs use `@xyflow/react` + `dagre` (layered). Coverage colors tested/untested;
  clicking a node shows anchors/nodes/tasks. The per-task graph shows node types
  and spawns/derived_from/yields/proves edges.
- Reports are Markdown-only in phase 3: per-engagement and per-task, grouped by
  severity, with evidence excerpts and the goal→intent→fact→finding chain.
- Logs are an in-memory ring (2,000) + SSE subscribers; stdout remains the
  durable copy. Engagement filtering maps to the engagement's task ids.
- Replay is server-side and gate-first: it creates a tool call/approval exactly
  like a worker; only after approval/auto-approval does it send the HTTP request.
- Retest is an opencode session labelled `reporter` using the worker toolset; it
  writes a `finding_retests` verdict/evidence. Phase 3 left status unchanged;
  phase 5 applies the verdict only when the finding is `retest_requested`.
- Multi-LLM is a requested phase-3 capability: ordered worker profiles with
  rotation or failover; the gate/driver semantics are unchanged.

### Phase 3 limitations

- PDF export is deferred; Markdown is the hand-off artifact.
- Logs are not persisted in the database and reset on restart.
- The Next.js bundle is a build artifact (`web/out`); `make build`/`make web`
  must run before a plain `go build`/`go test` in a fresh checkout.
- Retest uses the worker agent permissions under a reporter-labelled session;
  the reporter role itself remains tool-less for planning.
- Multi-instance SSE, worker egress sandboxing and DNS pinning were deferred;
  they remain phase 6.

| Phase | Status |
|---|---|
| 1 | done — schema/auth/CRUD/gate/evidence |
| 2 | done — opencode driver/plugin, planner loop, budgets, minimal console |
| 3 | done — full static UI, graphs, replay/retest, rules/history, logs, reports |
| 4 | PDF, recording proxy, sandbox/egress, multi-instance broker, RBAC |

---

## Phase 4 — hardening

- **Bounded sessions.** The driver now applies `SessionSpec.Timeout`; on deadline
  it kills the process group (`Setpgid`/SIGKILL) with a 2 s wait delay. Session
  rows end `failed` with an explicit timeout message; the planner/worker
  failover layer decides whether another profile can continue.
- **Profile chains.** Planner/reporter: explicit role → task default → ordered
  worker list. Worker: fixed role (chain of one) → ordered list → default.
  Rotation chooses a starting point but failover still walks the rest. Every
  failure is attributed to `sessions.llm_profile_id`; total exhaustion stores
  `tasks.status=stalled` + `tasks.error` instead of leaving the task `running`.
- **Store resilience.** Critical writes/reads retry transient Postgres errors
  with bounded backoff. A failed final write leaves a terminal reason; boot
  `ReconcileOrphanRuns` handles a process crash.
- **SSE.** Broker events carry monotonic IDs and a 2,000-event ring; clients
  reconnect with `last_event_id`/`Last-Event-ID`. Slow consumers may drop live
  delivery, but a reconnect replays buffered events (REST remains source of
  truth). Logs have sequence IDs too.
- **Liveness.** Every active session emits a 10 s heartbeat from the
  orchestrator; the UI shows heartbeat age and the Health view exposes profile
  success/error rate, task burn and queue depth.
- **Demo seed** is DB data only, prefixed `DEMO -`, and does not execute tools;
  the runbook defines cold start, scope/profile setup, rules, kill/restart and
  report export.

### Phase 4 limitations

- Logs are in-memory and reset on restart.
- SSE replay is single-process/bounded; multi-instance fan-out remains phase 6.
- A server crash can orphan the opencode child (separate process group); the
  boot reconciler corrects DB state, but operators should stop tasks before a
  restart. The per-task Stop path kills the group.
- Demo seed requires migrations; it uses direct SQL and is not a live run.

| Phase | Status |
|---|---|
| 1–4 | done |
| 5 | done — RBAC/audit, campaigns/ATT&CK, DFIR/blue/patch, notifications |
| 6 | done — tool registry/toolset, scope UX, theme, browser tool, custom MCP |
| 7 | multi-instance SSE/queue, PDF, egress sandbox, recording proxy, SSO/tenancy |


---

## Phase 5 — teams, campaigns and handoffs

Phase 5 adds the structures the other four teams need without changing the
offensive engine, scope gate, approval gate, evidence writer or opencode driver.

### Role enforcement

```
JWT {usr, role}
   │
   ▼
authenticate ──► authorize (route matrix) ──► auditWrites ──► handler
                                                        │
                                        field-level role checks
                                        (DFIR notes / blue detected /
                                         patch status+assigned)
```

- `users` is DB-backed (bcrypt); the bootstrap admin is refreshed from config.
- `internal/httpapi/rbac.go` holds the server route matrix. It is the control, not
  the nav filter. Handlers additionally validate the exact writable fields.
- Every successful authenticated mutating API request writes `audit_log`
  (actor, role, method/path/status, resource, remote, timestamp; no bodies).
- Legacy tokens without a `role` claim are treated as `admin` (they were the
  single-operator phase-1..4 login). New tokens always carry a role.

### Campaigns + ATT&CK

```
campaigns 1─* tasks (across engagements) 1─* findings / exploration_nodes
                                                │ technique_ids jsonb
                                                ▼
                                   static ATT&CK lookup (867)
                                                │ first tactic
                                                ▼
                       7-stage kill chain (recon … objective)
```

- `campaigns` is a grouping above tasks; a task has at most one campaign.
- `technique_ids` is stored on findings and intent/finding nodes. The bundled
  lookup is generated once from MITRE CTI; no runtime API.
- `GET /api/campaigns/{id}` returns tasks/findings/nodes for the UI timeline.
- DFIR timeline exports are chronological Markdown over tool calls + findings +
  approvals; they are intentionally different from the findings report.

### DFIR, blue, patch

- **DFIR** writes only `incident_notes` on tasks/findings/nodes and reads the
  rest; incident timeline exports are available from campaign/task.
- **Blue** sees server-sanitized findings/evidence (`poc`, request/response
  removed), can set the `detected` tri-state, and can read coverage. The
  sanitization is in the handler layer so a direct API call cannot bypass it.
- **Patch** writes only `status`/`assigned_to` and triggers retests. The
  transition table forbids self-certifying `verified_fixed`/`reopened`; only a
  completed retester result applies those. The retester manager changes status
  only when the finding is already `retest_requested`.

### Notifications and audit

- One Slack-compatible webhook call per event (finding above threshold, campaign
  objective reached, pending approval older than N). `approvals.notified_at`
  makes stale-approval notification at-most-once. No retry/preferences system.
- `audit_log` covers role-restricted writes and approval decisions; it records
  route/resource metadata, not request bodies or secrets.

### Phase 5 limitations

- ATT&CK stage mapping is a display heuristic (first tactic); the bundle is not
  a full ATT&CK database.
- Campaigns are created through the API/UI; the demo seed does not bake one in.
- Notifications are one-way webhooks with no retry/preferences UI.
- Audit is route/resource metadata, not a full before/after diff.
- Blue sanitization applies to findings/evidence; coverage graph facts remain
  visible as coverage data.
- Multi-instance SSE/queue, PDF, egress sandbox and SSO remain phase 6.


---

## Phase 6 — tool sources, scope UX, theme and browser/MCP

```
Browser/UI
  ├─ ScopeEditor (rows + bulk paste + excludes) → scope.Rules (JSON)
  ├─ Toolset (per-engagement) → task.tool_ids snapshot
  ├─ ThemeProvider (data-theme CSS vars)
  └─ MCP Servers (CRUD + test)
        │
Go API ── Postgres
  ├─ tool_definitions / engagement_tool_settings / mcp_server_configs
  ├─ risk-aware gate (safe / needs_approval / destructive; manual vs auto)
  ├─ task approval_mode/tool_ids
  └─ evidence.source = browser
        │
opencode session
  ├─ dynamic hackbot_tool_* tools (registry command templates)
  ├─ hackbot_browser (direct plugin tool) ── host Playwright bridge
  ├─ mcp config merged per allowed role (custom servers)
  └─ plugin execute.before gate (all non-plugin tools)
```

### Tool registry / toolset

- The registry is static seed data, not a marketplace. Tier-1 is default on;
  tier-2 is per-engagement; tier-3 rows exist disabled and are not integrated.
- A task snapshots the effective tool UUIDs at creation. The runner loads the
  definitions and passes `HACKBOT_TOOLS_JSON` to the worker plugin. The plugin
  registers dynamic `hackbot_tool_*` tools; each executes its invocation
  template only after the normal gate. MCP servers are session-scoped by role.
- Safe tools auto-approve; needs_approval follows rules/human; destructive
  requires a human in manual mode. `tasks.approval_mode=auto` bypasses approval
  pauses for in-scope calls but never bypasses scope. Browser-only toolsets
  suppress core HTTP/shell tools (record/report remain) so the browser choice
  cannot be silently replaced by curl/shell.

### Scope UX

- Structured rows are converted to the existing `scope.Rules` JSON; no new
  scope table. Path prefixes are evaluated with deny precedence; a host-only
  target fails closed when path prefixes exist. Empty scope is blocked at
  engagement/task creation (default deny).
- The task preview calls `GET /api/engagements/{id}/scope-preview` and shows
  include/exclude counts plus known assets in/out before start.

### Theme

- `ThemeProvider` writes `data-theme` and `localStorage`; the CSS defines dark
  and light variables for surfaces, text, graphs, JSON/code, logs and the
  campaign timeline. Graph edge/label/minimap colors and JSON token colors use
  the same variables; no per-component hardcoded palette.

### Playwright browser

- Direct plugin tool `hackbot_browser` backed by `browser-bridge/server.js`
  (Playwright core + Chromium). The plugin keeps the current page URL and gates
  navigate/click/fill/read actions; scope is the Phase 2 engine.
- `get_network_requests` returns page request/response records; the plugin posts
  each to `/api/evidence` with `source=browser`, so a worker can bind an
  `evidence_id` to a finding. The bridge is a host/sidecar service; Docker uses
  `host.docker.internal`.
- Authenticated flows keep the browser context (cookies) across tool calls.

### Custom MCP

- `mcp_server_configs` is CRUD + test (initialize + tools/list). The test action
  shows tool names/raw error before enabling.
- Enabled servers merge into `opencode.json` `mcp` only for roles in
  `allowed_agent_roles`; permissions allow external tools only for those
  sessions. The plugin hook gates every MCP tool; risk defaults to
  needs_approval until reclassified.

### Phase 6 limitations

- Browser bridge is not packaged in the container image; it runs on the host
  (or a sidecar) and is reachable via `HACKBOT_BROWSER_URL`.
- Tier-3 tools are placeholders; no marketplace/discovery.
- Local binary templates fail if the binary is not installed; no install manager.
- MCP transport support in the test client is best-effort HTTP/SSE; runtime
  transport is opencode-owned.
- Toolset core suppression is limited to browser-only sessions; a custom MCP
  server disables it.
- Theme is client-side only (no server user preference).
- No egress sandbox/DNS pinning; browser bridge and MCP commands are trusted
  operator infrastructure.

## Phase 7 — self-service, helper and adaptive completion

- Task detail is SSE-primary; polling is a disconnected-stream fallback only.
  `useApi` is stale-while-revalidate so live cards stay mounted.
- Operator chat is persisted in `task_messages`; the manager injects the latest
  human messages into the next planner wake-up as steering.
- A global helper panel reads role-scoped UI APIs. The optional helper session is
  a tool-less opencode agent (`helper`) and cannot execute; the deterministic
  fallback only formats current state or drafts. Findings are summarized, not
  raw evidence.
- Skills are task-role attachments. At session start the manager loads them,
  appends them to the role system prompt, writes `.opencode/skills/<slug>/` and
  allows the `skill` tool only when attached.
- Custom agent definitions are configuration records; they do not alter a live
  task automatically.
- Coverage completion is tested/total from anchors; the UI shows raw counts and a
  live explanatory note when discovery grows the denominator.
- The run loop is budget/coverage driven: default 4M tokens / 1,000 turns, hard
  20M / 5,000, planner 200 rounds as a stuck-loop backstop. Per-opencode session
  timeouts (2h/1h) remain process safety bounds, not task stop conditions.

## Phase 8a — scope-gate hardening

- Browser scope is enforced in two layers: the action gate at call time and a
  Playwright `context.route` callback for every HTTP(S) request. The callback
  can abort redirects, subresources, XHR/fetch and click-initiated navigation;
  denied requests become audit rows + SSE violations. The bridge also re-checks
  `page.url()` after navigate/click/fill and fails the action on a block.
- In Human/Semi-human modes `hackbot_run_command` has an opaque-command rule
  ahead of risk/rule auto-approval: no target, interpreter/script invocations,
  shell meta and direct script files require human approval. Full auto bypasses
  every approval rule (competition mode), so scope is the only hard gate;
  OS-level egress allowlisting remains the follow-up for opaque commands.

## Phase 8c

The verifier never follows redirects; it records 3xx responses. It supports normalized/exact/status matching, explicit cross-principal expectations, per-attempt gate/session/evidence audit, and ends verifier sessions. Endpoints are keyed by engagement+host+method+path and endpoint tests use a NULL-safe principal key. Worker findings derive endpoint identity and principal from evidence and merge stronger duplicate evidence/severity. Principal static headers/token-storage auth is encrypted at rest and exposed by name only.

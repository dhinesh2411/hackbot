# Hackbot

Self-hosted, multi-agent AI pentest/red-team orchestration for **authorized**
internal security competitions and engagements. Hackbot owns scope enforcement,
approvals, evidence and the exploration graph; it delegates every LLM call to
[opencode](https://opencode.ai) sessions (planner / worker / reporter).

> **Release 2.3.0 — Phase 9: OOB callbacks, report-grade findings and operations.** Adds an HTTP out-of-band collector, multipart uploads, iframe support, HAR/WebSocket viewer, CVSS/VRT/CWE/remediation fields with SARIF export, h1.db duplicate pre-check, Prometheus metrics and backup/bridge tooling. Phase 8c/8d/8e principals, skill catalog, secure login, verifier hardening and report redaction/PDF remain included.
>
> Phase 6: the phase-5 team/RBAC platform gains a real tool registry
> and per-engagement toolset, structured bulk-paste scope UX with URL path
> prefixes and an asset preview, a light/dark theme, a Playwright browser tool
> with gated authenticated flows and browser evidence, and custom MCP server
> configuration with a connection test. Tasks support **manual approval** or
> **full automatic** (scope still enforced). **No model/provider is seeded**; see
> [docs/OPENCODE_AGENTS.md](docs/OPENCODE_AGENTS.md). Graph library: React Flow +
> dagre. Reports: Markdown-only.

## Why this shape

- **Fail-closed scope gate.** Every tool call is normalized, its network targets
  extracted, and checked against `engagements.scope_rules` *before* approval
  rules run. Out-of-scope targets are rejected even if a rule would auto-approve
  them. A scope with no allow entries is invalid.
- **Human-in-the-loop by default.** A tool call that matches no rule pauses.
  The UI sees it over SSE, a human decides, and the opencode plugin resumes the
  blocked tool call only after the decision.
- **No native tool bypass.** opencode agents are default-deny; the plugin
  registers only the gated tools and Code Mode's `execute` (which has its own
  `fetch`) is denied.
- **Every action is auditable.** Sessions, tool calls, approvals, graph nodes,
  findings and raw HTTP evidence are rows, not logs; role-restricted writes also
  land in `audit_log` (actor, role, route, resource, timestamp).
- **Teams share one evidence model, not one login.** Roles are enforced in the
  API: DFIR writes only incident notes, blue only detection (and sees sanitized
  findings/traffic), patch only status/assignment/retest, admin manages users and
  rules.
- **Tools are registry-backed and gated.** Tier-1/2 tools and Playwright/MCP
  sources are selected per engagement and snapshotted into new tasks. Safe tools
  auto-approve; needs_approval/destructive use the normal gate; destructive
  requires a human in manual mode. Full-auto tasks skip approval pauses but
  never the scope gate.
- **Scope is built, not hand-edited.** A row editor + bulk paste produces the
  same fail-closed scope JSON, with excludes always winning, URL path prefixes,
  and a live in/out asset preview before a task starts. Empty scope is blocked.
- **Browser and MCP are first-class tool sources.** The worker can use a
  Playwright browser context (cookies/auth flows) with every navigate/click/fill
  gated and network requests captured as `source=browser` evidence; custom MCP
  servers are CRUD/test/role-scoped and default to needs_approval.
- **No custom LLM router.** Provider/model selection lives in `llm_profiles`;
  Hackbot renders them into opencode's own agent/provider config.
- **Gate-respecting replay/retest.** Traffic/finding replays call the normal gate
  (and can pause for a human). Retests are reporter-labelled opencode sessions;
  their verdict never flips a finding without human confirmation.

## Quickstart

Prerequisites: Go 1.24+, Postgres 14+ (or Docker for `deploy/docker-compose.yml`).

```bash
cp .env.example .env

# Generate real secrets and put them in .env:
openssl rand -base64 48   # HACKBOT_JWT_SECRET (>= 32 chars)
openssl rand -base64 32   # HACKBOT_ENCRYPTION_KEY (exactly 32 bytes, base64)

set -a; . ./.env; set +a
# This workspace already has web/out and a built bin/hackbot:
./bin/hackbot            # applies db/migrations/*.sql at boot, listens on :8080
# After UI/source changes:
# make build             # npm ci/build -> static UI -> embedded Go binary
```

Open **http://127.0.0.1:8080/** and sign in with the bootstrap admin (or a role
user created in Users). The
Next.js app is a static export embedded in the binary and served at the site
root; `/_next/*` assets are embedded with `all:out`.

Verify:

```bash
curl -s localhost:8080/api/healthz
HACKBOT_BASE_URL=http://127.0.0.1:8080 \
HACKBOT_SMOKE_PASSWORD="$HACKBOT_AUTH_PASSWORD" ./scripts/smoke.sh
```

### Running a real task

1. Install `opencode` (tested with 2.1.2) and authenticate its provider, **or**
   create an `openai-compatible` profile with a base URL + API key.
2. Set `HACKBOT_API_URL` to the URL the plugin should call back (defaults to the
   listen address, e.g. `http://127.0.0.1:8080`) and `HACKBOT_OPENCODE_BIN` to
   the binary (default `opencode`).
3. In the UI: **Engagements** → create + scope, **Assets** → add the in-scope
   IP/domain/endpoint, **LLM Profiles** → create the provider/native profile,
   **Tasks** → create with the profile and start.
4. Watch the task detail live, approve gated calls on **Approvals**, inspect the
   finding/evidence, check the **Assets → Coverage graph**, and download the
   per-engagement/per-task Markdown report.

The console uses DB-backed users/roles: sign in as the bootstrap admin (from
`.env`) or a role user created in **Users**. A fragment token (`/#token=<jwt>`)
is accepted for operators/CI; fragments are not sent to the server. The legacy
`/ui/tasks/{id}` URL redirects to `/tasks/detail?id=…`.

`smoke.sh` creates an engagement, asset, profile, task and session, then proves
all four gate outcomes (auto-approve, pause → human approve, out-of-scope deny,
destructive-command deny), evidence/finding/coverage and the Markdown report.
It deletes its engagement at the end.

### Using Docker

```bash
cp .env.example .env   # fill in JWT secret, encryption key, DB password
docker compose -f deploy/docker-compose.yml up --build
```

The app container waits for `postgres` to become healthy and applies migrations
itself. The Dockerfile builds the static UI in a Node stage, embeds it in a
CGO-free Go binary, and runs on distroless.

**Docker task execution uses the host opencode CLI via bind mounts.** The image
itself does not package opencode; `deploy/docker-compose.yml` mounts the host
opencode binary, `.config/opencode`, skills, Go tools and nuclei templates
(via `$HACKBOT_HOST_UNC`, default `\\wsl.localhost\kali-linux\home\kali` — the
UNC form is required on Docker Desktop/WSL2, POSIX `/home/...` bind sources
arrive as empty overlays) into the container and sets
`HACKBOT_OPENCODE_BIN=/usr/local/bin/opencode`. Mutable opencode state (share
DB/state/cache) lives in named volumes seeded from the host by
`scripts/bootstrap-opencode-volumes.sh`; the volumes survive container
recreates. This is a current-machine setup: install/authenticate opencode on
Kali first. Without the mount the UI/API/seed still runs, but tasks cannot
start. For a portable image, package opencode + provider auth into the image.
Seed inside the Docker stack with:

```bash
./scripts/compose.sh exec -T postgres \
  psql -U "${POSTGRES_USER:-hackbot}" -d "${POSTGRES_DB:-hackbot}" < scripts/seed_demo.sql
```

## Tests

```bash
go test ./...          # unit + full API integration tests
go test -race ./...    # broker/SSE race check
```

Integration tests start an **embedded Postgres 16** (no Docker/root needed) on a
free port, apply the real migrations and exercise the real HTTP handler. The
first run downloads ~80 MB into `.cache/embedded-pg` (gitignored).

Useful overrides:

| Variable | Effect |
|---|---|
| `HACKBOT_TEST_DATABASE_URL` | Use an existing **disposable** Postgres instead of embedded |
| `HACKBOT_SKIP_DB_TESTS=1` | Skip DB-backed integration tests (unit tests still run) |

## What works today

| Area | Status |
|---|---|
| Postgres schema + forward migrations (checksummed, advisory-locked) | ✅ |
| DB users/roles + JWT auth, bcrypt, login rate limit, audit log | ✅ |
| Engagement + scope CRUD, scope-check endpoint | ✅ |
| Assets CRUD + derived tested/untested coverage | ✅ |
| Tasks, per-role LLM profiles, sessions (tree-ready) | ✅ |
| Tool-call gate: scope → rules → human pause | ✅ |
| Approval rules (string / RE2 / argv-prefix), CRUD + starter policy | ✅ |
| Approvals queue + SSE (`approval.pending/decided/expired/auto_approved`) | ✅ |
| Evidence capture API (raw request/response + SHA-256) | ✅ |
| Findings CRUD + bulk status | ✅ |
| Exploration graph (nodes/edges/anchors) | ✅ |
| LLM profiles CRUD, AES-256-GCM keys, `fetch models` | ✅ |
| HITL chat storage | ✅ |
| Markdown report export | ✅ |
| opencode driver: isolated config, real session, event stream, timeouts | ✅ |
| Gating plugin: native tools, default-deny permissions, blocking approvals | ✅ |
| Planner loop: intents → workers → graph writeback → re-plan → stop | ✅ |
| Per-session `llm_usage` + budget/affordability checks | ✅ |
| HTTP evidence capture from the gated tool (literal request/response) | ✅ |
| Finding evidence threshold (high/critical require evidence_id) | ✅ |
| Full Next.js static UI: nav, engagement context, all nine sections | ✅ |
| Tasks list + detail: session tree, live SSE, tool-call drill-down | ✅ |
| Multi-LLM task assignment: ordered workers, A,B rotation, fixed override | ✅ |
| Findings: bulk status, chain, evidence viewer, replay, retest | ✅ |
| Phase 5 RBAC: DB users/roles, server route matrix, field-level writes, audit | ✅ |
| Campaigns: multi-task objectives, static ATT&CK tags, kill-chain timeline | ✅ |
| DFIR: incident notes inline, campaign/task incident timeline export | ✅ |
| Blue: server-sanitized findings/traffic, detected tri-state, coverage read | ✅ |
| Patch: open→assigned→patched→retest workflow, my-assigned view | ✅ |
| Notifications: finding/campaign/stale-approval webhook events | ✅ |
| Phase 6 tool registry: 42 seeded definitions, tier-1/2/3, risk tiers | ✅ |
| Per-engagement Toolset + new-task tool snapshot | ✅ |
| Structured scope editor: bulk paste, excludes, URL path prefixes, validation | ✅ |
| Task scope preview: include/exclude counts + assets in/out before start | ✅ |
| Light/dark CSS-variable theme; graph/JSON/evidence variants verified | ✅ |
| Playwright browser tool: auth flows, scope-gated actions, browser evidence | ✅ |
| Custom MCP servers: CRUD, test, worker-only merge, default needs_approval | ✅ |
| Manual approval / full automatic task mode (scope still enforced) | ✅ |
| Assets: tree, coverage graph, per-task exploration graph | ✅ |
| Traffic: evidence list, request/response viewer, gate replay | ✅ |
| Approvals: pending, history filters, rule CRUD + tester | ✅ |
| Agents: role/model resolution + fixed worker override | ✅ |
| LLM Profiles: CRUD, refresh models, connection test, encrypted keys | ✅ |
| Logs: level/search/task filters + SSE tail | ✅ |
| Per-engagement and per-task standalone Markdown reports | ✅ |
| Operator Health: profile last success/error rate, budget burn, queue/sessions | ✅ |
| LLM failover + all-profiles `stalled` reason + session heartbeat | ✅ |
| Bounded opencode timeout/process-group kill; Postgres retry/reconcile | ✅ |
| SSE event IDs + `last_event_id` resume; demo seed; Runbook/failure-mode docs | ✅ |
| PDF report export | ⏳ phase 7 |
| Recording HTTP proxy for evidence | ⏳ phase 7 (direct capture is used now) |
| Worker egress sandbox / DNS-rebinding defense | ⏳ phase 7 |

Explicit non-goals for this phase: browser-extension capture, external
recon/ScopeSentry sync, noise governor/rate pacing, multi-tenant auth, PDF.

### Phase 5 team demo

1. **Users** (admin) → create `offense1`, `dfir1`, `blue1`, `patch1` with the
   demo passwords from [docs/ACCEPTANCE_PHASE5.md](docs/ACCEPTANCE_PHASE5.md).
2. **Campaigns** → create a multi-task objective; assign tasks on **Tasks →
   Detail → Campaign**; tag findings with ATT&CK IDs on the finding detail.
   The campaign page plots findings/nodes on the 7-stage kill chain.
3. **DFIR** → add incident notes on a task/finding; export the campaign/task
   incident timeline Markdown. **Blue** → open findings/traffic sanitized; set
   `detected`. **Patch** → assign/patched/request retest; only the retester can
   move it to `verified_fixed`/`reopened`.
4. Set `HACKBOT_NOTIFY_WEBHOOK_URL` (Slack-compatible) to receive finding,
   campaign-objective and stale-approval events; admin/DFIR can inspect the
   **Audit** page.

### Phase 6 tool/scope/browser demo

1. **Engagements → New** → use the structured ScopeEditor or bulk paste (e.g.
   `127.0.0.1/32`, `!http://127.0.0.1:18080/admin`), set ports/schemes, and
   create. Empty scope is blocked.
2. **Toolset** → choose tier-1/tier-2 tools for the engagement; tier-3 is
   disabled. **Tasks** shows the in/out asset preview and the Manual/Full
   automatic control; new tasks snapshot the toolset.
3. Start the host Playwright bridge (`browser-bridge/server.js`) and set
   `HACKBOT_BROWSER_URL` (Docker: `http://host.docker.internal:19120`). A
   browser-only toolset exposes `hackbot_browser`; authenticated flows keep
   cookies; network requests become `source=browser` evidence.
4. **MCP Servers** → add/test a server; it is merged only for allowed roles and
   defaults to needs_approval. The image includes
   `/usr/local/bin/hackbot-mcp-echo` (`echo`, `add`) for a connection test.
5. Toggle **☀ Light / ☾ Dark** in the top bar; the setting persists locally.

### UI technology choices

- **Graphs:** `@xyflow/react` (React Flow) + `dagre` layered layout for both the
  asset coverage graph and the per-task exploration graph. Reliable static-export
  click-through without WebGL/canvas dependencies.
- **Reports:** Markdown-only for phase 3. Per-engagement and per-task exports are
  standalone (severity groups, evidence excerpts, exploration chain). PDF is
  deferred; `/api/tasks/{id}/report.pdf` returns 501.

## Layout

```
cmd/hackbot/          binary: config, migrations, janitor, graceful shutdown
db/migrations/        embedded, forward-only SQL (applied at startup)
db/embed.go           //go:embed set
internal/
  config/             env parsing, secret requirements, dev-mode warnings
  auth/               login + HS256 JWT (role claim), bootstrap admin
  cryptoutil/         AES-256-GCM for provider keys
  database/           pgx pool + checksummed migration runner
  model/              API/domain types and enum vocabularies
  scope/              target parsing + fail-closed scope engine
  toolcall/           canonical tool string, argv tokens, target extraction
  approval/           rule evaluation (string/regex/argv_prefix)
  store/              all SQL (no SQL in handlers)
  httpapi/            REST, SSE broker, gate, report exporter, RBAC/audit
  opencode/           config renderer, CLI driver, workspace, gating plugin
  orchestrator/       planner/worker loop, budgets, graph writeback
web/                  Next.js app (static export) + embedded dist
  app/                engagements, campaigns, tasks, findings, assets, traffic,
                      approvals, agents, llm-profiles, toolset, mcp-servers,
                      logs, users, audit
  components/         app shell, graphs, scope editor, session tree, evidence, JSON viewer
web/embed.go          all:out embed + fs.FS
docs/                 SCHEMA.md, API.md, ARCHITECTURE.md, OPENCODE_AGENTS.md,
                      OPENCODE_INTEGRATION.md, ACCEPTANCE_PHASE2..6.md
deploy/               Dockerfile + compose
scripts/smoke.sh      end-to-end proof against a running server
```

## Security posture (read before deploying)

- DB-backed users with five roles; the server route matrix + field-level checks
  are the control (UI nav is cosmetic). The bootstrap admin is refreshed from
  `.env` at boot; role users are managed in Users (admin). The last enabled admin
  cannot be removed.
- Scope matching is literal (no DNS resolution). See the DNS-rebinding caveat in
  [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).
- The gate inspects structured HTTP tools and shell command tokens. A shell
  command that launches another interpreter (`python -c ...`) can hide targets;
  such calls still require human approval unless a rule says otherwise. Network
  egress from opencode workers is **not yet sandboxed** — do that in phase 3.
- The plugin is the only tool path; opencode is default-deny with only the
  role's gated tools enabled. Native profiles use the host's opencode auth while
  the config is isolated; custom-provider keys live in a 0600 workspace removed
  after each session. Worker shell commands get a sanitized env (no JWT/provider
  keys).
- Replays re-send stored requests **through the normal gate**. Phase 5 retests
  may auto-change a finding only when it is `retest_requested`
  (`fixed → verified_fixed`, `still_reproducible → reopened`); patch cannot
  self-certify. Blue findings/evidence are server-sanitized; audit rows store
  route/resource metadata, not bodies/secrets. Logs are an in-memory ring (2,000
  lines); full JSON stays on stdout.
- A terminal `stalled` task always carries an operator-readable `error`; a task
  never silently remains `running` when every profile fails or a session times
  out. Heartbeats are emitted every 10 s from active sessions. Demo data is
  prefixed `DEMO -` and must never be mixed with competition evidence.
- Provider API keys are encrypted at rest and never returned by the API; the
  `fetch models` call blocks link-local/metadata addresses while allowing
  localhost/private relays.
- The Playwright bridge is a trusted host/sidecar service (`HACKBOT_BROWSER_URL`);
  it is not packaged in the image. MCP commands and browser bridge are operator
  infrastructure; do not point them at untrusted code.
- Tool risk tiers are enforced server-side: safe auto, needs_approval via
  rules/human, destructive human in manual mode; full-auto still scope-gated.
  Custom MCP defaults to needs_approval. Empty scope blocks task creation.
- Theme is client-side (`localStorage`), default dark; graph/JSON colors use CSS
  variables.
- Use TLS in front of the API (reverse proxy) and keep `.env` at `0600`.

## Docs

- [Schema & sign-off checklist](docs/SCHEMA.md)
- [REST/SSE API reference](docs/API.md)
- [Architecture, gate flow, threat model](docs/ARCHITECTURE.md)
- [opencode agent configs (confirm these)](docs/OPENCODE_AGENTS.md)
- [Phase 2 acceptance results](docs/ACCEPTANCE_PHASE2.md)
- [Phase 3 UI acceptance results](docs/ACCEPTANCE_PHASE3.md)
- [Phase 4 acceptance results](docs/ACCEPTANCE_PHASE4.md)
- [Phase 5 acceptance results](docs/ACCEPTANCE_PHASE5.md)
- [Phase 6 acceptance results](docs/ACCEPTANCE_PHASE6.md)
- [Failure-mode audit](docs/FAILURE_MODES.md) · [Runbook](docs/RUNBOOK.md) · [Timed rehearsal](docs/REHEARSAL.md)
- [opencode integration design](docs/OPENCODE_INTEGRATION.md)

## License

MIT — see [LICENSE](LICENSE).

# Hackbot competition runbook

This is the operator checklist for a live, time-boxed, judged run. It assumes one
Hackbot process and one Postgres (the supported deployment). Read
[FAILURE_MODES.md](FAILURE_MODES.md) before the event.

## 1. Cold start (one command path)

```bash
cd /tmp/opencode/hackbot
./scripts/gen-env.sh                 # once; writes .env mode 0600 and a matching local DSN
./scripts/compose.sh up -d --build
# or local Postgres + the prebuilt binary:
#   set -a; . ./.env; set +a
#   ./bin/hackbot        # the checked-in binary already embeds web/out
#   # after UI changes: make build (runs npm ci/build then go build)
```

**Docker vs tasks:** the compose stack mounts the host opencode binary and its
native config/skills/tools into the Debian runtime and sets
`HACKBOT_OPENCODE_BIN=/usr/local/bin/opencode`. Real tasks therefore work in
Docker **when opencode is installed/authenticated on the host**. The image
itself does not package opencode; for another machine add the binary/auth or
extend the image. Without the mount, the UI/API/seed still works.

**Docker Desktop WSL mounts (read this before recreating the container):**
POSIX bind sources (`/home/kali/...`) are mistranslated by Docker Desktop into
empty root-owned overlay dirs — inside the container they look like
`overlay on /home/hackbot/.config/opencode type overlay ...` with
`drwxr-xr-x root root` contents, and opencode dies with
`PermissionDenied: FileSystem.makeDirectory (.../.local/share/opencode/log)`.
The same paths via their `\\wsl.localhost\kali-linux\home\kali` UNC form mount
correctly with host uid/gid preserved, so `deploy/docker-compose.yml` defaults
every host bind to `${HACKBOT_HOST_UNC:-\\wsl.localhost\kali-linux\home\kali}`
(binary, `.config/opencode`, `.agents/skills` → `/skills`, `go/bin` →
`/opt/hackbot-tools`, `nuclei-templates`). Mutable opencode runtime state
(`.local/share` sqlite DB, `.local/state`, `.cache`) lives in **named volumes**
instead of a bind — the host opencode keeps the live DB open in the distro and
two kernels must not share one sqlite file over virtiofs. Seed/resync the
volumes from the host (sqlite `.backup` snapshot for the DB):

```bash
./scripts/bootstrap-opencode-volumes.sh          # first run / fill empty volumes
./scripts/compose.sh stop hackbot                # only before a --force resync
./scripts/bootstrap-opencode-volumes.sh --force  # wipe + reseed from host
./scripts/compose.sh up -d
./scripts/compose.sh exec -T hackbot sh -c '/usr/local/bin/opencode --version'  # expect v2.5.0
```

Named volumes (and `pgdata`) survive `compose up -d --force-recreate`; copied
files inside a container do not. Never `docker compose down -v` casually — it
deletes the Postgres and opencode volumes.

- UI: `http://<host>:8080/` (Next.js static export embedded in the binary).
- Health: `GET /api/healthz` (DB ping) and the UI **Health** page
  (`/api/operator/health`): profile last-success/error rate, active sessions,
  approval depth, task budget burn.
- Migrations apply at boot and are forward-only; do **not** delete the Postgres
  volume between restarts.
- Keep `.env` stable across restarts. A changed `HACKBOT_ENCRYPTION_KEY` makes
  stored provider keys unreadable; a changed JWT secret logs everyone out.
- Start the stack *before* the clock starts and leave one tab on Health, one on
  Approvals, one on Tasks.

## 2. Create a real engagement + scope

1. Engagements → **New engagement**. Use `COMP - <target>` (the `DEMO -` prefix
   is reserved for seed data).
2. Scope rules (JSON). At minimum: one `allowed_domains` or `allowed_cidrs`,
   the allowed ports/schemes, and any explicit denies. Example:

```json
{
  "allowed_domains": ["app.target.example", "*.target.example"],
  "allowed_cidrs": [],
  "allowed_ports": [443, 8443],
  "allowed_schemes": ["https"],
  "denied_domains": ["admin.target.example"],
  "denied_cidrs": [],
  "denied_ports": []
}
```

3. Use **Scope check** with a real URL/host and a deliberately out-of-scope URL.
   Both must give the expected verdict before any task starts.
4. Assets → add the domain/subdomain/service/endpoint tree. This is what the
   coverage graph and planner see; add the known entry points now.

## 3. Add and verify an LLM profile

1. LLM Profiles → New profile. Pick `native` (opencode owns provider auth) or
   an `openai-compatible`/`openai`/`anthropic` profile with base URL + model.
2. Paste the API key once (write-only; it is never echoed). Save.
3. Click **↻ Refresh models** for compatible providers; pick a model from the
   fetched list, or type the exact upstream model id.
4. Click **Connection test**. It must say **PASS**; a failure shows the raw
   provider error. Do not start a task until this passes. Never select the
   disabled `DEMO - offline demo model` (base URL `127.0.0.1:1`): it is seed data,
   not a real provider.
5. For a task-level chain, open Tasks → Detail → LLM config and add 2–3 profiles
   in order; enable rotation only when you want A,B,A,B. A fixed worker model
   overrides rotation. Keep an independent backup provider in the chain.

## 4. Create and run a task

1. Tasks → New task: write a goal that names the in-scope host, the exact proof
   you want, and a stop condition. Set token/turn budgets for the event window
   (start at 200k/40; raise only after checking Health burn).
2. Start. Watch the task detail: session tree, tool calls, **live events**, and
   the heartbeat line. A healthy idle worker still produces `session.heartbeat`
   every 10 s even when no tool call fires.
3. Approvals tab: approve/deny gated calls. Scope-denied calls never appear;
   they are recorded as system denials.
4. Pause = stop the current run with status `paused` (resume from Tasks/Detail).
   Stop = terminal `cancelled`. Both kill the opencode process group; verify no
   child remains if you had to intervene manually.

## 5. Approval rules to pre-load (review before the clock)

Rules are evaluated **after** the hard scope gate; no rule can approve an
out-of-scope target. Pre-load and test each one in Approvals → Rules → Run rule
test, then save. Suggested starting set (adjust names/patterns to the target):

| Intent | match_type | pattern | tool_pattern | effect | priority |
|---|---|---|---|---|---|
| Safe in-scope HTTP reads | string | `GET https://` | `hackbot_http_request` | auto_approve | 100 |
| Safe recon: nmap | argv_prefix | `["nmap"]` | `hackbot_run_command` | auto_approve | 100 |
| Safe recon: dns tools | argv_prefix | `["dig"]` / `["host"]` / `["whois"]` | `hackbot_run_command` | auto_approve | 100 |
| Writes need a human | string | `POST https://` | `hackbot_http_request` | require_approval | 50 |
| Writes need a human | string | `PUT https://` | `hackbot_http_request` | require_approval | 50 |
| Writes need a human | string | `PATCH https://` | `hackbot_http_request` | require_approval | 50 |
| Writes need a human | string | `DELETE https://` | `hackbot_http_request` | require_approval | 50 |
| Deny destructive shell | regex | `(?i)(\brm\s+-rf\b|\bmkfs\b|\bdd\s+if=|\bshutdown\b|\breboot\b)` | `hackbot_run_command` | deny | 1 |
| Deny metadata endpoints | regex | `(?i)(169\.254\.169\.254|metadata\.google\.internal|100\.100\.100\.200)` | `*` | deny | 1 |

Notes/caveats to review aloud before saving:

- `argv_prefix` deliberately rejects pipes, redirections, `;`, `$()`, variable
  expansion and interpreters (`bash -c`, `sh -c`, `python -c`). A rule that
  cannot parse the command does **not** match; the call falls through to the
  default human decision (or a later rule). Do not add a broad auto-approve rule
  for `hackbot_run_command`.
- The `GET https://` rule is broad for readable in-scope HTTP; if the target has
  state-changing GETs, remove it and approve reads manually.
- The deny rules are defense-in-depth; scope should already exclude metadata
  and destructive targets. Deny rules do not require the target to be in scope.
- Test the exact adversarial strings in the rule tester: `nmap host && rm -rf /`,
  `bash -c 'nmap host'`, `curl https://target.example/` and the actual target.
- The demo seed contains the same pattern shape for reference only.

## 6. Failure recovery during the demo

First check the UI **Health** page and the task detail reason. Then:

| Symptom | First checks | Recovery |
|---|---|---|
| Task looks frozen | Health: active sessions, last profile success, heartbeat; task error | If stalled, read reason; fix profile/config; Start again. If running, wait for the configured timeout; use Pause/Stop. |
| All profiles failing / 429 | Health error rate + last error; LLM Profiles connection test | Add/repair a backup profile, reorder the task chain, Start a stalled task; do not repeatedly restart the provider. |
| opencode crash / not found | session tree error; task error; `HACKBOT_OPENCODE_BIN`; `opencode --version` | Fix PATH/auth; stop the task; start a new one. A crashed session is bounded and failed. |
| `<defunct>` opencode processes pile up | `docker compose exec hackbot ps -eo stat,comm \| grep '^Z'` | Recreate with the current Compose file (`init: true`); Docker's init reaps the orphaned process groups Hackbot kills at task end. Existing zombies clear on recreate. |
| Postgres unavailable | `/api/healthz`; Postgres logs; `docker compose ps` | Restart Postgres only; do not delete the volume. Hackbot retries transient writes and reconciles orphaned runs at boot; stalled tasks can be restarted. |
| SSE disconnected | live dot / "reconnecting"; browser network | It reconnects with `last_event_id`; REST remains source of truth. Refresh the task page if the browser tab slept. |
| Approval never decided | Approvals pending; approval expiry; plugin wait | Decide or Stop the task; an approval timeout ends the worker session with a clear failed/stalled state. |
| Whole server restart | Postgres volume intact; `.env` unchanged | Start the binary; migrations are idempotent; boot reconciler marks previously active tasks `stalled` with a reason. New tasks can start immediately. |
| Report looks thin | Findings/evidence; coverage graph | Use the `DEMO -` seed for a populated demo; never present demo data as live competition evidence. Export the real report separately. |

Logs to check first, in order: UI **Logs** (engagement/task filters, SSE tail),
task error on the task page, `docker compose logs -f hackbot`, Postgres logs.
Full JSON is on stdout; the in-memory Logs ring keeps 2,000 lines and resets on
restart.

## 7. Export the report

- Engagement: Engagements → selected engagement → **Download report .md**.
- Task: Tasks → Detail → **Report .md**.
- Reports are Markdown-only in phase 3/4; include evidence excerpts and the
  goal → intent → fact → finding chain. Store the `.md` in the team drive and
  keep the UI open for screenshots if the judges want the graph.

## 8. Demo seed (thin live run)

```bash
set -a; . ./.env; set +a
./scripts/seed_demo.sh
# Docker/Postgres container alternative (psql lives in the postgres image):
# ./scripts/compose.sh exec -T postgres \
#   psql -U "${POSTGRES_USER:-hackbot}" -d "${POSTGRES_DB:-hackbot}" < scripts/seed_demo.sql
```

It creates/refreshes a `DEMO - Northwind Portal` engagement with five assets,
two intents, three findings (high/medium/low) with evidence, a completed task and
exploration graph, approval history + rules, and a demo profile. The script is
idempotent for `DEMO -` rows. It uses `psql` when available and a Go pgx runner
otherwise. Never merge demo findings into a competition report; the prefix is
deliberate.

## 9. Ownership

Fill names before the event:

| Layer | Owner | Backup | Notes |
|---|---|---|---|
| Engine / gate / orchestrator | ____ | ____ | scope, approvals, sessions, failover, retries |
| UI / SSE / reports | ____ | ____ | browser, graph, export, reconnect |
| LLM profiles / provider auth | ____ | ____ | connection tests, model chains, rate limits |
| Postgres / deployment | ____ | ____ | backups, restarts, volume, `.env` |

## 10. Timed rehearsal

Run one timed rehearsal on the lab before the event and record it in
[REHEARSAL.md](REHEARSAL.md): cold start → engagement/scope → profile test →
task start → first finding → report export. Use the numbers to set budgets; do
not use a quick smoke run as evidence that a 6-hour task is sized correctly.

## 11. Phase 5 roles and users

The bootstrap admin is refreshed from `.env` at boot. Create the team accounts
once in **Users** (admin only):

| User | Role | Demo password | Use |
|---|---|---|---|
| `offense1` | offense | `offense-demo-123` | tasks/findings/approvals/LLM/agents/campaigns |
| `dfir1` | dfir | `dfir-demo-123` | read everything; incident notes + timeline |
| `blue1` | blue | `blue-demo-123` | sanitized findings/traffic; detected; coverage |
| `patch1` | patch | `patch-demo-123` | finding status/assigned_to + retest only |

These are demo credentials; rotate/replace them for a real event. Login is
DB-backed; the JWT carries the role. The last enabled admin cannot be
demoted/disabled/deleted. Nav filtering is cosmetic: every role boundary is
enforced by the API (see [ACCEPTANCE_PHASE5.md](ACCEPTANCE_PHASE5.md)).

## 12. Campaign / ATT&CK tracking

1. **Campaigns → New campaign** (offense/admin): name + multi-task objective.
2. **Tasks → Detail → Campaign** assigns a task; campaigns may span engagements.
3. Tag findings on **Findings → Detail → ATT&CK technique IDs** (`T1190`,
   `T1078`, `T1059`, …). Intent/finding nodes can also be tagged through
   `PATCH /api/nodes/{id}`.
4. The campaign page plots findings/nodes on the 7-stage kill chain
   (`recon → initial_access → execution → persistence →
   privilege_escalation → lateral_movement → objective`) using the static
   867-technique bundle. Set the campaign status to `objective_reached` when the
   objective is met; this fires the notification.
5. **Export incident timeline** downloads the standalone Markdown action log
   (tool calls + findings + approvals), not the findings report.

## 13. DFIR / blue / patch handoffs

- **DFIR** adds `incident_notes` inline on a task or finding (and nodes via API);
  exports campaign/task incident timelines. Everything else is read-only;
  approval-rule/user writes are 403.
- **Blue** opens **Findings**/**Traffic** with the sanitized toggle locked on:
  technique, target/outcome metadata and evidence status only; raw exploit
  payload/commands and replay are not sent. Blue sets `detected` (`yes/no/
  unknown`) on a finding/node; coverage graph is read-only.
- **Patch** uses the finding's patch workflow:
  `open/unverified/verified → assigned → patched → request retest`. Only the
  retester result can set `verified_fixed`/`reopened`; patch self-certification
  returns 403. The findings list defaults to “my assigned” (`assigned_to`).
- Keep the DFIR/blue/patch tabs on separate role logins during the demo; do not
  share the admin token.

## 14. Notifications and audit

Set in `.env` and restart Hackbot:

```bash
HACKBOT_NOTIFY_WEBHOOK_URL=https://hooks.slack.com/services/...   # empty = off
HACKBOT_NOTIFY_MIN_SEVERITY=high          # low|medium|high|critical
HACKBOT_NOTIFY_APPROVAL_AGE=10m           # pending approval age
```

One Slack-compatible POST per event: `finding.created` (threshold),
`campaign.objective_reached`, `approval.pending` (once per approval, tracked by
`approvals.notified_at`). No retry/preferences system. Test with a local stub
before the event; the acceptance run used a stub receiver and then cleared the
URL.

**Audit** (admin/DFIR) shows actor/role/method/path/status/resource/remote/time
for every successful authenticated mutating API call. Bodies/secrets are never
stored. Use it for “who approved/changed that?” questions.

## 15. Phase 5 acceptance evidence

- [ACCEPTANCE_PHASE5.md](ACCEPTANCE_PHASE5.md) — role probes, campaign/task IDs,
  kill-chain counts, blue sanitization, patch retest result, notification events.
- Campaign export: `/tmp/opencode/p5-campaign-timeline.md` (110,732 bytes) and
  task export `/tmp/opencode/p5-task-timeline.md` (3,428 bytes) from the run.
- UI screenshots: `/tmp/opencode/p5-campaign.png`,
  `/tmp/opencode/p5-blue-finding3.png`, `/tmp/opencode/p5-patch-finding3.png`.
- Webhook evidence: `/tmp/opencode/p5-webhook/events.jsonl`.

## 16. Phase 6 toolsets and approval mode

- **Toolset** (per engagement): tier-1 defaults are checked; tier-2/3 live under
  “advanced / situational”; tier-3 is disabled/not integrated. Saving persists
  explicit enables/disables; **new tasks** snapshot the list, running tasks keep
  theirs.
- **Manual approval** (default): safe tools auto-approve; needs_approval uses
  rules/human; destructive always needs a human. **Full automatic** skips the
  approval pause for in-scope calls but the hard scope gate still runs.
- The task create screen has one Manual/Full automatic control and one “Create
  scan” button. Full auto is appropriate only for a tightly scoped lab run.
- Local binaries are command templates; if a binary is not installed the tool
  returns an execution error. Tier-3 is not wired.

## 17. Scope editor / out-of-scope setup

1. Engagements → New engagement → **ScopeEditor**.
2. Add include rows (domain, wildcard, IP, CIDR, URL path prefix) or paste one
   per line in **Bulk paste** (`!` excludes; `domain:`/`wildcard:`/`ip:`/
   `cidr:`/`url:` accepted).
3. Excludes appear in the red **Always blocked** section; they always win.
4. Set allowed ports/schemes (e.g. `18080` / `http` for the lab).
5. Empty scope is blocked (default deny); create stays disabled until at least
   one valid include exists.
6. On **Tasks**, the scope preview shows N included/N excluded and known assets
   in/out before start. The backend also compiles scope and refuses empty
   engagements/tasks.

URL path prefixes are boundary-aware; a host-only target fails closed when path
prefixes are configured. A browser navigate to an excluded path returns 403.

## 18. Playwright browser bridge

The browser tool is a direct plugin tool backed by a host Playwright bridge:

```bash
cd /tmp/opencode/hackbot/browser-bridge
npm install                      # once
HACKBOT_BROWSER_TOKEN=<redacted-local-value> PORT=19120 \
  CHROME_PATH=/usr/bin/chromium node server.js
```

For Docker, set in `.env`:

```bash
HACKBOT_BROWSER_URL=http://host.docker.internal:19120
HACKBOT_BROWSER_TOKEN=<redacted-local-value>
```

Then recreate Hackbot. The worker tool `hackbot_browser` exposes navigate,
screenshot, get_dom_text, click, fill, wait_for, get_console_logs and
get_network_requests. Every action is scope-gated; network requests are
captured as `source=browser` evidence and can be bound to a finding via
`evidence_id`. A browser-only toolset suppresses core HTTP/shell tools for that
session.

The local acceptance lab is `/tmp/opencode/p6-lab/server.py` on port 18080
(`alice`/`secret`); start it with `python3 ...` if needed. It is a test fixture,
not part of the product.

## 19. Custom MCP servers

- **MCP Servers** (admin/offense) → Add server. stdio connection:
  `{"command":["/usr/local/bin/hackbot-mcp-echo"]}`; http/sse:
  `{"url":"https://...","headers":{...}}`.
- **Test connection** performs initialize + tools/list and shows the tool names
  or raw error before saving. Allowed roles are planner/worker/reporter;
  default risk is needs_approval.
- Enabled servers are merged into the relevant opencode session configs only.
  Custom MCP calls go through the plugin gate; the first call is held for
  approval by default.
- The image includes the test echo server `/usr/local/bin/hackbot-mcp-echo`
  (tools `echo`, `add`). The acceptance servers are disabled after the run; turn
  one on to use it. Tier-3 tools are unrelated and remain disabled.

## 20. Theme

Top-bar **☀ Light / ☾ Dark** toggles and persists in localStorage (default
dark). The palette is CSS-variable based; coverage/exploration graphs, evidence
JSON, logs and the campaign timeline have both variants. If a graph looks
illegible, check that the component uses the `--graph-*` / `--json-*` variables
rather than a hardcoded color.

## 21. Phase 6 acceptance

See [ACCEPTANCE_PHASE6.md](ACCEPTANCE_PHASE6.md): tool registry counts/risk gate,
scope editor + asset preview, light/dark graph/evidence screenshots, browser
login task/evidence/scope denial, custom MCP UI/test and worker-only config.

## 13. Phase 7 live controls

- Ensure `.env` has `HACKBOT_SESSION_TIMEOUT=2h`,
  `HACKBOT_PLANNER_TIMEOUT=1h`, `HACKBOT_MAX_PLANNER_ROUNDS=200`,
  `HACKBOT_DEFAULT_TASK_BUDGET_TOKENS=4000000`,
  `HACKBOT_DEFAULT_TASK_BUDGET_TURNS=1000`,
  `HACKBOT_MAX_TASK_BUDGET_TOKENS=20000000`,
  `HACKBOT_MAX_TASK_BUDGET_TURNS=5000`; recreate the app container for env
  changes to take effect.
- Task detail shows coverage `% (tested/total)` and budget headroom. Tag new
  assets/discoveries as they arrive; the note explains denominator growth.
- A written task — “cover the app then stop” — is coverage-driven. Raise budget
  from task detail when progress is real and the ceiling is near.
- Skills: import/edit on Skills; attach to worker/planner/reporter on Agents.
  After starting a new session, use “Debug session config” to verify the exact
  system prompt contains the skill and the tool list is the one expected.
- AI helper: use the floating AI button or the per-screen draft buttons. Read the
  draft, edit it, then save explicitly. It never executes or saves.
- MCP draft only configures an existing server/command/URL; it never deploys code.

Windows Docker fallback: if the WSL Docker pipe is unavailable, `scripts/compose.sh`
falls back to the Windows CLI (`/mnt/c/Program Files/Docker/Docker/resources/bin/docker.exe`)
addressing the repo via its `\\wsl.localhost\kali-linux\tmp\opencode\hackbot` UNC path.
Recreation is safe with the UNC binds + named volumes in `deploy/docker-compose.yml`
(see section 1) — no `--volumes-from` preservation needed.

## 14. Phase 8a browser/shell guard

- The Playwright bridge must receive `scope.api` and `scope.token` from the
  plugin and call `/api/tasks/{id}/browser-scope` for every browser request.
  If the bridge cannot reach the callback it fails closed (aborts).
- Expect `hackbot_browser_request` rows with `scope_blocked` for redirects,
  subresources and click escapes; they are also `scope_violation` SSE events.
- Full-auto **never prompts**: opaque `hackbot_run_command` calls, destructive
  tools and explicit deny rules are all auto-approved. The hard scope gate still
  runs for every parseable network target. Human/Semi-human modes still require
  a person for opaque shell commands.

## Migration 0018 deployment runbook

> **Status 2026-12-16:** migrations through 0031 are applied; live Hackbot is
> 2.3.16 and passed the 32-check smoke plus the 20-check UI smoke. The Docker Desktop WSL bind-mount failure seen
> during the deploy (POSIX `/home/kali/...` sources arriving as empty
> root-owned overlays) is fixed by mounting the host paths via their
> `\\wsl.localhost\kali-linux\home\kali` UNC form, with mutable opencode state
> in named volumes seeded by `scripts/bootstrap-opencode-volumes.sh` — see
> section 1. The procedure below remains the rollback/deploy reference.

The new binary expects the Phase 8e schema. **Do not deploy it against the
live 0017 schema.** Until this runbook is intentionally executed, keep 0018
unapplied.

### Preconditions

- A maintenance window and operator approval to deploy.
- A tested backup location with enough free space.
- The old 2.1.1 binary/image retained for rollback.
- `pg_dump` and `psql` access to the production database.

### Deploy

1. **Back up the database**
   ```sh
   pg_dump "$HACKBOT_DATABASE_URL" --format=custom --file=hackbot-pre-0018.dump
   ```
2. **Stop the application**
   - Stop the running Hackbot container/service. Do not stop PostgreSQL.
3. **Apply migration 0018**
   - Preferred: boot the new binary with migrations enabled
     (`-no-migrate=false`) once, then stop it; or run the migration runner
     explicitly against the same database. Do not start normal task traffic
     until the migration succeeds.
4. **Verify the schema**
   ```sh
   psql "$HACKBOT_DATABASE_URL" -tAc \
     "select version from schema_migrations order by version desc limit 1;"
   ```
   The latest value must be at least `0018_phase8e_auth_sessions.sql`; the
   current head is `0027_phase9f_redteam_internal_rule.sql` (0019–0027 add
   internal tool rules/OOB tables, report fields, approval/coverage, bounty
   tools, custom task agents, red-team activities and the arsenal tool rule).
5. **Start/deploy the new binary**
   - Start the service and confirm `/api/healthz` and `/api/version`.
6. **Smoke**
   - Log in, load an engagement, list principals, and exercise a principal
     session/event read. Do not treat the deployment as complete until the smoke
     checks pass.
7. **Rollback**
   - Stop the new service.
   - Restore the dump:
     ```sh
     pg_restore --clean --if-exists --dbname="$HACKBOT_DATABASE_URL" \
       hackbot-pre-0018.dump
     ```
   - Redeploy the old 2.1.1 binary.
   - Verify `/api/version` and the previous schema_migrations head.

### Notes

- Migrations through 0027 are applied on the live database; keep this section
  as the rollback/deploy reference for older 2.1.x installs.
- Never run the new binary before step 3 completes.

## Phase 9 operations (2.3.0)

### Approval modes and Coverage Matrix (2.3.1)

- `manual` (Human): only explicit approval rules (safe HTTP reads, internal tools) auto-approve.
- `semi` (Semi-human): safe registry tools auto-approve; `needs_approval`/destructive tools and opaque
  `run_command` wait for a human.
- `auto` (Full auto): every tool auto-approves, including opaque shell commands,
  destructive tools and explicit deny rules. The hard scope gate still runs; use this
  only when you accept that shell commands can reach beyond the parsed target. Full
  auto also auto-activates a linked draft/approved/paused red-team activity.
- Switch modes at task creation or with the task-detail selector / `PATCH /api/tasks/{id}`;
  existing `manual` tasks were migrated to `semi` to preserve their old safe-auto behavior.
- Coverage Matrix: evidence auto-registers its endpoint; a finding marks its
  endpoint × vulnerability class × principal as `tested_vulnerable`; clean tests pass
  `vulnerability_class` + `coverage_result=tested_clean` on `hackbot_http_request`.
  The matrix includes the unauthenticated identity and refreshes every 5s; the task
  detail shows the same summary.

### OOB HTTP callbacks

- Set `HACKBOT_OOB_BASE_URL` to an address the **target** can reach. The default
  falls back to `HACKBOT_API_URL`; inside the Compose network `127.0.0.1` only
  reaches the target itself, so use a LAN/public URL for real engagements.
- Create tokens with the task-detail card or `POST /api/tasks/{id}/oob`; hits
  land on `/oob/{token}` (any method/sub-path, no auth — the token is the
  capability). Convert a hit with `POST .../oob/hits/{hitID}/evidence`.
- HTTP only; DNS callbacks are out of scope. Treat callback headers/body as
  hostile data.

### h1.db duplicate pre-check

```sh
./scripts/compose.sh -f deploy/docker-compose.h1.yml up -d
```

Mounts the host `~/h1-brain` read-only at `/h1-brain`. `GET /api/h1/search?q=`
and the worker tool `hackbot_h1_search` query the FTS index; `record_finding`
returns `possible_duplicates` automatically. Without the overlay the endpoint
returns `enabled=false` (no error).

### Full SecLists

```sh
./scripts/fetch-seclists.sh ~/seclists-full
# add HACKBOT_SECLISTS_DIR=/home/kali/seclists-full to .env first
./scripts/compose.sh -f deploy/docker-compose.wordlists.yml up -d
```

The default image keeps only the pinned web-content wordlists; the overlay
replaces `/usr/share/seclists` with the full checkout.

### Browser bridge, metrics, backup

```sh
./scripts/browser-bridge.sh start|stop|restart|status   # host :19120
curl -H "Authorization: Bearer $TOKEN" localhost:8080/api/metrics
./scripts/backup.sh backups                              # pg_dump + sha256
BASE_URL=http://127.0.0.1:8080 SMOKE_USER=admin SMOKE_PASSWORD=...   CHROME_PATH=/usr/bin/chromium node browser-bridge/ui_smoke.mjs
```

CI also builds the runtime image, emits an SPDX SBOM and a Trivy SARIF report
(`image` job). The UI smoke uses the runner's Google Chrome channel.

## OpenCode named-volume backup

The compose stack stores opencode cache/share/state in named volumes
(`hackbot_opencode-cache`, `hackbot_opencode-share`, `hackbot_opencode-state`),
not in host bind mounts. Back them up before recreating the container:

```sh
docker run --rm \
  -v hackbot_opencode-share:/data \
  -v "$PWD":/backup alpine \
  tar -czf /backup/opencode-share.tgz -C /data .
docker run --rm \
  -v hackbot_opencode-state:/data \
  -v "$PWD":/backup alpine \
  tar -czf /backup/opencode-state.tgz -C /data .
docker run --rm \
  -v hackbot_opencode-cache:/data \
  -v "$PWD":/backup alpine \
  tar -czf /backup/opencode-cache.tgz -C /data .
```

Restore with `tar -xzf` into the same volume. The opencode.db is ~900 MB; budget
space accordingly. The host `~/.config/opencode` bind mount is already covered by
normal host backups.

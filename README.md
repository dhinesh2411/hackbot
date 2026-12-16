# Hackbot

Self-hosted, multi-agent AI pentest/red-team orchestration for **authorized**
internal security competitions and engagements. Hackbot owns scope enforcement,
approvals, evidence and the exploration graph; it delegates every LLM call to
[opencode](https://opencode.ai) sessions (planner / worker / reporter).

> **Release 2.3.16 — Phase 9: Red Team Arsenal + operation templates, three execution modes (human / semi-human / full auto), red-team activities, target-aware Agent Builder, unlimited-zero budgets, live Coverage Matrix, more bounty tools, OOB callbacks and report-grade findings.** Adds human/semi-human/full-auto approval modes (full auto never prompts and auto-activates a linked activity; scope stays enforced), a Coverage Matrix that follows evidence/findings automatically, an HTTP out-of-band collector, multipart uploads, iframe support, HAR/WebSocket viewer, CVSS/VRT/CWE/remediation fields with SARIF export, h1.db duplicate pre-check, Prometheus metrics and backup/bridge tooling. Phase 8c/8d/8e principals, skill catalog, secure login, verifier hardening and report redaction/PDF remain included.
>
> Phase 6: the phase-5 team/RBAC platform gains a real tool registry
> and per-engagement toolset, structured bulk-paste scope UX with URL path
> prefixes and an asset preview, a light/dark theme, a Playwright browser tool
> with gated authenticated flows and browser evidence, and custom MCP server
> configuration with a connection test. Tasks support **human**, **semi-human** or
> **full-auto** approval (scope always enforced). **No model/provider is
> seeded**; see [docs/OPENCODE_AGENTS.md](docs/OPENCODE_AGENTS.md). Graph library:
> React Flow + dagre. Reports: Markdown, PDF and SARIF.

## Coverage speed for short events

Engagements have a **coverage profile** (`quick` 6 classes, `standard` 12,
`deep` 20). Task start runs a fast triage that marks clearly non-applicable
cells `inconclusive` without overwriting real tests. Planner intents per round
default to 12 and tasks support up to 32 parallel workers (8–16 practical on a
32 GB host); use `quick` for a 6–9 hour window. See
[docs/COVERAGE_SPEED.md](docs/COVERAGE_SPEED.md) for sizing and presets.

## Interim and partial reports

Export a report at any time. A running task is marked **INTERIM REPORT** with
the current task status, asset coverage, matrix tested percentage and finding
count; a stopped/incomplete scan is marked **PARTIAL COVERAGE REPORT**. The
same HTML print / Save as PDF path is used. See
[docs/REPORTING.md](docs/REPORTING.md).

## TCS findings report and fix verification

Hackbot exports a TCS-branded HTML findings report (cover, scope, severity,
executive summary, report card and technical findings) with annotated PoCs,
human collaboration steps and class-aware remediation. Use **Findings Report
PDF** (HTML print) on an engagement, **Report PDF (HTML)** on a task, or
**Finding PDF** on a finding. See [docs/REPORTING.md](docs/REPORTING.md).

Each finding now has a **Verify Fix** action that runs both the normal retest
and fix-bypass checks, and an **Engagement Learning memory** panel captures
lessons for the next scan.

## Verifier

Evidence replay supports HTTP/HTTPS, raw malformed traversal URLs, mTLS client
certificates, multipart files and binary bodies. A successful 2-of-2 check sets
the finding to `verified` and shows a green **2-of-2 verified** badge. See
[docs/VERIFIER.md](docs/VERIFIER.md).

## BEH-65 retest configuration

The BEH 2026 findings package is imported as two skills: the full
`beh-65-findings` playbook and the compact `beh-65-retest` index used by the
saved **BEH-65 Retester** worker agent. See
[docs/BEH_65_RETEST.md](docs/BEH_65_RETEST.md).

## Validated web-to-root lab

The repository includes a reproducible authorized lab test against Tomcat 8.5.19
(CVE-2017-12615): full-auto task → unique JSP shell via PUT → `uid=0(root)`
evidence → 2-of-2 finding verification → shell cleanup. See
[docs/WEB_TO_ROOT_TEST.md](docs/WEB_TO_ROOT_TEST.md) for the Docker targets
(Tomcat CVE-2017-12615 and Apache httpd CVE-2021-41773 with a SUID privesc),
task goals and results.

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

## Quickstart (existing development machine)

This is the fast path for a machine that already has the prerequisites and a
built `bin/hackbot` / `web/out`. For a fresh Linux/Windows machine use
[Install on another machine](#install-on-another-machine) below.

```bash
./scripts/gen-env.sh          # writes .env with real secrets; prints admin password
set -a; . ./.env; set +a       # native runs read process env, not .env automatically
make build                     # web static export + embedded binary
./bin/hackbot                  # migrations apply at boot; :8080
```

In a second terminal start the host Playwright bridge:

```bash
./scripts/browser-bridge.sh start
```

Open **http://127.0.0.1:8080/** and sign in with `HACKBOT_AUTH_USERNAME` /
`HACKBOT_AUTH_PASSWORD` from `.env` (the generator prints them). Verify:

```bash
curl -s localhost:8080/api/healthz
curl -s localhost:8080/api/version
HACKBOT_BASE_URL=http://127.0.0.1:8080 \
HACKBOT_SMOKE_PASSWORD="$HACKBOT_AUTH_PASSWORD" ./scripts/smoke.sh
```

The Docker path loads `.env` itself; native binaries do not, so export it in the
shell (or use a systemd `EnvironmentFile`, PowerShell loader, etc.).

## Install on another machine

There are four supported shapes. Pick one; they all expose the same API/UI on
port **8080** and the optional Playwright bridge on **19120**.

| Host | Native (no container) | Docker |
|---|---|---|
| Linux | Full support; Go/Node/Postgres/opencode on the host | Full support; Debian image + host opencode mounts (`docker-compose.linux.yml`) |
| Windows | UI/API + HTTP/browser tools; shell/registry tools need WSL2 or Docker (see limits) | **Recommended for full tooling**: Docker Desktop + WSL2 (`docker-compose.yml`) |

### Common prerequisites

| Component | Version / notes |
|---|---|
| OS | x86_64 Linux, or Windows 10/11 with WSL2. 4 GB RAM minimum (8 GB recommended), 10 GB disk. |
| Git | 2.30+ |
| Go | 1.26+ (`go.mod` requires 1.26.0) |
| Node.js | 22 LTS (Next.js build + browser bridge) |
| PostgreSQL | 16 (14+ works); migrations apply at boot |
| opencode | 2.5+; authenticated provider. Hackbot delegates all LLM calls to it. |
| Chromium/Chrome | 120+; needed only for `hackbot_browser` and the bridge |
| Optional tools | `subfinder`, `httpx`, `nuclei`, `katana`, `naabu`, `tlsx`, `subzy`, `crlfuzz`, `urlfinder`, `shortscan`, `cdncheck`, `grpcurl`, `ffuf`, `gobuster`, `sqlmap`, `whatweb`, `nikto`, `arjun`, `commix`, `testssl.sh`; Docker mounts the host Go bin, so install them on the host with `./scripts/install-go-tools.sh`. |

Hackbot is an **API plus a static UI embedded in the Go binary**. The browser
bridge is a separate host/Node process; it is optional for HTTP-only work but
required for browser tool calls. No LLM provider is seeded; create a profile in
the UI or authenticate opencode.

### Native Linux (no Docker)

Tested on Debian/Ubuntu/Kali. Run as a normal user; use a service account for
production.

1. **System packages** (Debian/Ubuntu; adapt package names for your distro):

   ```bash
   sudo apt update
   sudo apt install -y git curl ca-certificates build-essential \
     postgresql postgresql-client python3 python3-pip chromium
   # Node 22 (the distro package may be older):
   curl -fsSL https://deb.nodesource.com/setup_22.x | sudo -E bash -
   sudo apt install -y nodejs
   ```

   Install Go 1.26+ from <https://go.dev/dl/> if your distro packages an older
   version. Install opencode from <https://opencode.ai/> and verify:

   ```bash
   go version          # go1.26.x
   node --version      # v22.x
   opencode --version
   opencode auth login

   # Optional registry tools (subfinder/httpx/nuclei/naabu/tlsx/subzy/...):
   ./scripts/install-go-tools.sh
   export PATH="$HOME/go/bin:$PATH"
   ```

2. **PostgreSQL**:

   ```bash
   sudo systemctl enable --now postgresql
   sudo -u postgres psql
   ```

   In `psql` create a role/database (use a strong password; the generated
   `.env` below contains `POSTGRES_PASSWORD` you can reuse):

   ```sql
   CREATE USER hackbot WITH PASSWORD 'replace-with-your-db-password';
   CREATE DATABASE hackbot OWNER hackbot;
   \q
   ```

3. **Clone and configure**:

   ```bash
   git clone https://github.com/dhinesh2411/hackbot.git
   cd hackbot
   ./scripts/gen-env.sh          # refuses to overwrite an existing .env
   ```

   Edit `.env` for native execution. Minimum changes:

   ```dotenv
   HACKBOT_DATABASE_URL=postgres://hackbot:replace-with-your-db-password@127.0.0.1:5432/hackbot?sslmode=disable
   HACKBOT_OPENCODE_BIN=/usr/local/bin/opencode   # or `opencode` on PATH
   HACKBOT_API_URL=http://127.0.0.1:8080
   HACKBOT_BROWSER_URL=http://127.0.0.1:19120     # host bridge, native run
   CHROME_PATH=/usr/bin/chromium
   HACKBOT_WORKDIR=/home/<you>/.hackbot/workspaces  # writable by the run user
   ```

   `gen-env.sh` also generates `HACKBOT_BROWSER_TOKEN`; keep it. Optional:

   ```dotenv
   HACKBOT_SKILLS_DIRS=/home/<you>/.config/opencode/skills,/home/<you>/.agents/skills
   HACKBOT_H1_DB=/home/<you>/h1-brain/data/h1.db
   HACKBOT_OOB_BASE_URL=http://<reachable-address>:8080   # for OOB callbacks
   ```

   Create the work directory and make `.env` private:

   ```bash
   mkdir -p /home/<you>/.hackbot/workspaces
   chmod 600 .env
   ```

4. **Build the UI and binary**:

   ```bash
   make build     # npm ci/build -> web/out -> embedded Go binary
   # or: cd web && npm ci && npm run build && cd .. && go build -o bin/hackbot ./cmd/hackbot
   ```

5. **Run**:

   ```bash
   set -a; . ./.env; set +a
   ./bin/hackbot
   ```

   Migrations run automatically. If port 8080 is in use set `HACKBOT_ADDR` (e.g.
   `127.0.0.1:9090`); also update `HACKBOT_API_URL`/`HACKBOT_BROWSER_URL` and
   the UI origin accordingly.

6. **Browser bridge** (second terminal):

   ```bash
   cd browser-bridge && npm ci && cd ..
   ./scripts/browser-bridge.sh start       # uses HACKBOT_BROWSER_TOKEN + CHROME_PATH
   ./scripts/browser-bridge.sh status
   ```

7. Open <http://127.0.0.1:8080/>. Create a role user if you do not want to use
   the bootstrap admin; create an LLM profile under **LLM Profiles**.

8. **Optional systemd service** (replace paths/user):

   ```ini
   [Unit]
   Description=Hackbot
   After=network-online.target postgresql.service
   [Service]
   Type=simple
   User=hackbot
   WorkingDirectory=/opt/hackbot
   EnvironmentFile=/opt/hackbot/.env
   ExecStart=/opt/hackbot/bin/hackbot
   Restart=on-failure
   [Install]
   WantedBy=multi-user.target
   ```

   Run the browser bridge under the same account (or a second unit) with
   `HACKBOT_BROWSER_TOKEN`, `PORT=19120`, and `CHROME_PATH` exported.

### Native Windows (no Docker)

> **Recommended for Windows:** use **WSL2 + the native Linux steps** (or the
> Docker Desktop method below). The fully native Windows binary runs the API,
> UI, HTTP and browser tools, but `hackbot_run_command` executes through
> `/bin/bash` and the bundled shell tools are Linux utilities. Full shell/registry
> tool execution therefore needs WSL2 or Docker (Git Bash is only used to build/configure, not to run shell tools).

Fully native Windows steps (API/UI/HTTP/browser):

1. Install **Git for Windows** (Git Bash), **Go 1.26+**, **Node.js 22**, **PostgreSQL 16**
   (EDB installer), **Google Chrome**, and the Windows build of **opencode** from
   <https://opencode.ai/>. Verify in PowerShell:

   ```powershell
   go version
   node --version
   opencode --version
   ```

2. Create the database with **SQL Shell (psql)** or pgAdmin:

   ```sql
   CREATE USER hackbot WITH PASSWORD 'replace-with-your-db-password';
   CREATE DATABASE hackbot OWNER hackbot;
   ```

3. Clone in Git Bash and generate `.env`:

   ```bash
   git clone https://github.com/dhinesh2411/hackbot.git
   cd hackbot
   ./scripts/gen-env.sh
   ```

   Edit `.env` in Notepad/VS Code. Use Windows paths and the native bridge URL:

   ```dotenv
   HACKBOT_DATABASE_URL=postgres://hackbot:replace-with-your-db-password@127.0.0.1:5432/hackbot?sslmode=disable
   HACKBOT_ADDR=127.0.0.1:8080
   HACKBOT_OPENCODE_BIN=opencode
   HACKBOT_API_URL=http://127.0.0.1:8080
   HACKBOT_BROWSER_URL=http://127.0.0.1:19120
   HACKBOT_BROWSER_TOKEN=<generated by gen-env.sh>
   CHROME_PATH=C:\Program Files\Google\Chrome\Application\chrome.exe
   HACKBOT_WORKDIR=C:\hackbot-workspaces
   ```

   Create `C:\hackbot-workspaces` (PowerShell:
   `New-Item -ItemType Directory -Force C:\hackbot-workspaces`).

4. Build in **Git Bash**:

   ```bash
   cd web && npm ci && npm run build && cd ..
   go build -o bin/hackbot.exe ./cmd/hackbot
   ```

5. Run with the environment loaded. Git Bash:

   ```bash
   set -a; . ./.env; set +a
   ./bin/hackbot.exe
   ```

   PowerShell equivalent:

   ```powershell
   Get-Content .env | ForEach-Object {
     if ($_ -match '^\s*([A-Za-z_][A-Za-z0-9_]*)=(.*)$') {
       [Environment]::SetEnvironmentVariable($matches[1], $matches[2], 'Process')
     }
   }
   .\bin\hackbot.exe
   ```

6. Start the browser bridge in a second PowerShell window (or Task Scheduler):

   ```powershell
   cd browser-bridge
   npm ci
   $env:HACKBOT_BROWSER_TOKEN = "<paste from .env>"
   $env:PORT = "19120"
   $env:CHROME_PATH = "C:\Program Files\Google\Chrome\Application\chrome.exe"
   node server.js
   ```

7. Open <http://127.0.0.1:8080/>. For a Windows service use **NSSM** or Task
   Scheduler with `bin\hackbot.exe` and the same environment; run the bridge as a
   second service.

### Docker (Linux and Windows)

The image contains the Go binary + static UI + Debian runtime tools
(sqlmap/whatweb/nikto/ffuf/gobuster/arjun/commix/testssl.sh). **opencode is not
baked in**: the container mounts the host opencode binary/config, skills, Go
tools and nuclei templates. Mutable opencode state lives in named volumes, so
container recreates keep it. Without the opencode mount the UI/API works but
tasks cannot start.

Common Docker prep:

```bash
cd hackbot
./scripts/gen-env.sh
# edit .env:
#   HACKBOT_BROWSER_URL=http://host.docker.internal:19120
#   HACKBOT_BROWSER_TOKEN=<generated>
#   HACKBOT_HOST_HOME / HACKBOT_HOST_UNC as described below
```

Start the host browser bridge in a separate terminal:

```bash
cd browser-bridge && npm ci && cd ..
./scripts/browser-bridge.sh start
```

The Compose stack also exposes the container health check at
`/api/healthz`; use `./scripts/compose.sh logs -f hackbot` for logs.

#### Docker on Linux (native Docker Engine)

1. Install Docker Engine 24+ and the Compose plugin, add your user to `docker`
   (log out/in), and install/authenticate **opencode on the host**. Ensure these
   host paths exist (or edit/remove the mounts in the override):

   ```text
   ~/.opencode/bin/opencode
   ~/.config/opencode
   ~/.agents/skills   # see skills/README.md and scripts/install-skills.sh
   ~/go/bin
   ~/nuclei-templates
   ```

2. Set `HACKBOT_HOST_HOME=/home/<you>` and `HACKBOT_BROWSER_URL` in `.env`, then
   start with the **Linux POSIX mount override** (the base file uses
   Docker Desktop/WSL2 UNC paths):

   ```bash
   ./scripts/compose.sh -f deploy/docker-compose.linux.yml up -d --build
   ./scripts/compose.sh ps
   ```

3. Open <http://localhost:8080/>. The container reaches the host bridge through
   `host.docker.internal` (Compose adds `host-gateway`).

4. Optional local h1.db and full wordlists (POSIX sources):

   ```bash
   # add HACKBOT_H1_DB=/h1-brain/data/h1.db to .env
   ./scripts/compose.sh -f deploy/docker-compose.h1-linux.yml up -d
   # full SecLists:
   ./scripts/fetch-seclists.sh ~/seclists-full
   # add HACKBOT_SECLISTS_DIR=/home/<you>/seclists-full to .env
   ./scripts/compose.sh -f deploy/docker-compose.wordlists.yml up -d
   ```

5. Stop without deleting data: `./scripts/compose.sh down` (never `down -v`
   unless you intend to delete Postgres/opencode volumes).

#### Docker on Windows (Docker Desktop + WSL2)

1. Install **Docker Desktop**, enable the WSL2 backend and integration for your
   distro. Install/authenticate **opencode and Chromium inside that WSL distro**
   (the container mounts the WSL paths).

2. Clone **inside WSL** (not on `C:\`) and generate `.env` from that shell:

   ```bash
   git clone https://github.com/dhinesh2411/hackbot.git
   cd hackbot
   ./scripts/gen-env.sh
   ```

3. Edit `.env` for Docker Desktop:

   ```dotenv
   HACKBOT_HOST_UNC=\\wsl.localhost\Ubuntu\home\<you>
   HACKBOT_BROWSER_URL=http://host.docker.internal:19120
   HACKBOT_BROWSER_TOKEN=<generated>
   HACKBOT_OPENCODE_BIN=/usr/local/bin/opencode
   ```

   Use your actual distro/username; the default in `.env.example` is
   `\\wsl.localhost\kali-linux\home\kali`. Do **not** replace this with a POSIX
   `/home/...` path: Docker Desktop mistranslates those bind sources.

4. From WSL start the stack and the host bridge:

   ```bash
   ./scripts/compose.sh up -d --build       # uses docker.exe fallback automatically
   ./scripts/browser-bridge.sh start
   ./scripts/compose.sh ps
   ```

5. Open <http://localhost:8080/> (WSL2 localhost forwarding). If the Windows
   firewall blocks it, allow Docker Desktop/port 8080 in Windows Defender.

6. Optional WSL-side h1.db / full SecLists (UNC / WSL paths):

   ```bash
   # HACKBOT_H1_DB=/h1-brain/data/h1.db in .env
   ./scripts/compose.sh -f deploy/docker-compose.h1.yml up -d
   # HACKBOT_SECLISTS_DIR=\\wsl.localhost\Ubuntu\home\<you>\seclists-full in .env
   ./scripts/compose.sh -f deploy/docker-compose.wordlists.yml up -d
   ```

7. Logs/backup/stop:

   ```bash
   ./scripts/compose.sh logs -f hackbot
   ./scripts/backup.sh backups
   ./scripts/compose.sh down          # keeps named volumes
   ```

### Verify any installation

```bash
curl -s http://127.0.0.1:8080/api/healthz
curl -s http://127.0.0.1:8080/api/version
curl -s http://127.0.0.1:8080/api/metrics -H "Authorization: Bearer $TOKEN"
HACKBOT_BASE_URL=http://127.0.0.1:8080 \
HACKBOT_SMOKE_USER=admin \
HACKBOT_SMOKE_PASSWORD="$HACKBOT_AUTH_PASSWORD" ./scripts/smoke.sh
```

Then in the UI: **Engagements** → create + scope, **Assets** → add in-scope
targets, **LLM Profiles** → create provider/native profile, **Tasks** → create
with the profile and start. Watch the task detail live, approve gated calls on
**Approvals**, and inspect findings/evidence/Coverage Matrix.

Backups: `./scripts/backup.sh backups` writes a Postgres custom dump + SHA-256.
Docker named volumes survive `compose down`; do not use `down -v` for routine
upgrades. Database migrations are forward-only and apply at boot.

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
| Human / semi-human / full-auto approval modes (scope still enforced) | ✅ |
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
| PDF report export + CVSS/VRT/CWE/remediation + SARIF | ✅ |
| Recording HTTP proxy for evidence | ⏳ deferred (direct capture is used now) |
| Worker egress sandbox / DNS-rebinding defense | ⏳ deferred |

Explicit non-goals for this phase: browser-extension capture, external
recon/ScopeSentry sync, noise governor/rate pacing, multi-tenant auth.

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
- **Reports:** Markdown, PDF and SARIF. Per-engagement and per-task exports are
  standalone (severity groups, evidence excerpts, exploration chain, CVSS/VRT/
  CWE/remediation context).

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

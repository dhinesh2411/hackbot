# Phase 6 acceptance — tools, scope UX, theme, browser, MCP

Date: 2026-12-05. Stack: Docker Desktop WSL2 (Hackbot + Postgres), host
Playwright bridge, host auth lab. Phase 6 is additive; the Phase 2 gate,
evidence writer, and opencode driver remain the enforcement path.

## 1. Tool registry + toolset

Migration 0010 seeds **42** definitions:

| Tier | Count | Default | Purpose |
|---|---:|---|---|
| 1 | 17 | enabled | tier-1 toolset (including Playwright Browser) |
| 2 | 19 | disabled | advanced/situational, per-engagement opt-in |
| 3 | 6 | disabled | registered placeholders only; not integrated in phase 6 |

Risk split as suggested by the operating team: **18 safe / 17 needs_approval /
7 destructive**. Tier-1 examples: httpx/katana/waymore/subjs/JSA/xnLinkFinder/
testssl = safe; ffuf/arjun/nuclei = needs_approval; dalfox/sqlmap/ghauri/TInjA/
commix/nomore403 = destructive; Playwright Browser = needs_approval.

The gate was probed with a real task session:

| Tool | Risk | Result |
|---|---|---|
| `hackbot_tool_httpx` | safe | 200 `auto_approved` (`risk_tier:safe`) |
| `hackbot_tool_ffuf` | needs_approval | 202 pending |
| `hackbot_tool_sqlmap` | destructive | 202 pending (human required) |
| `internal-echo_echo` (custom MCP) | needs_approval default | 202 pending |

The **Toolset** screen shows tier-1 grouped by category and tier-2/3 under
“advanced / situational”; tier-3 checkboxes are disabled with a note. The
engagement `PHASE6 - Browser Auth Lab`
(`3b499ae5-499e-43f0-b445-248434e60044`) was saved with **1 enabled tool
(Playwright Browser)**. New tasks snapshot the effective list in
`tasks.tool_ids`; the browser task had `tool_ids` length **1**. Running tasks
keep their snapshot.

Task creation now has **Manual approval / Full automatic** in one control with
one “Create scan” button. Full automatic still runs the hard scope gate; it only
skips the approval pause. Browser actions in the auto browser task completed
without approvals, while a browser navigate to the excluded
`http://127.0.0.1:18080/admin` returned **403 `scope_denied`**.

## 2. Scope / out-of-scope UX

The new structured ScopeEditor replaces JSON editing:

- row types domain, wildcard subdomain, IP, CIDR, URL path prefix;
- inline validation before save;
- one-pattern-per-line bulk paste (`!` prefix excludes; `domain:`, `wildcard:`,
  `ip:`, `cidr:`, `url:` accepted);
- live “N included · N excluded” summary and an empty-scope warning;
- excluded rows in a separate **Always blocked** section;
- ports/schemes fields; excludes always win in the compiled engine.

The lab engagement was created through the bulk-paste UI with:

```
127.0.0.1/32
!http://127.0.0.1:18080/admin
```

Summary: **1 included / 1 excluded**. Assets added/discovered: **7 total, 2 in
scope, 5 out of scope** (the `/admin` path and port 18081 are out; two
auto-discovered service records are out because the scheme is unknown under the
scheme restriction). The task-creation preview lists the in/out table before
start. Empty scope is **blocked** (default deny), both in the UI and by
`scope.Compile` at engagement/task creation — never allow-all.

URL path prefixes are compiled into the scope engine; a denied path beats an
allowed path. The browser navigate to `/admin` produced a server-side 403.

## 3. Theme

Light/dark is CSS-variable based with a persisted top-bar toggle (localStorage,
default dark). Verified computed colors:

| Surface | Dark | Light |
|---|---|---|
| Coverage graph wrap | `rgb(11, 16, 23)` | `rgb(238, 243, 249)` |
| Exploration graph wrap | `rgb(11, 16, 23)` | `rgb(238, 243, 249)` |
| Evidence JSON background | `rgb(8, 14, 21)` | `rgb(248, 250, 252)` |
| JSON key | `rgb(125, 211, 252)` | `rgb(3, 105, 161)` |

Screenshots: `/tmp/opencode/p6-coverage-{dark,light}.png`,
`/tmp/opencode/p6-exploration-{dark,light}.png`,
`/tmp/opencode/p6-evidence-{dark,light2}.png`,
`/tmp/opencode/p6-theme-light-engagements.png`. No page/console errors.

## 4. Playwright browser tool

The Playwright bridge runs on the host at `127.0.0.1:19120`; Docker reaches it
through `host.docker.internal:19120`. The worker tool `hackbot_browser` exposes
navigate, screenshot, get_dom_text, click, fill, wait_for, get_console_logs and
get_network_requests.

Browser task `ff7af220-7060-4b63-9d40-d0a42669e509` completed with one tool in
its snapshot. Tool calls show repeated `hackbot_browser` actions for
`navigate`, `get_dom_text`, `fill`, `click`, `screenshot`, and
`get_network_requests` (the tool also supports `wait_for`); the worker logged in
to the auth lab (`alice`/`secret`) and reached `/dashboard`.

The browser network capture contained the login **POST** (302) and page GETs.
The evidence API now accepts `source=browser` (migration 0011); a captured login
POST was stored as evidence `ae8ee18d-2611-49a2-b1c1-1dd6305153d6` and bound to
medium finding `69012b0a-5c87-4bfd-a442-9733926f03e9` (URL
`http://127.0.0.1:18080/login`). This is the same `evidence_id` path used by
Phase 2. A browser navigate to the excluded `/admin` path returned **403**.

For a browser-only toolset the session runner suppresses
`hackbot_http_request`/`hackbot_run_command` (browser + record/report remain);
this prevents a model from bypassing the browser selection with curl/shell while
keeping all actions gated. A custom MCP server disables that suppression.

## 5. Custom MCP servers

UI-added `ui-echo` (stdio `/usr/local/bin/hackbot-mcp-echo`) and API-added
`internal-echo` both passed **Test connection** with tools `echo, add`. Both
are allowed to `worker` only and default risk `needs_approval`; both were
disabled after the browser run so they do not clutter the browser toolset.
With a server enabled, `GET /api/tasks/{id}/opencode-config?role=worker` included
the `mcp` entry and worker `"*": "allow"`; the planner preview had no MCP entry.
A gate probe using `internal-echo_echo` was **202 pending** (default needs
approval), proving custom MCP calls use the same approval path.

The echo server is a stdio JSON-RPC test MCP server in `cmd/mcp-echo` and is
copied to `/usr/local/bin/hackbot-mcp-echo` in the image.

## 6. Verification

```
go test ./...                         # green
go test -race ./internal/httpapi/...  # green
go vet ./...; gofmt -l .              # clean
cd web && npx tsc --noEmit && npm run build  # green
```

Docker app health 200; browser bridge health 200; lab health 200; migrations
through 0011 applied.

## Assumptions / limits

- **Empty scope default:** block engagement/task creation (default deny); no
  allow-all path.
- **Tier-1 risk split:** implemented as suggested above. In manual mode safe
  tools auto-approve, needs_approval follows rules/human, destructive always
  requires a human. Full-automatic tasks skip approval pauses but still run the
  hard scope gate.
- Browser bridge is a host service (not packaged in the image); Docker uses
  `HACKBOT_BROWSER_URL=http://host.docker.internal:19120`. The host lab and
  bridge are local acceptance fixtures.
- Tier-3 rows are registered but disabled; no tier-3 integration.
- Local registry tools are command templates; missing binaries fail at
  execution. No marketplace/discovery UI.
- Custom MCP servers default to needs_approval until reclassified; both test
  servers are disabled after the run.
- The phase-5 demo/campaign data and test tasks remain in the Docker DB; no
  user engagement was deleted.
- No engine/scope/approval/evidence logic changes beyond the phase-6 tool
  registry, task approval mode, browser evidence source, and browser-only core
  suppression.

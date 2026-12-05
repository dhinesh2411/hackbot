# Hackbot UI

Phase 6 ships the full product console: a Next.js 15 static export embedded into
the Go binary and served at `/`. The shell is role-aware; the API remains the
enforcement point. There is no Next server, no second port, and no
`/ui` app; `/ui` redirects to `/` and the legacy `/ui/tasks/{id}` redirects to
`/tasks/detail?id=…`.

## Routes

| Route | Purpose |
|---|---|
| `/engagements` | engagement list/create, structured ScopeEditor + bulk paste + excludes, scope checker, report export |
| `/campaigns` | campaign list/create, 7-stage ATT&CK kill-chain timeline, incident timeline export |
| `/tasks` | scope/asset preview, Manual/Full automatic create, run list with budgets/profiles/quick actions |
| `/tasks/detail?id=` | live session tree, untrusted tool output, SSE, LLM config, exploration graph, report |
| `/findings` | table/filters, ATT&CK/detected/assigned columns, sanitized toggle, patch “my assigned” |
| `/findings/detail?id=` | role-aware fields, sanitized view, DFIR notes, blue detected, patch status/retest, evidence, chain |
| `/assets` | asset tree, React Flow coverage graph, per-task exploration graph |
| `/traffic` | captured evidence list + request/response drawer + gate replay |
| `/approvals` | pending queue, history filters, rule CRUD + test-before-save |
| `/agents` | resolved planner/worker/reporter models, fixed worker override/rotation |
| `/llm-profiles` | provider CRUD, write-only key, refresh models, connection test |
| `/logs` | level/search/task filters, SSE tail, scroll preservation |
| `/toolset` | per-engagement tool checklist; tier-1 grouped, tier-2/3 advanced; new-task snapshot |
| `/mcp-servers` | custom MCP CRUD, connection test, allowed roles/risk; worker-only merge |
| `/users` | admin user/role CRUD; DFIR read-only |
| `/audit` | admin/DFIR write-audit table (actor/role/method/path/resource/time) |

## Technology choices

- **Graphs:** `@xyflow/react` (React Flow) + `dagre` layered layout, loaded with
  `next/dynamic`/`ssr:false`. Used for both coverage (tested/untested, click for
  anchors) and per-task exploration (goal/intent/fact/hint/finding).
- **Reports:** Markdown-only for phase 3; per-engagement and per-task exports
  group by severity and include evidence excerpts and the exploration chain. PDF
  is deferred (`/api/tasks/{id}/report.pdf` returns 501).
- **State:** no Next API routes. `lib/api.ts` calls `/api` with the JWT from
  sessionStorage; SSE uses `?access_token=` and reconnects automatically without
  clearing buffers/scroll.
- **Design:** `app/globals.css`; every list/detail has loading, error and empty
  states.

## Build / serve

```bash
cd web
npm ci
npx tsc --noEmit      # strict types
npm run build         # static export -> web/out
```

`web/embed.go` embeds `all:out` — the `all:` prefix is required because Next puts
JS/CSS under `_next/*`, which plain `go:embed out` silently excludes. The Go SPA
handler serves exact files, then `<route>/index.html`, then `index.html`, but
never swallows `/api/*`.

`make build` runs this build before `go build`. A fresh checkout therefore needs
`make web` (or `make build`) before a plain `go build`/`go test`.

## Acceptance

The full UI walkthrough is recorded in
[../docs/ACCEPTANCE_PHASE3.md](../docs/ACCEPTANCE_PHASE3.md): engagement/scope →
assets → LLM profile → task → live SSE → human approval → finding/evidence →
coverage graph → Markdown report, plus traffic replay, rules, profile test/logs
and a retest verdict.

Phase 6 is recorded in
[../docs/ACCEPTANCE_PHASE6.md](../docs/ACCEPTANCE_PHASE6.md): toolset/risk gate,
scope editor + asset preview, light/dark coverage/exploration/evidence, browser
login/evidence/scope denial, custom MCP UI/test.

Phase 5 is recorded in [../docs/ACCEPTANCE_PHASE5.md](../docs/ACCEPTANCE_PHASE5.md):
role logins/nav (offense/dfir/blue/patch/admin), campaign kill chain (7 stages,
30 cards), blue sanitized finding, patch reopened finding, DFIR notes, Users/Audit
pages, and the standalone incident timeline export.

## Phase 4 UI additions

- `/health` — operator-only health: DB state, per-profile last success/error
  rate, per-task budget burn, active sessions, pending approvals, stalled count.
  Polls every 5 s.
- Task detail shows terminal `stalled`/error reasons, restart action, heartbeat
  age, `session.heartbeat` events and SSE resume.
- `useSSE` tracks `lastEventId` and reconnects with `last_event_id`; the task,
  approvals and log streams use server event IDs/replay.
- The Logs screen deduplicates by log `seq`, preserving scroll while the tail
  reconnects.


## Phase 6 UI additions

- **Theme:** top-bar ☀ Light / ☾ Dark, persisted in `localStorage`; all palette
  values are CSS variables. Coverage/exploration graphs, JSON/evidence, logs and
  the campaign timeline have dark/light variants.
- **ScopeEditor:** row types domain/wildcard/IP/CIDR/URL path prefix, inline
  validation, one-per-line bulk paste (`!` excludes), separate “Always blocked”
  section, ports/schemes, live counts and empty-scope warning. The task page
  shows the in/out asset preview before start.
- **Toolset:** grouped tier-1 checklist, collapsed tier-2/3 advanced section,
  tier-3 disabled, explicit save. The task create page shows the enabled count;
  tasks snapshot the list.
- **Task approval mode:** one Manual/Full automatic control + “Create scan”;
  full auto still displays the scope gate warning.
- **MCP Servers:** name/transport/connection JSON, allowed planner/worker/
  reporter roles, risk tier, enable, Test connection (tools/raw error), CRUD.
- **Playwright browser:** browser tool actions are surfaced by the plugin; the
  UI doesn’t add a separate browser console. Network evidence appears in
  Traffic/Findings as `source=browser` with normal evidence binding.
- **Agent role nav:** Toolset/MCP are visible to admin/offense/DFIR; DFIR is
  read-only.

## Phase 5 UI additions

- **Role-aware shell:** JWT `role` is cached with the token; nav sections are
  filtered per role and the top bar shows the signed-in role. The API still
  enforces every boundary.
- **Campaigns:** campaign list/create, objective/status, tasks/findings/nodes,
  7-stage horizontal kill chain (`recon` → `objective`), ATT&CK names from
  `/api/attack/techniques`, and a Markdown incident-timeline download.
- **Findings:** ATT&CK IDs, detected tri-state, assigned_to, incident notes;
  sanitized toggle (locked on for blue); patch role defaults to “my assigned”;
  finding detail exposes only the role’s writable fields and retest history.
- **Blue:** server-sanitized finding/evidence views; no replay; coverage graph
  and assets remain readable.
- **DFIR:** task/finding incident-note editors and incident timeline downloads;
  read-only nav everywhere else (LLM editor/agents/assets/users are read-only).
- **Users/Audit:** admin user/role management and the audit table; DFIR has
  read-only user/audit access.
- **Task detail:** campaign assignment, incident notes, incident timeline, and a
  read-only LLM editor for DFIR.

# Phase 8a acceptance — scope-gate bypasses

Date: 2026-12-06. Fix shipped alone; Phase 8b was not started.

## 1. Browser redirect/click escape

### Reproduced before the fix (live bridge, out-of-scope fixture)
- `navigate http://127.0.0.1:18082/redirect` → `ok=true`, final URL
  `http://127.0.0.1:18082/out`.
- `navigate .../click` then `click #escape` → `ok=true`, final URL
  `http://127.0.0.1:18082/out`.
- The bridge followed redirects/clicks without re-checking scope.

### Fix
- `browser-bridge/server.js` installs `context.route("**/*")`; every HTTP(S)
  request calls `POST /api/tasks/{id}/browser-scope`.
- The scope API checks the engagement scope, aborts on deny, and creates a
  `hackbot_browser_request` tool call (`scope_blocked`) + denied approval +
  `scope_violation` SSE event.
- The bridge fails closed (aborts) if the callback is missing/errors.
- After `navigate`, `click` or `fill`, the bridge re-checks `page.url()`; a
  blocked/out-of-scope final URL fails the action. The bridge returns `ok=false`
  when an action caused a new block.

### Verified after the fix
- Allowed login: `ok=true`, URL `http://127.0.0.1:18080/login`.
- Redirect `/escape` → 302 to `18082/out`: `ok=false`,
  `post-action scope blocked: ... port 18082 is not in allowed_ports`.
- Click `/escape-click` → link to `18082/out`: `ok=false`,
  `scope blocked: ... port 18082 is not in allowed_ports`.
- Task audit rows: four `hackbot_browser_request` / `scope_blocked` rows for
  target `http://127.0.0.1:18082/out` (visible in task/session UI).

## 2. run_command script-file bypass

### Reproduced before the fix (pre-8a binary, full-auto task)
`hackbot_run_command` with `{"command":"python3 poc.py"}` against a full-auto
task returned **HTTP 200 `auto_approved: true`** — the extractor found zero
targets and full-auto approved it.

### Fix chosen
Option **(b)** is shipped (network namespace/container egress allowlisting was
not feasible for this urgent release). A `hackbot_run_command` is opaque when:
- it has no extracted target; or
- it invokes an interpreter/script, uses shell metacharacters, pipes,
  redirections or substitutions (not a single simple command); or
- it directly invokes a script file extension.

At the time of Phase 8a, opaque commands were forced to `require_approval`
before the task full-auto, risk-tier or broad auto-approve branches. **Current
behavior (2.3.8):** Human/Semi-human keep this protection; Full auto bypasses
every approval branch, including opaque commands and deny rules, by design for
competition mode. The scope gate remains the hard boundary for parseable
network targets. Parsed simple commands with an in-scope target retain normal
behavior in every mode.

### Verified after the fix
- `python3 poc.py` → **HTTP 202 pending**, tool call `pending_approval`, not
  approved.
- `python3 poc.py http://127.0.0.1:18080/login` → **202 pending** (interpreter
  is opaque even with an in-scope-looking argument).
- `curl http://127.0.0.1:18080/login` → **200 auto_approved** (parsed simple
  command, target in scope).
- Existing full-auto and rule behavior for parsed commands is unchanged.

## 3. Regression / smoke

- `go test ./...` — green.
- `go test -race ./...` — green.
- `go vet ./...` — clean.
- `gofmt` — clean.
- `node --check browser-bridge/server.js` and plugin — clean.
- `npx tsc --noEmit`, `npm run build` — clean.
- `scripts/smoke.sh` — **SMOKE PASS (23 checks)**, covering in-scope
  auto-approve, out-of-scope 403, pending + human approval, and destructive
  shell deny.
- App/bridge/lab health: **200**.

## Residual (not 8b)

Option (b) is deliberately weaker than network containment: a parsed simple
command can still hide egress inside a program/option not visible to argv. The
opaque-command guard closes the reported script-file and unparseable-command
paths; true OS-level egress allowlisting remains a follow-up (option a) and was
not started here. Empty scope remains default-deny; tier-3 remains disabled.

## Files

- `browser-bridge/server.js`
- `internal/opencode/plugin/hackbot.js`
- `internal/httpapi/handlers_browser_scope.go`
- `internal/httpapi/handlers_gate.go`
- `internal/httpapi/gate_scope_test.go`
- `internal/httpapi/server.go`, `internal/httpapi/rbac.go`
- `docs/ACCEPTANCE_PHASE8A.md`, API/architecture/runbook/failure-mode notes

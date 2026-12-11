## 2.3.3 — 2026-12-11

- Removed third-party branding assets; restored the built-in Hackbot brand mark in the header, login card, and favicon.

## 2.3.2 — 2026-12-09

Budget zero semantics.

- **Zero budget now means unlimited**, not "use the server default". Omitted fields still use `HACKBOT_DEFAULT_TASK_BUDGET_TOKENS`/`_TURNS`; explicit `0` is persisted and the orchestrator enforces only positive budgets. Task create/update UI labels say "0 = unlimited".

## 2.3.1 — 2026-12-09

Approval modes + Coverage Matrix fixes.

- **Three approval modes**: `manual` (explicit rules/internal tools only), `semi` (safe tools auto; risky tools and opaque shell need a human) and `auto` (everything, including opaque `run_command` and destructive tools, auto-approves; scope gate still enforced). Existing `manual` tasks migrate to `semi`; task approval mode can be changed with `PATCH /api/tasks/{id}` and from the task detail UI. Migration 0023.
- **Coverage Matrix auto-updates**: every HTTP/browser evidence row creates the endpoint; findings mark their endpoint × vulnerability class × principal as `tested_vulnerable`; explicit `coverage: {vulnerability_class,result}` on evidence records clean/inconclusive tests from the HTTP tool. Findings now persist endpoint/method/path/param/class. The matrix includes the unauthenticated identity (NULL principal tests now count), refreshes every 5s, and has a principal filter.
- Worker prompts and `hackbot_http_request` accept `vulnerability_class` + `coverage_result=tested_clean|inconclusive`.
- Fixed NULL `principals.token_storage_key` scanning that could 500 principal lists.

## 2.3.0 — 2026-12-09

Phase 9 release: out-of-band callbacks, report-grade findings, HAR UI, and operational hardening.

- **OOB HTTP callback collector**: per-task tokens, public `/oob/{token}` capture (any method/sub-path), authenticated token/hit listing, hit→evidence conversion, task-detail card. HTTP only; DNS callbacks remain out of scope. Migration 0020.
- **Multipart/form-data** in `hackbot_http_request` (`multipart.fields` + base64 files, 5 MiB cap), with file size/sha256 recorded instead of raw bytes.
- **Browser iframes/frames**: `frame_selector` on click/fill/get_dom_text/wait_for/upload/screenshot, plus `list_frames`; Playwright CSS pierces open shadow DOM.
- **HAR/WebSocket viewer**: HAR evidence renders entries, request/response detail, and WebSocket frames instead of raw JSON.
- **Playwright UI smoke** (`browser-bridge/ui_smoke.mjs`) logs in through the form and checks 16 pages; wired into CI (Google Chrome channel).
- **Report-grade findings**: `cvss_vector`, `cvss_score` (0–10), `vrt`, `cwe`, `remediation` on create/update, report/PDF output, finding-detail editor, and **SARIF 2.1.0** export at `/api/tasks/{id}/report.sarif`. Migration 0022.
- **h1.db duplicate pre-check**: read-only SQLite search (`/api/h1/search`), worker tool `hackbot_h1_search`, automatic `possible_duplicates` in `hackbot_record_finding`, and a finding-detail search card. Optional Compose overlay mounts the host database.
- **Operations**: `/api/metrics` (Prometheus text), `scripts/backup.sh`, `scripts/browser-bridge.sh`, `make bridge/ui-smoke/backup`, full-SecLists overlay + fetch script, `.dockerignore` hardening, Compose healthcheck, CI image job with SBOM + Trivy SARIF.
- **Runtime fixes**: `init: true` reaps orphaned opencode process groups; boot reconciler repairs stale active tasks even when `finished_at` is set; Debian image installs arjun/commix/testssl (hexdump/procps/dnsutils); container tools verified.
- Worker `hackbot_list_findings` returns task finding UUIDs for reliable verification; migration 0019/0021 extend the internal auto-approve rule.

## 2.2.0 — 2026-12-09

Pointer release for the Phase 8c/8d/8e and P0 work.

- Report redaction for credentials, cookies, tokens and raw bearer values.
- `http_json` captures Set-Cookie; `http_form` sends Referer/Origin and supports meta CSRF; raw bearer tokens are normalized; login rate limit counts failures only.
- Reports include principal, endpoint, verification status/reason and fingerprint.
- Browser HAR and small screenshots are persisted as browser evidence.
- Skill importer follows symlinked directories inside the allowlist; task detail exposes matrix coverage alongside asset coverage.
- Docker runtime adds Python/sqlmap/whatweb/nikto and mounts nuclei templates.
- Docker runtime also bundles arjun, commix and testssl.sh (plus hexdump/procps/dig); Compose runs the service with `init: true` so the opencode process groups Hackbot kills are reaped instead of accumulating as `<defunct>` zombies over long runs.
- Docker Desktop WSL mounts fixed: host binds use `\\wsl.localhost` UNC sources (POSIX `/home/...` sources arrived as empty root-owned overlays); mutable opencode state (share DB/state/cache) moved to named volumes seeded by `scripts/bootstrap-opencode-volumes.sh`, so recreates keep opencode config, DB, skills and tools. Image also adds ffuf/gobuster and the pinned SecLists `common.txt` / `raft-small-words.txt` wordlists the tool defaults reference.
- Context-level WebSocket scope enforcement (popups included).
- Boot reconciler repairs any task left in an active status by a previous process, including stale rows that already had `finished_at` set (preserves the original timestamp).
- Per-call principals, browser per-principal contexts, 401-only retry policy.
- Server-side credential vault, browser/http_form/http_json/basic/bearer/cookie login, TOTP, encrypted sessions and login events.
- Skill catalog metadata/pagination, policy caps, glob include/exclude, auto-selection at task start and planner matrix context.
- Worker `hackbot_list_findings` returns task finding UUIDs/status/evidence IDs so verification does not depend on remembering the record response; migration 0019 extends the internal auto-approve rule.
- Compose service healthcheck on `/api/healthz` (Docker `health=healthy`).
- P0 source fixes and expanded security tests.

## 2.1.1 — 2026-12-06

Phase 8c release.

- Principal static headers and bearer localStorage auth, write-only at the API and encrypted at rest.
- Principal session redaction for human offense/DFIR; service/admin retain state access.
- Principal-aware findings, host-aware endpoint identity, NULL-principal endpoint-test dedupe.
- Worker finding endpoint/method/path/fingerprint/principal derivation and stronger duplicate merge.
- Worker-only gated endpoint import and verify tools; httpx/katana/nuclei JSONL auto-ingest.
- Safe 2-of-2 verifier: redirect containment, normalized/exact/status matching, cross-principal expectations, session lifecycle.
- Endpoint matrix host display and import controls; verification attempts table.
- Phase 8c DB/API test suite; extended smoke coverage.

## 2.1.0 — 2026-12-06

Phase 8b release.

- Principals and encrypted principal sessions; login/as worker tools; evidence
  principal tagging.
- Principal-targeted replay and inline response diff (status, length, body
  hash, similarity), with traffic-screen shell/CLI capture boundary.
- Endpoint inventory (httpx/nuclei JSON), endpoint tests and Coverage Matrix.
- Fingerprinted finding dedupe with contributions; 2-of-2 verifier.
- Verifier hardening: each attempt is a distinct fresh worker session and goes
  through the normal scope/approval gate using the evidence principal; pending
  approvals pause verification and do not count.
- Phase 9 backlog opened in `docs/PHASE9_BACKLOG.md`.

## 2.0.1 — 2026-12-06

Phase 8a security fix (shipped alone).

- Browser network-level scope enforcement: the Playwright bridge calls the
  scope API for every HTTP(S) request in the context (navigations, redirects,
  subresources, XHR/fetch, clicks) and aborts out-of-scope requests. Blocked
  requests create a `tool_call` + denied approval audit row and an SSE
  `scope_violation`. A post-action `page.url()` recheck additionally fails the
  action.
- Opaque `hackbot_run_command` calls can no longer auto-approve in full-auto:
  zero extracted targets, interpreter/script invocations, shell metacharacters
  and direct script files now require human approval. Parsed simple commands
  with an in-scope target retain the existing full-auto behavior.
- Browser bridge fails closed if its scope callback is unavailable or returns
  an error.

## 2.0.0 — 2026-12-06

Phase 7 release.

- UI stability: stale-while-revalidate data fetching, SSE-primary live updates,
  polling only while disconnected, stable stream row keys.
- Task chat with persisted per-task history, live context, and operator steering
  into the planner wake-up.
- Read/draft-only AI helper with role-scoped API context, summary-only findings,
  tool-less opencode session and deterministic fallback; no auto-save.
- Skills CRUD/import/AI draft, per-task-role attachment, and exact session debug
  showing the system prompt, tool list, skills and model.
- Custom agent definitions and AI-assisted MCP configuration drafts; explicit
  save required.
- Coverage-based completion percentage with raw tested/total counts and a
  visible denominator-growth note.
- Adaptive budgets and coverage-driven continuation; default 4,000,000 tokens /
  1,000 turns, hard 20,000,000 / 5,000, session 2h, planner 1h, 200 rounds as a
  safety backstop; mid-run budget raises.
- Full Phase 7 acceptance record in `docs/ACCEPTANCE_PHASE7.md`.

## Earlier phases

See `docs/ACCEPTANCE_PHASE2.md` through `docs/ACCEPTANCE_PHASE6.md`.

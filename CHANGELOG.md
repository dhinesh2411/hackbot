## 2.3.16 — 2026-12-16

Interim and partial-coverage reports.

- Reports can be exported at any time, including while a task is running.
- Task status, asset coverage, coverage-matrix tested percentage and finding
  count are included as report status detail.
- The report automatically labels itself:
  - **INTERIM REPORT** — scan in progress (queued/planning/running/paused/awaiting approval)
  - **PARTIAL COVERAGE REPORT** — stopped/cancelled/failed task or incomplete coverage
  - **FINAL REPORT** — completed task with full coverage
- The status banner and progress detail appear on the cover, executive summary
  and HTML print/PDF output. No extra flag is required.

## 2.3.15 — 2026-12-15

TCS findings report, screenshot annotations, fix verification and learning memory.

- **TCS-style HTML findings report**: cover page, confidentiality statement,
  disclaimer, contact information, assessment overview, scope, severity
  ratings, executive summary, vulnerability report card and technical findings.
  TCS logo is embedded and shown on the cover, section headings and footer.
  Export path: open `report.html?print=1` → browser **Print / Save as PDF**.
  Endpoints: `/api/tasks/{id}/report.html`, `/api/engagements/{id}/report.html`,
  `/api/findings/{id}/report.html`.
- **Finding sections** include title, URL/endpoint, method, CVSS score/vector,
  CWE/VRT, ATT&CK references, description, impact, annotated screenshot,
  human-readable steps to reproduce, a generated curl command, evidence
  SHA-256, verification status and remediation (with class-based defaults).
- **Screenshot annotations**: migration 0030 adds `evidence.annotations`.
  The Evidence viewer displays Playwright screenshot evidence and lets
  offense/admin draw labeled boxes on it; annotations are saved and rendered
  into the HTML/PDF report.
- **Human PoC tab**: `GET /api/findings/{id}/poc` returns steps, curl, impact,
  remediation and verification; the finding detail page shows the human steps
  with raw JSON behind a disclosure.
- **One-click fix verification**: the retest action now performs both a normal
  replay and fix-bypass variants. New verdict `bypass_found` (migration 0030)
  reopens the finding; `fixed` marks it `verified_fixed`.
- **Engagement learning memory**: migration 0031 adds `engagement_memories`.
  Findings and fix-verification results automatically leave compact lessons;
  operators can add manual notes; the planner receives recent memories in
  later tasks in the same engagement.

## 2.3.14 — 2026-12-13

Verifier transport and status improvements.

- **HTTPS raw replay**: malformed traversal/evidence URLs now work over TLS,
  not just plain HTTP.
- **mTLS/client certificates**: `HACKBOT_VERIFIER_TLS_CERT`,
  `HACKBOT_VERIFIER_TLS_KEY` and `HACKBOT_VERIFIER_TLS_CA` let the verifier
  reproduce evidence against mTLS targets and private CAs.
  `HACKBOT_VERIFIER_TLS_INSECURE=1` is available for lab-only self-signed
  certificates.
- **Multipart and binary replay**: small multipart files are stored as
  base64 in evidence and reconstructed with a fresh boundary; binary request
  bodies use `body_b64` on `hackbot_http_request` and replay exactly. Files
  above the evidence cap are reported as non-replayable instead of being sent
  empty.
- **Verification status**: a successful 2-of-2 verification now sets the
  finding status to `verified` (when it was `unverified`), and the UI shows a
  green **2-of-2 verified** badge in the finding list and detail.
- New tests cover HTTPS raw fallback, mTLS client certificates, multipart,
  binary bodies and the verified status transition.

## 2.3.13 — 2026-12-13

Parallel-worker constraint fix.

- Migration 0029 raises the `tasks.max_workers` database CHECK from 8 to 32,
  matching the API/UI validation. The live coverage-speed test exposed the
  drift: the API accepted 16 but PostgreSQL rejected it with
  `tasks_max_workers_check`.
- No behavior change for existing tasks; the default remains 8 in the UI and
  `max_workers` remains optional.

## 2.3.12 — 2026-12-13

Faster coverage for short event windows.

- **Coverage profiles** on engagements: `quick` (6 classes), `standard`
  (12 classes, default) and `deep` (all 20). The profile controls the matrix
  denominator and UI columns; findings/evidence may still use any canonical
  class. Existing engagements default to `standard`.
- **Fast triage**: `POST /api/engagements/{id}/coverage/triage` marks clearly
  non-applicable cells (state-changing classes on GET/HEAD; parameter-dependent
  classes on parameterless endpoints) as `inconclusive` in one bulk transaction.
  It never claims clean and never overwrites a real test. Triage runs
  automatically on task start and is available as a button on the Coverage
  Matrix page.
- **More parallel work**: planner intents per round default 12 (was 3), task
  `max_workers` accepts 1–32 (UI default 8, was 2). Each worker is a separate
  opencode session; 8–16 is the practical range on a 32 GB host.
- Migration 0028 adds `engagements.coverage_profile`.
- Tests for profiles, quick/standard/deep totals, triage idempotence and bulk
  insertion.

## 2.3.11 — 2026-12-12

Verifier fixes from the Apache httpd web-to-root run.

- The verifier now falls back to a raw HTTP/1.1 writer when `net/url` rejects an
  evidence URL containing deliberately malformed escapes (for example the
  double-encoded traversal path used by CVE-2021-41773). It sends the exact
  request target instead of failing with `invalid URL escape`.
- String request bodies are reproduced byte-for-byte instead of being
  JSON-quoted; structured bodies remain JSON encoded.
- Baseline normalization now uses the recorded **response** content type (with
  request content-type as fallback) instead of always using the request
  content-type, so normalized 2-of-2 comparison matches on form POST evidence.
- New tests cover both the raw fallback and exact string-body reproduction.

## 2.3.10 — 2026-12-12

Web-to-root live-run fixes.

- Coverage Matrix now accepts the classes the live Tomcat run needed:
  `path_traversal`, `arbitrary_file_write`, `file_upload`, `command_injection`,
  `information_disclosure`, `XXE`, `CSRF`, `open_redirect`, `SSTI`, `NoSQLi`,
  `LDAP_injection` and `race_condition`, plus aliases such as `lfi`, `traversal`,
  `path-traversal`, `arbitrary-file-write`, `rce`, `cmdi`, `ssti` and `xxe`.
  The HTTP and store layers now share `model.VulnerabilityClasses` so the matrix
  totals and the accepted list cannot drift.
- Worker prompt: verify high/critical findings with `hackbot_verify_finding`
  **before** removing the shell/upload/config artifact; use unique random names
  for PUT/write/upload/DELETE tests; never overwrite or delete files the worker
  did not create; restore accidental overwrites from evidence; record one
  canonical finding per root cause instead of near-duplicates.
- Planner prompt: operator steering that says STOP / objective complete /
  do not submit more intents is authoritative; submit an empty list immediately.
- `hackbot_record_finding` now returns a `next_step` for high/critical findings
  pointing at the verifier, and the HTTP/verify tool descriptions document the
  accepted coverage classes and the verify-before-cleanup order.

## 2.3.9 — 2026-12-12

Red-team activation guidance.

- The approved/active validation error now names exactly what is missing
  (`authorization_ref`, `phases`) and points to the fix instead of repeating the
  generic rule.
- The Red Team detail UI disables Save/Save & activate while approved/active
  requirements are missing, shows inline field hints, and adds an **Autofill
  requirements** action that generates a competition authorization reference
  (`COMP-<date>-<activity>`) and a target-aware 7-phase plan.
- Client-side pre-check prevents the round-trip for the common empty-auth/empty-
  plan case. Full-auto task start still auto-activates with generated defaults.

## 2.3.8 — 2026-12-12

Red Team Arsenal, operation templates and three explicit execution modes.

- **Red Team Arsenal** (`/red-team/arsenal`) — searchable catalog of 1,000+
  tools and references generated from JoasASantos/Awesome-Red-Team-Operations,
  plus AdStrike, Giskard OSS, PyRIT, RedteamAgent and the Awesome list itself.
  Filter by category, kill-chain phase, type and adapter; native entries can be
  enabled in the engagement toolset with one click.
- **Authorized playbooks** — `GET /api/red-team/arsenal/{slug}/playbook.md`
  renders a target-aware runbook (scope, ROE, pre-flight, least-invasive steps,
  evidence/reporting and stop conditions) without executing anything.
- **Operation templates** — `GET /api/red-team/templates` exposes web-blackbox,
  AD attack-path, AI/LLM/agentic, ransomware affiliate, espionage/APT and
  insider templates. `POST /api/red-team-activities/plan` accepts `template`
  and returns phase goals, ATT&CK IDs and recommended arsenal slugs.
- Phase plans now carry `tool_slugs`; the activity report includes the arsenal
  appendix. Unknown slugs are rejected.
- `GET /api/red-team-activities/{id}/runbook.md` renders an end-to-end operation
  runbook (scope/ROE, execution gate, per-phase checklist, native invocation,
  evidence/reporting and stop conditions). The Red Team detail page downloads
  both report and runbook.
- **Three explicit modes** — Human (`manual`), Semi-human (`semi`) and Full
  auto (`auto`). Aliases (`human`, `semi-human`, `full-auto`, …) are normalized
  on create/update. Full auto **never prompts**: it also bypasses explicit
  deny rules (scope is still enforced) and auto-activates a linked
  draft/approved/paused red-team activity, filling a system authorization
  reference and a default phase plan when missing.
- Red Team page surfaces the three modes and operation-template selector;
  task create/detail and the operator portal use the same labels.
- Migration 0027 extends the seeded internal-tool auto-approval rule to both
  read-only arsenal tools, so Human/Semi-human sessions do not prompt for them.
- Worker agents get read-only `hackbot_redteam_arsenal` (search) and
  `hackbot_redteam_playbook` (authorized runbook for a slug) tools, and the
  activity prompt tells them to use the phase tool slugs. Both are internal and
  never executable against a target.

## 2.3.7 — 2026-12-12

Red Team Mode operator portal.

- Single-click **Enter Red Team Mode** with an animated transition into a
  full-screen operator portal (`/red-team/ops`).
- Portal aggregates the current engagement scan context: scope/ROE, active
  activity/phases, assets, endpoints, coverage, tasks, findings and pending
  approvals, with quick links back to the gated console.
- Added the external red-team tooling integration plan for AdStrike, Giskard,
  PyRIT, RedteamAgent and Awesome-Red-Team-Operations in
  `docs/RED_TEAM_TOOLING.md`; adapters are proposed behind scope/approval gates,
  not vendored or auto-executed.

## 2.3.6 — 2026-12-12

Red-team activities with human activation.

- New engagement-scoped `red_team_activities`: objective, adversary profile, ROE, authorization reference, phase/TTP plan, status and linked tasks. Migration 0026.
- `POST /api/red-team-activities/plan` drafts a target-aware phase/ATT&CK plan; the operator reviews and saves.
- Activation gate: `approved`/`active` requires an authorization reference and at least one phase; linked tasks cannot start unless the activity is **active**. Scope and approval rules remain enforced.
- Orchestrator injects the activity objective, ROE and phase/ATT&CK plan into every session prompt and asks findings/nodes to be tagged with the executed technique.
- New Red Team page: create drafts, edit ROE/phases, AI plan, activate, linked tasks, Markdown report. Task creation can link an activity; task detail links back.
- RBAC: offense writes; DFIR can read activities/reports.

## 2.3.5 — 2026-12-12

Target-aware Agent Builder with human approval.

- **Agent Builder context** now includes engagement scope, assets, endpoints and detected technologies, coverage-matrix counts, principals, findings, tasks, tools, skills and existing agents.
- The deterministic fallback and the read-only helper draft an agent tailored to those signals; the AI prompt is instructed to use only known tool/skill IDs.
- **Human-in-the-loop UI**: draft → edit → refine with feedback → save. Nothing is active until saved.
- **Apply to task**: `GET/PUT /api/tasks/{id}/agents` attaches a saved agent to planner/worker/reporter; migration 0025.
- The orchestrator appends the custom agent prompt, intersects its tool subset with the task snapshot, and adds its skills at session start. Task approval mode/scope still govern every action.
- Saved agents are validated: unknown tool/skill/profile IDs are rejected.

## 2.3.4 — 2026-12-12

More bug-bounty registry tools.

- Added opt-in tool definitions: `naabu` (ports), `tlsx` (TLS/SAN), `subzy` (takeover), `crlfuzz`, `urlfinder`, `shortscan`, `cdncheck`, `grpcurl`. Migration 0024.
- Added `scripts/install-go-tools.sh` / `make tools` for the Go-based registry tools; Docker mounts `~/go/bin` at `/opt/hackbot-tools`.
- README prerequisites/install updated with the new tool list.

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

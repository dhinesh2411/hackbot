# Phase 9 backlog

Status after 2.3.0. Items marked done are in the release; the rest remain
deferred.

## Done

- Endpoint inventory and coverage matrix (httpx/nuclei import, host-aware rows).
- Verifier attempts visible on finding detail; 2-of-2 gated verification.
- Skill catalog metadata/pagination, tags, policy, glob include/exclude.
- Task-start skill auto-selection with per-role snapshots and planner matrix context.
- Principal credential vault, browser/http_form/http_json/basic/bearer/cookie login, TOTP, encrypted sessions and login events.
- Per-call `principal_id` for HTTP, browser per-principal contexts, 401-only idempotent retry, cookie rotation.
- Report redaction, principal/endpoint/verification context, and PDF export.
- HAR/small-screenshot browser evidence; context-level WebSocket scope.
- Runtime image bundles arjun, commix and testssl.sh (plus hexdump/procps/dig); Compose `init: true` reaps killed opencode process groups.
- OOB HTTP callback collector (tokens, public capture, evidence, task-detail card); DNS callbacks deferred.
- Multipart/form-data uploads in `hackbot_http_request` (5 MiB cap, file metadata only).
- Browser `frame_selector` for iframes and `list_frames`; open shadow DOM works via Playwright selectors.
- HAR/WebSocket viewer on HAR evidence (entries, request/response detail, WS frames).
- Report fields CVSS vector/score, VRT, CWE, remediation; SARIF 2.1.0 export; PDF/Markdown output.
- h1.db read-only search, worker tool, automatic `possible_duplicates`, finding-detail card, optional Compose overlay.
- Prometheus `/api/metrics`, DB backup script, browser-bridge lifecycle script, full-SecLists opt-in overlay.
- Automated Playwright UI smoke (16 pages + task detail) and CI `image` job (SPDX SBOM + Trivy SARIF).
- Three approval modes (manual/semi/auto) with editable task mode; full auto bypasses the opaque run_command prompt while scope stays enforced.
- Target-aware Agent Builder: engagement context → draft → human refine/edit → save → attach to a task role; orchestrator applies prompt/tool subset/skills.
- Red-team activities: ROE/authorization, target-aware phase/TTP plan, human activation gate, linked tasks, ATT&CK-tagged session prompts and report.
- Red Team Mode operator portal: one-click animated launch, current scan context, activity/ROE/phases, findings/approvals and quick actions.
- Red Team Arsenal: 1,000+ entry catalog from Awesome-Red-Team-Operations, facets/search, native tool enable, authorized playbooks, operation templates and activity runbooks; activity plans carry recommended tool slugs; workers can query the arsenal/playbook read-only.
- Three explicit execution modes: Human, Semi-human and Full auto (no prompts, deny rules bypassed, linked activity auto-activated, scope still enforced).
- External red-team adapters (AdStrike/Giskard/PyRIT/RedteamAgent/Awesome list): catalog/playbooks/templates implemented; executable adapters remain opt-in and isolated.
- Web-to-root lab validation (Tomcat CVE-2017-12615): full-auto exploit → root evidence → 2-of-2 verification → cleanup; coverage classes expanded and shared between HTTP/store; verification-before-cleanup and unique write paths added to worker guidance. See `docs/WEB_TO_ROOT_TEST.md`.
- Second lab (Apache httpd CVE-2021-41773 → daemon shell → SUID find → root): verifier raw HTTP fallback for malformed traversal URLs, exact string body replay, and response content-type baseline. See `docs/WEB_TO_ROOT_TEST.md`.
- Short-window coverage speed: engagement profiles quick/standard/deep, bulk triage of non-applicable cells on task start, planner intents 12/round and up to 32 parallel workers. See `docs/COVERAGE_SPEED.md`.
- BEH-65 retest configuration: full and compact skills imported; saved BEH-65 Retester worker agent uses the compact index + JSON/CSV request data. See `docs/BEH_65_RETEST.md`.
- Verifier transport: HTTPS raw replay, mTLS client certs/private CA, multipart and binary body replay, and finding status `verified` on 2-of-2. See `docs/VERIFIER.md`.
- TCS findings report: HTML/PDF report with TCS logo, annotated screenshots, human PoC steps/curl, remediation, one-click fix-bypass + retest verification, and engagement learning memory. See `docs/REPORTING.md`.
- Coverage Matrix auto-updates from evidence/findings and explicit clean-test coverage; persisted finding endpoint identity; unauthenticated identity; 5s refresh + principal filter.

## Deferred

- DNS OOB callbacks (current collector is HTTP-only).
- CVSS 4.0 score **calculation** from a vector (fields/UI/SARIF accept a supplied score).
- Shell/CLI traffic capture remains explicitly out of scope; HAR covers browser traffic.
- Full SecLists baked into the default image (opt-in overlay only).
- Feedback-loop mutation/evaluation harness (PortSwigger labs / pinned OSS).
- Nested/deep iframe helpers beyond one `frame_selector` level.
- Image signing/publishing (CI builds + SBOM/Trivy only; no push).

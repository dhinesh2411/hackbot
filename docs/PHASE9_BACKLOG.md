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
- Coverage Matrix auto-updates from evidence/findings and explicit clean-test coverage; persisted finding endpoint identity; unauthenticated identity; 5s refresh + principal filter.

## Deferred

- DNS OOB callbacks (current collector is HTTP-only).
- CVSS 4.0 score **calculation** from a vector (fields/UI/SARIF accept a supplied score).
- Shell/CLI traffic capture remains explicitly out of scope; HAR covers browser traffic.
- Full SecLists baked into the default image (opt-in overlay only).
- Feedback-loop mutation/evaluation harness (PortSwigger labs / pinned OSS).
- Nested/deep iframe helpers beyond one `frame_selector` level.
- Image signing/publishing (CI builds + SBOM/Trivy only; no push).

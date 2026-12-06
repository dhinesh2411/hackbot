# Phase 8b Steps 3–4 acceptance

Date: 2026-12-06.

## Step 3 delivered
- `endpoints` + `endpoint_tests` migration, unique `(engagement_id, method, path)`.
- JSON import API for httpx and nuclei (native JSON records; not raw stdout).
- Endpoint coverage-matrix API and new Coverage Matrix tab (matrix rows × v1
  vulnerability classes, principal data, summary counts).
- Endpoint tests across principals/classes with evidence IDs.

Live:
- httpx JSON accepted 1 endpoint; nuclei JSON accepted the same deduplicated
  endpoint.
- Three endpoint_tests rows across regular_user/admin and IDOR/XSS.
- Matrix returned 1 endpoint, 3 tests, 8 classes.

## Step 4 delivered
- Finding fingerprint unique index on `(host, method, path, param, class)`.
- Duplicate finding creation merges into the existing row and adds a
  `finding_contributions` reference.
- `POST /api/findings/{id}/verify` runs two independent reproductions (2-of-2),
  stores attempts/status/reason; eligible only on consistency; human status
  change remains separate.
- Failed reproduction is stored as `failed` with attempts/reason.

Live:
- Duplicate finding creation returned the same finding ID (HTTP 200 on second).
- Contributions endpoint lists merged contributions.
- Verifier returned `eligible` with two matching 200/hash attempts for the
  reproductions; an unreachable target returns `failed` with reasoning.

## Gaps / not shipped as complete
- Only httpx and nuclei adapters are implemented; katana/OpenAPI/GraphQL/JS
  adapters remain to be added.
- HAR/WebSocket capture is bridge-side; no dedicated traffic table/UI yet.
- Verifier UI is not yet showing verification_attempts inline (API only).
- Verifier currently performs direct reproductions rather than the planned
  fresh gated verifier session; this must be hardened before release.
- Step 3/4 are live/dev only, uncommitted and not part of v2.0.1.

## Closeout hardening — verifier isolation (2026-12-06)

### What changed and why
The initial Step 4 verifier performed direct in-process HTTP reproductions.
That was a release blocker: it bypassed the scope/approval gate and did not
provide auditable per-attempt sessions. This was caught during closeout and
the verifier was reworked before release.

### Hardened behavior
- Each of the two reproductions creates its own fresh worker session
  (`sessions.agent_role=worker`, distinct UUID) and starts it.
- Each attempt submits `hackbot_http_request` through the normal
  `/api/tasks/{id}/tool-calls` gate with the service identity, so the existing
  scope, rule, risk-tier and full-auto/manual approval rules apply.
- The recorded evidence principal is loaded and its encrypted cookies/headers
  are applied before the gated request; no ambient active principal is used.
- The attempt record stores `session_id`, `tool_call_id`, `decision`
  (`auto_approved`/`pending_approval`/`denied`/gate error), status, body hash,
  latency and the verifier evidence ID.
- A pending approval returns verification status `unverified` and does **not**
  count toward 2-of-2. A denied attempt likewise does not count.
- Evidence is written with the original principal context.

### Re-run acceptance
- Eligible scenario: two attempts, distinct session IDs
  `444dc3bd-427d-4a0d-a1ea-798f00ab6fd7` and
  `30362eb4-b8f6-4d22-b8bf-6b9047f6354d`, both `auto_approved`, both 200 with
  identical body SHA-256; verdict `eligible`, reason
  `2-of-2 consistent reproductions`. Each attempt has its own evidence ID.
- Unreachable evidence: verdict `failed`, two attempts with denied gate
  decisions; reasoning preserved in `verification_attempts`.
- Manual approval scenario: a POST reproduction on a manual task paused at
  `pending_approval` with approval ID, verdict `unverified`, reason
  `verification paused: reproduction requires human approval`; only one
  attempt was counted and 2-of-2 was not declared.

The earlier duplicate-fingerprint merge result was unchanged: second identical
finding returned the existing row and contributions list showed both entries.

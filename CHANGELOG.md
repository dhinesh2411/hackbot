## 2.2.0 — 2026-12-09

Pointer release for the Phase 8c/8d/8e and P0 work.

- Report redaction for credentials, cookies, tokens and raw bearer values.
- `http_json` captures Set-Cookie; `http_form` sends Referer/Origin and supports meta CSRF; raw bearer tokens are normalized; login rate limit counts failures only.
- Reports include principal, endpoint, verification status/reason and fingerprint.
- Browser HAR and small screenshots are persisted as browser evidence.
- Skill importer follows symlinked directories inside the allowlist; task detail exposes matrix coverage alongside asset coverage.
- Docker runtime adds Python/sqlmap/whatweb/nikto and mounts nuclei templates.
- Docker Desktop WSL mounts fixed: host binds use `\\wsl.localhost` UNC sources (POSIX `/home/...` sources arrived as empty root-owned overlays); mutable opencode state (share DB/state/cache) moved to named volumes seeded by `scripts/bootstrap-opencode-volumes.sh`, so recreates keep opencode config, DB, skills and tools. Image also adds ffuf/gobuster and the pinned SecLists `common.txt` / `raft-small-words.txt` wordlists the tool defaults reference.
- Context-level WebSocket scope enforcement (popups included).
- Per-call principals, browser per-principal contexts, 401-only retry policy.
- Server-side credential vault, browser/http_form/http_json/basic/bearer/cookie login, TOTP, encrypted sessions and login events.
- Skill catalog metadata/pagination, policy caps, glob include/exclude, auto-selection at task start and planner matrix context.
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

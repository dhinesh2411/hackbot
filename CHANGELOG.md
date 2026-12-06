# Changelog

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

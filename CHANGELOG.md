# Changelog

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

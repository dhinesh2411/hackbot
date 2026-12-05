# Timed rehearsal — phase 4

Date: 2026-12-05. Target: a fresh local Northwind-like lab at
`http://127.0.0.1:19090` (GET `/api/users` returns a small user list; GET `/`
returns a build banner). This is lab data, not competition data.

## Setup

- Engagement: `REHEARSAL - Northwind lab` (`2f1a1a3b-9016-40fd-ad6b-9da04610cf95`).
- Scope: `127.0.0.1/32`, port 19090, `http` only.
- Assets: IP + `/api/users` endpoint.
- Profile: native `opencode-go/deepseek-v4.1-flash` (explicit test profile; no
  default is seeded).
- Task: `a80d82ed-fcd5-4d5d-b711-21fc85c24da2`, get the user list and record one
  high finding with evidence; stop.
- Budget: 100,000 tokens / 20 turns, 1 worker, max 2 planner rounds.

## Wall clock

| Milestone | Time |
|---|---|
| Engagement/scope/assets/profile/task creation | **0.16 s** (API; UI equivalent was already proven in phase 3) |
| Task start → first finding | **24.15 s** |
| Task start → completed | **38.22 s** |
| Report export (engagement Markdown) | 3,101 bytes, included the finding, evidence and chain |

Usage: 6,228 tokens / 5 turns / 3 sessions. One high finding
(`Timed rehearsal user list exposed`, evidence `228b6652…`). Task `completed`.

## Budget sanity check

- The quick task used ~6.2k tokens and 5 turns; the phase-3 acceptance task used
  13.6k tokens and 9 turns. The UI default of **200k tokens / 40 turns** is a
  comfortable ceiling for several rounds and leaves room for a slow target.
- The rehearsal deliberately used 100k/20 and still had >16× token and 4× turn
  headroom. Do not lower defaults to the rehearsal's actual usage: model/planner
  variability and approvals can multiply turns.
- For a 6-hour window, create tasks per target/hypothesis and watch **Health →
  burn tokens/min**; pause/stop tasks that consume without facts. The task-level
  budgets are ceilings, not targets.
- This rehearsal was GET-only, so it did **not** include human approval latency.
  Phase 3 measured approval UI flow separately; add 1–3 min per expected gated
  write in the live plan.

## Report

`/tmp/opencode/p4-rehearsal-report.md` (3,101 bytes) was fetched from
`GET /api/engagements/{id}/report.md` and contains the finding, evidence request
and exploration chain.

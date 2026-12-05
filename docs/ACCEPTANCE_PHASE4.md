# Phase 4 acceptance — hardening, resilience, demo readiness

Date: 2026-12-05. Stack: Go binary with embedded Next.js UI, Postgres 16
(embedded binaries for the test host), opencode 2.1.2 for the timed rehearsal.
The failure-mode matrix is in [FAILURE_MODES.md](FAILURE_MODES.md); the operator
procedure is in [RUNBOOK.md](RUNBOOK.md); timing is in [REHEARSAL.md](REHEARSAL.md).

## 1. Dependency failure modes

Audited before coding in [FAILURE_MODES.md](FAILURE_MODES.md): opencode
hang/crash, LLM 429/auth/quota, all profiles exhausted, Postgres drop during
writes, SSE reconnect/slow client, approval expiry, replay/retest, evidence
capture, UI loading. The concrete gaps found were: the driver read but never
applied `SessionSpec.Timeout`; the planner had no failover and the worker
rotation path abandoned the chain after one profile; no task terminal state for
"all profiles failed"; no event IDs/replay for SSE; and no per-profile
last-success/error view.

## 2. Kill / exhaust probes (all passed)

### opencode killed mid-task

Fake opencode produced a planner intent then a worker `sleep 30`. While running
(worker PID + `sleep` child visible), `POST /api/tasks/{id}/stop` returned 202.
Result: both processes gone, task `cancelled`, worker session `cancelled`
(`context canceled`). Bounded by the driver's process-group kill
(`Setpgid` + SIGKILL to `-pid` + `WaitDelay`).

### Postgres killed mid-worker

A worker (fake `sleep-report`) was mid-session; Postgres was stopped `-m
immediate` for ~2 s and restarted. The task **completed** with a worker session
and recorded usage (1,065 tokens / 3 turns); the task row/sessions/usage survived.
A separate gate request was issued while Postgres was down; the store retry
waited through the restart and returned `auto_approved` with
`tool_call_id=d35a6f0e-…`; `GET /api/tool-calls/d35a6f0e-…` showed
`approved=true`. No in-flight tool-call row was lost. Startup also reconciles
tasks/sessions left active by a crash (`ReconcileOrphanRuns`).

### LLM rate-limit exhaustion

Fake worker profile `fake/fail` returned `429 rate limit`; profile `fake/ok`
succeeded. Failover task `16a25f58-…` completed. Sessions:
`worker failed fake/fail: 429...` then `worker completed fake/ok`. Exhaustion task
`a54a7e76-…` (only `fake/fail`) reached **`stalled`** with:
`no available LLM profile for worker: opencode exited 1: 429 rate limit: fake provider quota exhausted`.
Health showed the profile's recent failure count/error rate and last error.

### SSE resume

Two raw SSE connections to a running task: first received events through
`id=56`; reconnect with `last_event_id=56` returned IDs `57,58,59,60` only and
included `session.heartbeat`. The UI tracks `MessageEvent.lastEventId` and sends
`last_event_id` on reconnects; the broker keeps a 2,000-event ring and the log
ring keeps sequence IDs too. No duplicate/missing buffered events.

### Heartbeat / graceful degradation

Running sessions publish `session.heartbeat` every 10 s even without a tool call;
the task detail shows the heartbeat age and the live event list advances. The
operator Health page auto-refreshes every 5 s with per-profile last success/error
rate, per-task token burn/min and turns/hr, active session count, approval depth
and stalled-task count. A slow/rate-limited target no longer looks frozen.

### All profiles unavailable

A task with invalid native model refs reached `stalled` immediately with a
human-readable reason; the same path handles all-profile 429s and disabled/
undecryptable profiles. Tasks can be restarted after fixing the chain.

## 3. Demo seed

`scripts/seed_demo.sh` (psql when present; Go/pgx fallback otherwise) creates or
refreshes `DEMO - Northwind Portal`:

- 5 assets across domain/subdomain/service/endpoint (two endpoint leaves);
- completed task + 9 exploration nodes and spawns/yields/proves edges;
- 3 findings (high/medium/low) with three evidence rows and PoCs;
- 3 approval history rows and 3 approval rules;
- demo LLM profile and 3 sessions, usage totals 8,421 tokens / 7 turns;
- engagement prefix `DEMO -` and a clear warning in the script/README.

Clean-database UI walkthrough (screenshots under `/tmp/opencode/p4-*.png`):
Engagements, Tasks, Task detail/session tree/exploration/LLM config, Findings list
and high-finding detail with chain/evidence, Assets tree + coverage graph
(2 tested / 5 assets) + per-task exploration, Traffic list/drawer, Approvals
history + rules, Agents, LLM Profiles, Logs (empty state, correctly labelled),
Health (DB OK, profile, burn) and the Markdown report (4,985 bytes; 3 findings,
evidence, chain). The seed is data for demos only; never present it as live
competition evidence.

## 4. Security/hygiene pass

- **API keys:** integration test asserts the create response, list endpoint and
  detail endpoint never contain `api_key`, `api_key_encrypted` or the raw key;
  only `api_key_last4`/`has_api_key` are exposed. `go test ./...` green.
- **Scope bypass:** adversarial unit cases include percent-encoded hosts,
  `user@host` tricks, fragment/path lookalikes, decimal/hex/127.1 loopback,
  IPv4-mapped IPv6 and trailing dots. The plugin uses `redirect: "manual"`; the
  Go replay executor also does not follow redirects, so an in-scope 3xx cannot
  become an out-of-scope fetch. `argv_prefix` rejects pipes, redirections,
  separators, substitutions, variable expansion and interpreters; the approval
  engine tests include all of these. Scope still runs before rules.
- **Stopped task:** the opencode process-group kill probe above confirms no
  child remains and the session is terminal.

## 5. Verification commands

```bash
go test ./... && go test -race ./internal/httpapi/...
go vet ./... && gofmt -l .
cd web && npx tsc --noEmit && npm run build
```

All green. The acceptance probes used a fake opencode for deterministic failure
injection; the timed rehearsal used the real opencode binary and a native model.

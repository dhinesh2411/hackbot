# Hackbot REST + SSE API

Base path: `/api`. All responses are JSON except the Markdown report and SSE.
Requests are `application/json`; the max body is 2 MiB. All IDs are UUIDs.

## Authentication

Login is DB-backed (`users` table, bcrypt). `POST /api/auth/login` returns an
HS256 JWT (default TTL 12h) carrying the operator `role`; send it as
`Authorization: Bearer <token>` on every other route. The bootstrap admin is
created/refreshed from `HACKBOT_AUTH_USERNAME`/password at boot. Phase-1..4
tokens without a role are treated as `admin` for backward compatibility.

```bash
TOKEN=$(curl -s -X POST localhost:8080/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"'"$HACKBOT_AUTH_PASSWORD"'"}' | jq -r .token)
```

Failed logins are limited to 10 per client IP per 5 minutes (HTTP 429).

`GET /api/healthz` and `GET /api/version` are public. `/oob/{token}` is public by design (the token is the capability); it accepts any method and sub-path. Everything else is not.
For SSE only, browsers may pass `?access_token=<jwt>` because `EventSource`
cannot set headers. The access log records the path, not the query string; still,
use TLS and short-lived tokens in production.

## Errors

```json
{"error":{"code":"scope_denied","message":"scope denied: …","details":{}}}
```

| Code | HTTP | Meaning |
|---|---|---|
| `unauthorized` / `invalid_token` | 401 | Missing/expired JWT |
| `rate_limited` | 429 | Too many failed logins |
| `validation_error` | 400 | Field/scope validation failed |
| `invalid_json` / `empty_body` | 400 | Malformed body |
| `invalid_id` | 400 | Path UUID parse failure |
| `not_found` | 404 | Unknown entity or route |
| `conflict` | 409 | Unique violation / already decided / invalid task transition |
| `invalid_reference` | 400 | FK/constraint violation (e.g. node not in task) |
| `forbidden` | 403 | Role matrix / field-level role rule rejected the action |
| `scope_denied` | 403 | Hard gate rejected a target |
| `rule_denied` | 403 | Approval rule with effect `deny` |
| `invalid_scope` | 403 | Stored engagement scope is invalid; fails closed |
| `not_approved` / `call_not_executable` / `call_terminal` | 409 | Tool-call result report rejected |
| `provider_unreachable` / `provider_error` | 502 | `fetch-models` upstream failure |
| `key_decrypt_failed` | 500 | `HACKBOT_ENCRYPTION_KEY` changed |
| `pdf_not_implemented` | 501 | Use the Markdown report |

Lists use `{"items":[…],"total":N,"limit":L,"offset":O}`.
Pagination: `limit` 1–500 (default 100), `offset` ≥ 0.

## System

| Method | Path | Notes |
|---|---|---|
| POST | `/api/auth/login` | `{username,password}` → `{token,token_type,expires_at,user}` |
| GET | `/api/me` | Current JWT user |
| GET | `/api/healthz` | DB ping; 503 when degraded |
| GET | `/api/version` | Build version + Go runtime |
| GET | `/api/metrics` | Prometheus text; aggregate counters only |
| GET | `/api/h1/search` | Local h1.db search: `q`, `limit` (1-20); `enabled=false` when not mounted |

## Engagements, assets, scope

| Method | Path | Notes |
|---|---|---|
| GET/POST | `/api/engagements` | Create requires valid `scope_rules` |
| GET/PATCH | `/api/engagements/{id}` | PATCH `{name?,scope_rules?}` |
| DELETE | `/api/engagements/{id}?confirm=true` | Cascades everything |
| GET/POST | `/api/engagements/{id}/assets` | List filters: `type`, `q`, `coverage=tested\|untested` |
| POST | `/api/engagements/{id}/scope-check` | `{target,port?}` → verdict |
| GET | `/api/engagements/{id}/coverage` | `{total,tested,untested,percent}` |
| GET/PATCH/DELETE | `/api/assets/{id}` | See note below |

**Assets** are unique per `(engagement_id,type,value)`. `type` is one of
`domain, subdomain, ip, service, endpoint`. Domain/subdomain values are
lowercased and trailing dots stripped; `ip` is canonicalized. Creating a
duplicate returns 409.

**Scope check**:

```bash
curl -s -X POST localhost:8080/api/engagements/$ENG/scope-check \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"target":"https://app.example.com/api"}'
# {"target":"https://app.example.com:443","allowed":true,"reason":"host matches allowed domain",
#  "matched":"allow domain *.example.com","engagement":"…"}
```

## Tasks, graph, sessions

| Method | Path | Notes |
|---|---|---|
| GET/POST | `/api/tasks` | Filters: `engagement_id`, `status` |
| GET/PATCH | `/api/tasks/{id}` | Detail includes `role_profiles` and counters |
| POST | `/api/tasks/{id}/start` | Starts the planner/worker loop (202; 409 if already running) |
| POST | `/api/tasks/{id}/stop` | Cancels the running loop (202) |
| GET | `/api/tasks/{id}/usage` | Per-session usage + budget/remaining |
| GET | `/api/tasks/{id}/opencode-config?role=worker` | Redacted rendered opencode config for confirmation |
| GET | `/api/tasks/{id}/graph` | `{nodes,edges,anchors}` |
| POST | `/api/tasks/{id}/nodes` | `{type,content}` |
| POST | `/api/tasks/{id}/edges` | `{from_node_id,to_node_id,kind}` |
| POST | `/api/tasks/{id}/anchors` | `{node_id,asset_id}` |
| GET/POST | `/api/tasks/{id}/sessions` | POST `{agent_role,model_profile,parent_session_id?,opencode_session_id?}` |
| GET/PATCH | `/api/sessions/{id}` | PATCH `{status?,model_profile?,opencode_session_id?}` |
| GET | `/api/sessions/{id}/tool-calls` | Paginated |

Create task:

```json
{
  "engagement_id": "…",
  "goal": "Find authentication weaknesses on app.example.com",
  "llm_profile_id": "…",
  "budget_tokens": 200000,
  "budget_turns": 40,
  "max_workers": 2,
  "role_profiles": {"worker": "…", "reporter": "…"}
}
```

`max_workers` is 1–8 (default 1). `llm_profile_id` is the planner/default;
`role_profiles` overrides worker/reporter. `0` budgets mean unlimited; the
orchestrator stops starting workers when the remaining budget is below the
average worker cost (50k tokens / 10 turns until real worker usage exists).

`role_profiles` is optional; `planner` defaults to `llm_profile_id`. Profiles
must exist and be enabled.

Task status transitions (enforced):

```
queued → planning | cancelled | failed
planning → running | paused | failed | cancelled
running → paused | awaiting_approval | completed | failed | cancelled
paused → running | cancelled | failed
awaiting_approval → running | paused | failed | cancelled
completed | failed | cancelled → (terminal)
```

### Agent runner

`POST /api/tasks/{id}/start` launches the in-process orchestrator: it creates a
goal node, runs a planner session, turns the submitted intents into graph nodes,
dispatches workers (bounded by `max_workers`), writes facts/hints/new assets
back to the graph, and re-invokes the planner until it returns zero new intents
(or `HACKBOT_MAX_PLANNER_ROUNDS`). The task ends `completed`, `failed` or
`cancelled`. `POST /{id}/stop` cancels every child process.

The opencode config is rendered from `llm_profiles`; `format=native` uses
opencode's own provider auth, while anthropic/openai/openai-compatible render a
provider block with the decrypted key. No model is seeded. See
[OPENCODE_AGENTS.md](OPENCODE_AGENTS.md).

## The tool-call gate (core)

`POST /api/tasks/{id}/tool-calls` is what the opencode bridge calls **before**
executing anything.

```json
{"session_id":"…","tool_name":"hackbot_http_request","input":{"method":"POST","url":"https://app.example.com/api/users"}}
```

The opencode plugin calls this as `hackbot_http_request` /
`hackbot_run_command` / `hackbot_record_finding` / `hackbot_list_findings` /
`hackbot_submit_*`. Internal
(non-network) tools are auto-approved by the seeded
`auto-approve-hackbot-internal` rule; their payloads are not treated as scope
targets. Built-in opencode tools are denied by the agent permissions.

| Outcome | HTTP | Body |
|---|---|---|
| auto-approved by rule | 200 | `{"decision":"auto_approved","approved":true,"tool_call_id":"…","scope":{…},"rule":"…"}` |
| needs a human | 202 | `{"decision":"pending","approved":false,"tool_call_id":"…","approval_id":"…","expires_at":"…","scope":{…}}` |
| denied by scope/rule | 403 | error envelope; `error.details` is the gate result (includes `tool_call_id`, per-target `scope.results`) |

The gate always evaluates the hard scope check first. A rule can never
auto-approve an out-of-scope target. With no extracted network target the scope
check is `applicable:false` and the call falls through to the rules (default:
human).

After execution, report the result:

```bash
curl -s -X PATCH localhost:8080/api/tool-calls/$CALL \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"status":"completed","output":{"status":200,"bytes":1234}}'
```

`status` must be `running`, `completed` or `failed`; the call must be approved.
`GET /api/tool-calls/{id}` returns the call plus its approval history.
`GET /api/tasks/{id}/tool-calls?status=pending_approval` lists them.
The PATCH body also accepts `evidence_id` for HTTP calls; the UI links it to the
evidence viewer.

## Approvals + SSE

| Method | Path | Notes |
|---|---|---|
| GET | `/api/approvals` | Default `status=pending`; also `approved\|denied\|expired\|all`; filters `engagement_id`,`task_id` |
| GET | `/api/approvals/{id}` | Joined with tool call/task/engagement/session |
| POST | `/api/approvals/{id}/decide` | `{decision:"approve"\|"deny",reason?}` (primary) |
| POST | `/api/approvals/{id}/decision` | Legacy alias; also accepts `approved`/`denied` |
| GET | `/api/approvals/stream` | SSE; optional `engagement_id`,`task_id` |
| GET | `/api/tasks/{id}/events` | SSE filtered to one task |
| GET | `/api/tasks/{id}/approvals` | Convenience list |

Deciding is idempotent-safe: a second decision returns 409. Overdue pending
approvals are expired by a 30-second janitor (default 30 min timeout) and the
tool call is marked `denied`.

SSE framing:

```
retry: 3000

event: hello
data: {"time":"…"}

event: approval.pending
data: {"id":"…","tool_call_id":"…","tool_name":"http_request","target":"…",
       "task_id":"…","task_goal":"…","engagement_id":"…","engagement_name":"…",
       "decision":"pending","expires_at":"…"}
```

Events: `hello`, `approval.pending`, `approval.auto_approved`,
`approval.decided`, `approval.expired`, `scope_violation`, `session.started`,
`session.event`, `session.usage`, `session.completed`, `planner.intents`,
`worker.report`, `task.updated`, `message.created`. A 15-second comment
heartbeat keeps proxies open. The broker is in-process (single instance).
Human decisions also record `decided_by_user` (the JWT subject).

```bash
curl -N "localhost:8080/api/approvals/stream?access_token=$TOKEN"
```

## Findings, evidence, reports

| Method | Path | Notes |
|---|---|---|
| GET/POST | `/api/findings` | Filters: `engagement_id`,`task_id`,`status`,`severity`,`q` |
| GET/PATCH/DELETE | `/api/findings/{id}` | GET inlines `evidence` |
| POST | `/api/findings/bulk-status` | `{ids:[uuid…],status}` (max 500) |
| POST/GET | `/api/evidence` / `/api/evidence/{id}` | Raw request/response + SHA-256; optional `coverage:{vulnerability_class,result}` records a matrix test |
| GET | `/api/tasks/{id}/report.md` | `?download=1` sets attachment |
| GET | `/api/tasks/{id}/report.html` | TCS-style HTML report; `?print=1` opens print/PDF |
| GET | `/api/tasks/{id}/report.pdf` | PDF export (summary + CVSS/VRT/CWE/remediation) |
| GET | `/api/tasks/{id}/report.sarif` | SARIF 2.1.0 export |
| POST | `/api/tasks/{id}/oob` | Mint an OOB callback token `{label?,ttl_hours?}` |
| GET | `/api/tasks/{id}/oob` | Tokens + recent hits |
| POST | `/api/tasks/{id}/oob/hits/{hitID}/evidence` | Convert a hit into evidence |

Create evidence first, then reference it:

```bash
curl -s -X POST localhost:8080/api/evidence \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{
    "request":{"method":"GET","url":"https://app.example.com/api/users"},
    "response":{"status":200,"body":"[{\"id\":1}]"},
    "method":"GET","url":"https://app.example.com/api/users",
    "status_code":200,"source":"tool"
  }'
# → {"id":"…","sha256":"…","size_bytes":…,"captured_at":"…"}
```

Findings: `severity ∈ info|low|medium|high|critical`, `status ∈
unverified|verified|fixed|wont_fix`. `node_id` must belong to the same task;
`evidence_id` must exist.

The **plugin** rejects `hackbot_record_finding` calls at/above
`HACKBOT_FINDING_EVIDENCE_THRESHOLD` (default `high`) without an `evidence_id`:
it logs a warning, marks that tool call failed, and lets the worker continue.
The generic `POST /api/findings` endpoint still allows manual/operator findings
without evidence.

## LLM profiles

| Method | Path | Notes |
|---|---|---|
| GET/POST | `/api/llm-profiles` | Secrets never returned |
| GET/PATCH/DELETE | `/api/llm-profiles/{id}` | PATCH `api_key:""` clears it |
| POST | `/api/llm-profiles/{id}/fetch-models` | Server-side `GET {base_url}/models` |

```json
{
  "name": "deepseek-local",
  "format": "openai-compatible",
  "base_url": "http://127.0.0.1:11434/v1",
  "model": "deepseek-v4.1-flash",
  "api_key": "sk-…",
  "extra_headers": {"X-Team": "red"},
  "enabled": true
}
```

Response metadata: `api_key_last4`, `has_api_key`; never the key or ciphertext.
`format ∈ anthropic|openai|openai-compatible|native`. `native` has no
`base_url` and uses opencode's own provider auth (model must be
`provider/model`). Anthropic/OpenAI get default base URLs; openai-compatible
requires one. `fetch-models` is unavailable for native profiles. It accepts OpenAI
`{"data":[{"id":…}]}` and Anthropic-shaped lists, prints sorted IDs, blocks
link-local/metadata addresses (private/localhost allowed for local relays), and
caps the body at 2 MiB.

## Approval rules

| Method | Path | Notes |
|---|---|---|
| GET | `/api/approval-rules?engagement_id=` | Global + engagement rules |
| POST | `/api/approval-rules` | See body below |
| GET/PATCH/DELETE | `/api/approval-rules/{id}` | |

```json
{
  "name": "allow-nmap-version-scan",
  "priority": 5,
  "match_type": "argv_prefix",
  "pattern": ["nmap", "host.example.com"],
  "auto_decision": "approve",
  "tool_pattern": "*",
  "engagement_id": null,
  "enabled": true
}
```

`pattern` is a JSON string (`string`/`regex`) or an array of 1–8 tokens
(`argv_prefix`). `auto_decision ∈ approve|deny` is authoritative; the legacy
`effect ∈ auto_approve|require_approval|deny` is still accepted. Regexes must be
RE2-valid. Rules run by ascending priority; first match wins. No match ⇒ human.
**Scope is checked first and cannot be overridden.**

`argv_prefix` matches only a single simple command: pipes, redirections,
subshells, command substitution, variable expansion, background jobs and
interpreter launchers (`bash -c`, `python -c`, …) never match. Tokens starting
with `-` are ignored, but separate flag values (e.g. `-p 443`) remain significant.
Use a `regex` rule when flag values must be constrained. Responses also expose
`pattern_jsonb` and `created_by`.

## Minimal task console

`GET /ui/tasks/{id}` serves the embedded console (login, status/budget, sessions,
agent text, tool calls, approvals with Approve/Deny, report download). It is
public HTML; API calls require the JWT. `GET /ui` is a small task-ID entry page.
For operators/CI, `#token=<jwt>` is accepted in the fragment (not sent to the
server) and moved into sessionStorage.

## HITL chat

| Method | Path | Notes |
|---|---|---|
| GET/POST | `/api/tasks/{id}/messages` | POST `{content}` records a `human` message |

Agent messages are inserted by the phase-2 bridge using the same store method
(`role=agent`); the UI can poll or use the `message.created` SSE event.

---

## Phase 3 UI APIs

The static UI is served at `/` (Next.js export embedded in the binary). The
legacy `/ui/tasks/{id}` redirects to `/tasks/detail?id=…`; `/ui` redirects to `/`.
API calls still require the bearer JWT.

### Task multi-LLM assignment

| Method | Path | Notes |
|---|---|---|
| GET | `/api/tasks/{id}/llm` | Resolved planner/fixed worker/reporter + ordered worker list + rotation |
| PUT | `/api/tasks/{id}/llm` | Full replacement; does not interrupt in-flight calls |

```json
{
  "planner_llm_profile_id": "…",
  "worker_llm_profile_id": null,
  "reporter_llm_profile_id": "…",
  "worker_profiles": ["…", "…"],
  "worker_rotation_enabled": true
}
```

A fixed `worker_llm_profile_id` overrides rotation. With rotation on, workers
receive profiles A,B,A,B across intents; with it off the list is an ordered
failover chain (primary first, next on session failure). New tasks can also send
`worker_profiles` + `worker_rotation_enabled` at create time.

### Task quick actions

`POST /api/tasks/{id}/start` (also resume), `/pause`, `/stop` → 202. Pause ends
the current run with `status=paused`; resume starts a new planner loop against
the existing graph. Stop ends `cancelled`.

### Graphs and reports

| Method | Path | Notes |
|---|---|---|
| GET | `/api/engagements/{id}/coverage-graph` | Assets (tested flags), anchors/nodes, findings |
| GET | `/api/engagements/{id}/report.md` | Standalone engagement report; `?download=1` |
| GET | `/api/engagements/{id}/report.html` | TCS-style HTML findings report; `?print=1` |
| GET | `/api/tasks/{id}/graph` | Exploration graph (existing) |
| GET | `/api/tasks/{id}/report.md` | Per-task report incl. chain; `?download=1` |
| GET | `/api/tasks/{id}/report.pdf` | PDF export |
| GET | `/api/tasks/{id}/report.sarif` | SARIF 2.1.0 export |

### Traffic / replay

| Method | Path | Notes |
|---|---|---|
| GET | `/api/evidence` | Filters `engagement_id`, `task_id`, `method`, `q`; paginated |
| POST | `/api/evidence/{id}/replay` | `{finding_id?}` → 202 `{replay_id}` |
| GET | `/api/replays/{id}` | `running|pending_approval|completed|denied|failed` + result evidence |

Replay re-sends the stored method/URL/headers/body through the **normal gate**
(creating a tool call that can pause for a human), then stores fresh evidence.
It never bypasses scope or approval rules.

### Findings: retest

| Method | Path | Notes |
|---|---|---|
| POST | `/api/findings/{id}/retest` | Starts a reporter/retester session (worker toolset); 202 `{retest_id}` |
| GET | `/api/findings/{id}/retests` | Verdict history |
| GET | `/api/retests/{id}` | One retest |

Verdicts: `still_reproducible`, `fixed`, `cannot_confirm`. The finding status is
unchanged; the UI offers "Mark fixed" only after a `fixed` verdict and a human
confirm.

### LLM profile connection test

`POST /api/llm-profiles/{id}/test` fires a minimal completion (`/chat/completions`
or Anthropic `/messages`) and returns
`{ok,status,latency_ms,model,endpoint,response,error}`. Native profiles return
400 (`native_profile_test_unsupported`) because opencode owns their auth. The
existing `/fetch-models` endpoint populates the UI model picker; the UI caches
the list until the next refresh. Keys are encrypted with the same
`HACKBOT_ENCRYPTION_KEY` as phase 1.

### Approval-rule test

`POST /api/approval-rules/test`

```json
{
  "engagement_id": "…",
  "tool_name": "bash",
  "input": {"command": "curl -s https://app.example.com"},
  "rules": [{"name":"candidate","priority":100,"match_type":"string","pattern":"curl","tool_pattern":"*","auto_decision":"approve"}]
}
```

Returns the canonical string, scope decision, matched rule and
`decision=auto_approve|deny|require_approval`. It writes nothing; the UI uses it
before saving a rule. Omit `rules` to test the stored set.

### Logs

| Method | Path | Notes |
|---|---|---|
| GET | `/api/logs` | `level=debug|info|warn|error`, `q`, `engagement_id`, `task_id`, `limit` |
| GET | `/api/logs/stream` | SSE `log` events; same filters; auto-reconnect in UI |

The ring keeps 2,000 lines and forwards to stdout; it is not a durable log
pipeline. Engagement scoping uses the engagement's task ids (HTTP access lines
have no task and are excluded from a specific engagement view).

### UI event additions

Task SSE adds `retest.updated` and `replay.updated`; the approvals stream is
unchanged. The UI uses `EventSource` with `access_token` and automatically
reconnects without clearing the log/event buffers.

---

## Phase 4 hardening APIs and semantics

### Task terminal states

`tasks.status` adds **`stalled`** and `tasks.error` carries the
operator-readable reason. A task is stalled when:
- the planner chain has no resolvable/enabled profile, or every planner session
  fails (429/auth/model/timeout);
- all worker jobs exhaust every profile in their failover chain; or
- a required session cannot be created after bounded DB retries.

`error` is returned on `GET /api/tasks/{id}`, included in the list, and rendered
on the task detail page. `POST /api/tasks/{id}/start` can restart a stalled task
after profiles are repaired.

### LLM chain / failover

- Planner/reporter chain order: explicit role profile → task default
  (`llm_profile_id`) → ordered `task_llm_profiles` list.
- Worker: fixed `task_profiles.worker` (chain of one) → ordered
  `task_llm_profiles` list → task default.
- Rotation selects the starting profile by intent index; a failed session still
  fails over through the remaining profiles. With rotation off the chain is
  tried in order. Exhaustion produces `stalled`, not a silent completion.
- Rate-limit/auth/model/timeout errors are summarized as
  `no available LLM profile for <role>: …`.

### Operator health

`GET /api/operator/health?engagement_id=…` (auth required):

```json
{
  "generated_at": "…", "db_ok": true,
  "profiles": [{
    "id":"…","name":"…","format":"native","model":"…","enabled":true,
    "last_success_at":"…","last_error_at":"…","last_error":"…",
    "recent_calls":12,"recent_fails":2,"error_rate":0.166
  }],
  "tasks": [{
    "id":"…","goal":"…","status":"running","error":"",
    "tokens_used":1234,"budget_tokens":200000,"turns_used":3,"budget_turns":40,
    "burn_tokens_per_min":80.5,"burn_turns_per_hour":12.0,
    "active_sessions":1,"pending_approvals":0,"updated_at":"…"
  }],
  "active_sessions": 1, "pending_approvals": 0,
  "running_tasks": 1, "stalled_tasks": 0
}
```

Profile health is based on `sessions.llm_profile_id` (migration 0008) and the
last hour. The UI Health page polls every 5 s.

### SSE resume

The broker assigns monotonic event IDs and keeps a 2,000-event ring. Every SSE
frame includes `id: <n>` (the hello frame has no ID). Reconnect with either
`Last-Event-ID: <n>` or `?last_event_id=<n>` to replay only matching events after
`n`; the static UI tracks `MessageEvent.lastEventId` and reconnects with the
query parameter. The logs stream uses the same convention with the log entry
`seq`.

### Heartbeats and timeouts

- Active sessions publish `session.heartbeat` every 10 s with
  `{session_id, agent_role, model, at}` even if no tool call fired.
- `HACKBOT_SESSION_TIMEOUT`/`HACKBOT_PLANNER_TIMEOUT` are now **enforced** by the
  driver via a context deadline and process-group SIGKILL; the session ends
  `failed` with `opencode session timed out after …`, and the task fails over or
  stalls. Set conservative values in the runbook.
- A graceful Stop/Pause cancels the driver context and kills the process group;
  a server crash is reconciled at boot (rows left active are marked stalled /
  failed with a reason).

### Postgres resilience

Critical store operations (session create/start/finish, task finish, gate
tool-call/approval writes, tool-call completion, evidence, usage) use bounded
exponential retries for transient connection/`08*`/`57P0*` errors. Boot runs
`ReconcileOrphanRuns` so a previous process cannot leave a task silently active.
Retries are bounded; after exhaustion the task reaches a terminal state and the
operator can restart it after DB recovery.

### Demo seed

`scripts/seed_demo.sh` (psql when available, otherwise
`go run ./cmd/seed-demo`) inserts a `DEMO - Northwind Portal` engagement with
five assets, a completed task, nine exploration nodes, three findings with
evidence, three approval rules, approval history, sessions and usage. It requires
migration 0008 and is safe to re-run; it deletes/recreates only `DEMO -` rows.


---

# Phase 5 additions (migration 0009)

Phase 5 is additive: the engine, scope gate, approval gate and driver semantics
are unchanged. New surfaces are users/roles, audit, campaigns/ATT&CK, DFIR
timelines/notes, blue sanitization/detection, patch workflow, and notifications.

## 1. Roles, users and audit

Roles: `offense | dfir | blue | patch | admin`. The JWT claim is `role`; the
server enforces the route matrix and field-level rules below. UI hiding is never
the control.

| Capability | offense | dfir | blue | patch | admin |
|---|---|---|---|---|---|
| Tasks / assets / approvals / LLM profiles / agents | read+write | read-only (+notes/timeline) | no tasks; coverage read | no tasks/approvals/LLM | all |
| Findings | full | read + `incident_notes` | sanitized read + `detected` | read + `status`/`assigned_to` + retest | all |
| Campaigns / ATT&CK | read+write | read-only | no | no | all |
| Audit / users | no (users/audit admin) | read | no | no | all |
| Approval rules | no (admin) | read-only | no | no | all |
| Evidence/traffic | full + replay | read-only | sanitized read | read-only | all |

### Auth / users

- `POST /api/auth/login` — body `{"username","password"}`. Response adds
  `role` to `{token,token_type,expires_at,user}`. Rate-limited 10/5 min/IP.
- `GET /api/me` — `{"user","role"}`.
- `GET /api/users` — admin, or read-only DFIR.
- `POST /api/users` — admin. `{"username","password","role"}`; password ≥ 8.
- `PATCH /api/users/{id}` — admin. `{"role?","enabled?","password?"}`. The last
  enabled admin cannot be demoted/disabled.
- `DELETE /api/users/{id}` — admin; the last admin cannot be deleted.
- `GET /api/audit?limit=&offset=` — admin or DFIR. Every successful authenticated
  mutating `/api/*` request is recorded: actor, role, method, path, status,
  resource type/id, remote, timestamp. Request bodies/secrets are never stored.

```bash
curl -s -X POST localhost:8080/api/users -H "Authorization: Bearer $ADMIN" \
  -H 'Content-Type: application/json' \
  -d '{"username":"blue1","password":"blue-demo-123","role":"blue"}'
```

## 2. Campaigns and ATT&CK

A campaign groups tasks across engagements under one red-team objective.

- `GET /api/campaigns?limit=&offset=` — offense/DFIR/admin.
- `POST /api/campaigns` — offense/admin. `{"name","objective"}`.
- `GET /api/campaigns/{id}` — campaign + `tasks` + `findings` + `nodes`
  (intent/finding) for the kill-chain view.
- `PATCH /api/campaigns/{id}` — offense/admin. `{"name?","objective?","status?"}`;
  status `active|objective_reached|closed`. Reaching `objective_reached` fires
  the campaign notification.
- Assign tasks via `tasks.campaign_id` on task create/update.
- `GET /api/attack/techniques` — static bundled MITRE ATT&CK enterprise catalog:
  `{"items":[{id,name,tactics,stage}],"stages":[...],"total":867}`. No runtime
  ATT&CK API dependency.
- Kill-chain stages: `recon, initial_access, execution, persistence,
  privilege_escalation, lateral_movement, objective`. The UI places a
  finding/node by its first tagged technique's tactic; untagged items appear in
  `objective`.
- `GET /api/campaigns/{id}/incident-timeline.md` and
  `GET /api/tasks/{id}/incident-timeline.md` — standalone Markdown chronological
  action timeline (tool calls + findings + approvals, timestamps, task/goal
  context). `?download=1` adds `Content-Disposition`. Offense/DFIR/admin only.

## 3. Finding fields, statuses and retest

`findings` now returns/accepts:

| Field | Type | Write role |
|---|---|---|
| `technique_ids` | JSON array of ATT&CK IDs, e.g. `["T1190","T1078"]` | offense/admin |
| `incident_notes` | text (≤ 20,000) | DFIR, offense/admin |
| `detected` | `yes|no|unknown` | blue, offense/admin |
| `assigned_to` | text (≤ 120) | patch, offense/admin |
| `status` | enum below | patch (limited), offense/admin |

Statuses: `open → assigned → patched → retest_requested → verified_fixed |
reopened`; legacy `unverified|verified|fixed|wont_fix` remain valid for
compatibility. Patch may only move `unverified|verified|open → assigned` and
`assigned → patched`, and may set `assigned_to`. It cannot set
`verified_fixed`/`reopened` (403 `forbidden`); only a completed retest can. The
retest handler sets `retest_requested` for a patched finding; the retester
result sets `verified_fixed` (`fixed`) or `reopened` (`still_reproducible`).

- `GET /api/findings?...&assigned_to=patch1&sanitized=1` — `assigned_to` filter
  powers the patch “my assigned” view.
- `PATCH /api/findings/{id}` — field-level rules: DFIR only `incident_notes`,
  blue only `detected`, patch only `status`/`assigned_to`; other fields yield
  403. Status transitions are validated (409 on an illegal patch transition).
- `POST /api/findings/{id}/retest` — patch (only when `patched`), offense/admin.
- `GET /api/findings/{id}/retests` — patch/DFIR/offense/admin.
- `PATCH /api/nodes/{id}` — exploration node metadata: `technique_ids`,
  `incident_notes` (DFIR), `detected` (blue); offense/admin all.
- Sanitization: blue always gets `poc={}`, evidence `request={}`/`response={}`;
  other roles can request `?sanitized=1`. Raw payload/commands are not sent to
  blue. Traffic/evidence list/detail apply the same rule.

## 4. Task / node additions

`tasks` adds `campaign_id` (nullable FK) and `incident_notes` (DFIR-writable;
shown inline). Task create/update accept both. DFIR may PATCH only
`incident_notes`; other task writes are 403.

`exploration_nodes` add `technique_ids`, `incident_notes`, `detected`; see the
node PATCH above.

## 5. Notifications

One Slack-compatible webhook call per event; no retry/preferences system.

| Env | Default | Meaning |
|---|---|---|
| `HACKBOT_NOTIFY_WEBHOOK_URL` | empty (off) | POST target; JSON includes `text`/`event`/IDs |
| `HACKBOT_NOTIFY_MIN_SEVERITY` | `high` | finding.created threshold: low/medium/high/critical |
| `HACKBOT_NOTIFY_APPROVAL_AGE` | `10m` | pending approval age before `approval.pending` |

Events: `finding.created` (at/above threshold), `campaign.objective_reached`
(campaign status transition), `approval.pending` (janitor, once per approval via
`approvals.notified_at`). Empty URL = no-op.

## 6. Phase-5 role-test recipe

```bash
# Login each role and probe boundaries; all should match the matrix.
for u in offense1 dfir1 blue1 patch1; do
  TOKEN=$(curl -s -X POST localhost:8080/api/auth/login -H 'Content-Type: application/json' \
    -d "{\"username\":\"$u\",\"password\":\"$u-demo-123\"}" | jq -r .token)
  # e.g. blue: GET findings 200; GET tasks 403; PATCH status 403; PATCH detected 200
done
```

See [ACCEPTANCE_PHASE5.md](ACCEPTANCE_PHASE5.md) for the exact probe results.

---

# Phase 6 additions (migrations 0010/0011)

Phase 6 is additive. The Phase 2 gate ordering is unchanged; the tool registry
adds risk metadata, task-level full-auto mode, browser evidence, and MCP/toolset
configuration.

## 1. Tool registry and per-engagement toolset

`tool_definitions`: `id, name, slug, opencode_name, category, tier (1..3),
binary_or_mcp (local_binary|mcp_server), invocation jsonb, requires_network,
default_enabled, risk_tier (safe|needs_approval|destructive), note`.

- `GET /api/tool-definitions` — offense/DFIR/admin; 42 seeded definitions.
- `GET /api/engagements/{id}/tools` — offense/DFIR/admin; definitions with
  effective `enabled` and an `enabled` count.
- `PUT /api/engagements/{id}/tools` — offense/admin. Body
  `{"enabled_ids":["<uuid>",...]}`. The server persists an explicit true/false
  for every tier-1/2 definition, so disabling a default is durable. Tier-3 rows
  cannot be enabled in phase 6.
- Toolset changes are snapshotted into **new** tasks (`tasks.tool_ids`); running
  tasks keep their original list. There is no task-toolset mutation endpoint.

Tier-1 is enabled by default; tier-2 is disabled until enabled per engagement;
tier-3 is registered but disabled with a note and is not integrated. Local
binaries are exposed as dynamic `hackbot_tool_<slug>` worker tools with
`{target,args}` input; MCP-backed/browser tools are exposed by the plugin/MCP
config. Every call goes through `POST /api/tasks/{id}/tool-calls`.

### Risk gate behavior

The gate applies scope first, then the task mode:

| Tool risk | Human (`manual`) | Semi-human (`semi`) | Full auto (`auto`) |
|---|---|---|---|
| safe | rules/internal only; otherwise human | auto-approve | auto-approve |
| needs_approval | rules; otherwise human | rules; otherwise human | auto-approve |
| destructive | **human required** | **human required** | auto-approve |
| custom MCP (default) | rules; otherwise human | rules; otherwise human | auto-approve |
| explicit deny rule | denied | denied | **bypassed** |

Full-auto removes every approval pause, including explicit deny rules; the hard
scope gate is still authoritative. A task linked to a red-team activity in
Full auto promotes a draft/approved/paused activity to active (system
authorization + default 7-phase plan if missing). The decision reason reports
`risk_tier:safe`, `risk_tier:destructive`, `task:full_auto`, or the rule name.

## 2. Task approval mode

`POST /api/tasks` accepts `"approval_mode": "manual" | "semi" | "auto"`
(default `semi`). Human-facing aliases are normalized: `human` → `manual`,
`semi-human`/`semi-auto` → `semi`, `full-auto`/`automatic` → `auto`.
`manual` auto-approves only explicit rules/internal tools; `semi` also
auto-approves safe registry tools; `auto` auto-approves everything (including
opaque shell commands, destructive tools and deny rules) while the scope gate
is still enforced. `PATCH /api/tasks/{id}` accepts `approval_mode` too. The task response includes `approval_mode` and `tool_ids`. The UI
exposes a single Manual/Full automatic control and one “Create scan” button.
There is no endpoint to change the mode of a running task.

`POST /api/tasks` refuses an engagement whose scope is empty/invalid
(`validation_error`, default deny) and refuses an empty scope at engagement
creation as before.

## 3. Structured scope + preview

`engagements.scope_rules` now accepts:

```json
{
  "allowed_domains": ["app.example.com"],
  "allowed_cidrs": ["10.20.0.0/24"],
  "denied_domains": [],
  "denied_cidrs": [],
  "allowed_ports": [443],
  "denied_ports": [],
  "allowed_schemes": ["https"],
  "allowed_path_prefixes": ["https://app.example.com/api", "/public"],
  "denied_path_prefixes": ["https://app.example.com/api/admin"]
}
```

- Excludes always win, regardless of order.
- Path-prefix matching is boundary-aware (`/api` matches `/api` and `/api/...`,
  not `/apix`); a target with an unknown path fails closed when path prefixes
  are configured.
- `GET /api/engagements/{id}/scope-preview` — all authenticated roles with
  engagement read: include/exclude counts, `empty`, `assets_in/out`, and every
  asset with `in_scope`/`reason`. Used by task creation before start.
- Empty scope blocks task creation (default deny). There is no allow-all mode.
- The UI bulk paste accepts one pattern per line; `!` excludes; optional
  `domain:`, `wildcard:`, `ip:`, `cidr:`, `url:` prefixes. Exclude rows are
  rendered in a separate “Always blocked” section.

## 4. Playwright browser tool

`tool_definitions` row `playwright_browser` / `hackbot_browser`, risk
`needs_approval`. It is a direct plugin tool backed by the host bridge
(`browser-bridge/server.js`, default `127.0.0.1:19120`).

Input actions: `navigate(url)`, `screenshot(selector?,full_page?)`,
`get_dom_text(selector?)`, `click(selector)`, `fill(selector,value)`,
`wait_for(selector|text)`, `get_console_logs()`,
`get_network_requests()`.

- Every action is gated. `navigate` checks the new URL; click/fill/read actions
  check the current page URL. Scope is enforced exactly like an HTTP tool call.
- `get_network_requests` returns the page’s request/response records and binds
  each to an evidence row (`source=browser`) so a worker can pass an
  `evidence_id` to `hackbot_record_finding`.
- Env for the session:
  `HACKBOT_BROWSER_URL` (e.g. `http://host.docker.internal:19120` for Docker),
  optional `HACKBOT_BROWSER_TOKEN`.
- Browser-only task toolset suppresses `hackbot_http_request` and
  `hackbot_run_command` (record/report remain) so the worker cannot substitute
  curl/shell; a custom MCP server disables that suppression.

### Evidence source

Migration 0011 extends `evidence.source` to `tool|proxy|manual|browser`.
Browser network evidence is a normal evidence row and uses the same SHA-256
hash, listing/detail and `evidence_id` binding.

## 5. Custom MCP servers

`mcp_server_configs`: `id, name, transport (stdio|http|sse), connection jsonb,
enabled, allowed_agent_roles jsonb, risk_tier (default needs_approval), note`.

- `GET /api/mcp-servers` — offense/DFIR/admin.
- `POST /api/mcp-servers` — offense/admin. Body
  `{"name","transport","connection","enabled","allowed_agent_roles","risk_tier","note"}`.
  stdio connection: `{"command":["/path/server"],"args":[],"environment":{},"cwd":"..."}`.
  http/sse: `{"url":"https://...","headers":{...}}`.
- `PATCH /api/mcp-servers/{id}` — partial update; `DELETE` removes.
- `POST /api/mcp-servers/test` — test an unsaved config: initialize + tools/list;
  returns `{"ok":true,"tools":[...],"count":N}` or `{"ok":false,"error":"..."}`.
- `POST /api/mcp-servers/{id}/test` — test a saved config.
- Enabled servers are merged into the opencode `mcp` config for sessions whose
  role is in `allowed_agent_roles`. A worker-only server does not appear in
  planner/reporter session configs.
- Custom MCP tool calls pass through the same plugin gate; default risk is
  `needs_approval` until an operator reclassifies the server. The UI exposes a
  Test connection button and role checkboxes; the echo test server is
  `/usr/local/bin/hackbot-mcp-echo` in the image.

## 6. Theme

No backend setting. The UI stores `hackbot_theme` (`dark` default / `light`) in
localStorage, sets `data-theme` on the root, and all colors (including graphs,
JSON/evidence, logs, campaign timeline) are CSS variables with dark/light sets.

## 7. Phase-6 verification recipe

```bash
# Registry + toolset
curl -s localhost:8080/api/tool-definitions -H "Authorization: Bearer $ADMIN" | jq '.total'
curl -s localhost:8080/api/engagements/$ENG/tools -H "Authorization: Bearer $ADMIN" | jq '.enabled'

# Risk gate (manual task/session): safe=auto, needs/destructive=pending
# MCP test
curl -s -X POST localhost:8080/api/mcp-servers/test -H "Authorization: Bearer $ADMIN" \
  -H 'Content-Type: application/json' \
  -d '{"transport":"stdio","connection":{"command":["/usr/local/bin/hackbot-mcp-echo"]}}' | jq
```

See [ACCEPTANCE_PHASE6.md](ACCEPTANCE_PHASE6.md) for the full walkthrough.

## Phase 7 — self-service, chat, coverage and debug

| Method | Path | Role | Purpose |
|---|---|---|---|
| GET/POST | `/api/skills` | offense/dfir read; offense write | list/import/create skills |
| PATCH/DELETE | `/api/skills/{id}` | offense | edit/delete a skill |
| GET/POST | `/api/agent-definitions` | offense/dfir read; offense write | saved custom agent definitions |
| PATCH/DELETE | `/api/agent-definitions/{id}` | offense | edit/delete a definition |
| GET/PUT | `/api/tasks/{id}/skills?role=worker` | offense/dfir read; offense write | per-task role skill attachment |
| GET | `/api/tasks/{id}/agents/resolved` | offense/dfir | live planner/worker/reporter resolver output |
| GET | `/api/tasks/{id}/session-debug?role=worker` | offense/dfir | exact system prompt/user prompt/tools/skills/model snapshot |
| POST | `/api/helper` | all authenticated roles | read/draft helper; `kind` = chat, scope, approval, agent, skill, mcp |

`POST /api/helper` never saves or executes. It builds role-scoped context from
the same APIs as the UI; findings are summarized without PoC/evidence. If an
opencode helper profile is available it uses a strictly tool-less session;
otherwise the deterministic read/draft fallback answers.

`TaskDetail` now includes `coverage_total`, `coverage_tested`,
`coverage_percent`. Task create/update enforces the configured hard budget
ceiling and applies the default task budget when none is supplied.

SSE remains the primary task live channel; the task detail only polls when the
stream is disconnected.

## Phase 8a — browser network scope callback

`POST /api/tasks/{id}/browser-scope` is an internal callback used by the
Playwright bridge for **every HTTP(S) request** in a browser context. Body:
`{session_id,url,method,resource_type,action}`. It returns
`{allowed,reason,target?}`. Allowed requests are not logged per-request (the
bridge's network capture already records browser traffic). Denied requests
create a `hackbot_browser_request` tool call with status `scope_blocked`, a
denied `browser_scope_gate` approval row and an SSE `scope_violation` event.
The bridge must abort the request on deny and fails closed if this callback is
unavailable.

## Agent Builder (2.3.5)

`POST /api/helper` with `kind:"agent"` drafts a custom agent from the
engagement's target context: scope, assets, endpoints/detected technologies,
coverage counts, principals, findings, tasks, tools, skills and existing agents.
The draft returns `name`, `base_role`, `system_prompt`, `tool_ids`, `skill_ids`,
`rationale` and `target_summary`. The operator edits/refines and saves via
`POST /api/agent-definitions`; nothing is active until saved. Saved agents can
be attached to a task role with `PUT /api/tasks/{id}/agents`; at session start
the orchestrator appends the prompt, intersects its tool subset with the task
snapshot, and adds its skills. Scope and approval rules still apply.

## Phase 8c

`POST /api/tasks/{id}/endpoints/import` imports endpoint records for the task's engagement (service/admin). Principals accept write-only `headers` and `token_storage_key`; responses expose `header_names` only. Human offense/DFIR session GET is redacted to cookie names/storage origins; service/admin receive state and static headers. Findings accept optional endpoint/method/path/param/vulnerability_class; the identity is persisted and exposed with the fingerprint. Evidence rows auto-create endpoints, a finding marks its endpoint × class × principal `tested_vulnerable`, and evidence `coverage:{vulnerability_class,result}` records `tested_clean`/`inconclusive`. The matrix always includes the unauthenticated identity, so NULL-principal tests count.
Coverage profiles: `quick` (6 classes), `standard` (12, default), `deep` (all 20).
Task start triages clearly non-applicable cells; see `docs/COVERAGE_SPEED.md`.
Canonical classes: `IDOR BFLA SQLi XSS SSRF business_logic auth_bypass injection_other
path_traversal arbitrary_file_write file_upload command_injection information_disclosure
XXE CSRF open_redirect SSTI NoSQLi LDAP_injection race_condition`; aliases such as
`lfi`, `path-traversal`, `arbitrary-file-write`, `rce`, `cmdi`, `ssti` and `xxe` are
canonicalized. `POST /api/findings/{id}/verify` accepts `{mode,principal_id,expect}`;
attempts/verification fields are returned. Evidence URLs with deliberately
malformed escapes (e.g. double-encoded traversal paths) are replayed through a
raw HTTP/1.1 writer over **http or https**; string bodies are exact; binary
bodies use `body_b64`; multipart files are reconstructed; mTLS/private CAs use
`HACKBOT_VERIFIER_TLS_*`; baseline normalization uses the recorded response
content-type. A successful 2-of-2 check sets the finding status to `verified`
when it was `unverified`. See `docs/VERIFIER.md`.

## Phase 8e-1a — server-side principal login

Principals accept write-only credential and login fields: `username`,
`password`, `totp_secret`, `login_url`, `login_strategy`, `success_selector`,
`success_url_contains`, `failure_selector`, `auto_login`, `username_field`,
`password_field`, `token_json_path`, and `session_ttl_seconds`. Credential
values are AES-GCM encrypted and never returned; responses expose only
`has_username`, `has_password`, and `has_totp`. PATCH credentials use
nil = unchanged, `""` = clear, value = set.

`POST /api/principals/{id}/login` is service/admin only. Body:
`{task_id?,session_id?,verify_login?}`. It validates `login_url` against the
engagement scope, performs `http_json`, `http_form`, `basic`, or `browser` in
this slice, stores the encrypted session, and returns
`{ok,session:{captured_at,expires_at,status}}`. No session state or credentials
are returned. `http_form` uses a fresh cookie jar, parses the first form's
hidden CSRF fields, and only posts after the action URL passes scope. Basic
stores the header offline by default; `verify_login:true` explicitly performs
a scoped GET. `bearer` uses the encrypted static `Authorization` header, or
the stored password as a Bearer token, without a network request; `cookie`
uses the encrypted static `Cookie` header. Neither requires `login_url`.
`browser` resolves `{{username}}`/`{{password}}` in step URLs and
values, resolves `{{totp}}` only in values and in `totp` step actions, requires
the corresponding vault secret (otherwise `totp_not_configured`), rejects
unresolved placeholders, validates every step URL against scope before calling
the bridge, and stores only the bridge's cookies/storageState. Other strategies
return `strategy_not_implemented`; the endpoint rate-limits to 3 attempts per
principal per 5 minutes. Login events store strategy/result/reason and task
metadata only. `POST /api/principals/{id}/test-login`
uses the same service and returns only session metadata.

`POST /api/principals/{id}/session/refresh` is service/admin only. Body:
`{cookies,headers}`. It merges rotated cookies/headers into the latest encrypted
session state, keeps storageState, updates `expires_at`/`status=active`/
`last_used_at`, and returns only session metadata.

`GET /api/principals/{id}/login-events?limit=50` is readable by offense/DFIR
(and service/admin) and returns `{items:[{strategy,result,reason,task_id,
created_at}],total}`. It never returns credentials, TOTP secrets, cookies,
CSRF tokens, or session state.

## Phase 8e-1b — skills and task-start planning

`GET /api/skills?limit=&offset=&q=&tag=&enabled=` returns metadata only
(`tags`, `category`, `license`, `version`, `content_chars`, `enabled`,
`source_path`, `pack`) and never `content`/`files`. `GET /api/skills/{id}`
returns the full skill for editing.

`GET/PUT /api/engagements/{id}/skill-policy` reads/writes the engagement
selection policy (`mode`, `max_worker`, `max_planner`, `max_reporter`,
`max_chars`, `include`, `exclude`). Missing policy reads return
`manual`/6/2/2/40000. Auto-selection stores `{skillID,reason,score}` on
`task_role_skills`; task start snapshots all three roles once when policy mode
is `auto` and no role skills exist.

Planner prompts include a compact untested endpoint matrix summary
(`host`, `method`, `path`, `vulnerability_class`, `principal_name`) so untested
combinations are prioritized and tested combinations are not repeated.

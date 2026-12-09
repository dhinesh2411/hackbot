# Hackbot schema — sign-off before UI code

This document is the contract for the Next.js UI and the phase-2 opencode
bridge. It records the requested data model, every addition made to support the
required features, and the semantics that the UI must not guess at.

**Migrations:** `db/migrations/0001_core.sql` … `0004_policy_seed.sql`, embedded
in the binary and applied at startup (advisory-locked, checksummed, forward-only).

---

## 1. Requested model (implemented as specified)

| Table | Columns | Notes |
|---|---|---|
| `engagements` | `id`, `name`, `scope_rules jsonb`, `created_at` | + `updated_at` |
| `assets` | `id`, `engagement_id`, `type`, `value`, `parent_id`, `discovered_by`, `created_at` | `type ∈ domain/subdomain/ip/service/endpoint`; unique `(engagement_id,type,value)` |
| `tasks` | `id`, `engagement_id`, `goal`, `status`, `llm_profile_id`, `budget_tokens`, `budget_turns`, `created_at` | + usage counters, `updated_at` |
| `exploration_nodes` | `id`, `task_id`, `type`, `content jsonb`, `created_at` | `type ∈ goal/intent/fact/finding/hint` |
| `exploration_edges` | `from_node_id`, `to_node_id`, `kind` | `kind ∈ spawns/derived_from/yields/proves`; PK `(from,to,kind)`; no self-edges |
| `anchors` | `node_id`, `asset_id` | PK `(node_id,asset_id)` |
| `findings` | `id`, `task_id`, `node_id`, `title`, `severity`, `poc jsonb`, `evidence_id`, `status`, `created_at` | + `updated_at` |
| `evidence` | `id`, `request jsonb`, `response jsonb`, `captured_at` | + derived HTTP/hash columns (§3) |
| `approvals` | `id`, `tool_call_id`, `rule_matched`, `decided_by`, `decision`, `created_at` | + `reason`, `expires_at`, `decided_at`; `decision` adds `expired` |
| `sessions` | `id`, `task_id`, `agent_role`, `model_profile`, `started_at`, `ended_at` | + `parent_session_id`, `opencode_session_id`, `status` |
| `tool_calls` | `id`, `session_id`, `tool_name`, `input jsonb`, `output jsonb`, `approved`, `created_at` | + `status`, `target`, `scope_verdict`, `error`, `started_at`, `finished_at` |
| `llm_profiles` | `id`, `name`, `format`, `base_url`, `model`, `api_key_encrypted` | + `api_key_last4`, `extra_headers`, `enabled`, timestamps |

All primary keys are `uuid` (`gen_random_uuid()`). Enumerations are `text` +
`CHECK` for cheap forward migrations.

**Status vocabularies**

- task: `queued, planning, running, paused, awaiting_approval, completed, failed, cancelled`
- finding: `unverified, verified, fixed, wont_fix`
- severity: `info, low, medium, high, critical`
- tool call: `pending_approval, approved, denied, running, completed, failed, scope_blocked`
- approval: `pending, approved, denied, expired`; decided_by: `human, rule, system`
- session: `starting, running, completed, failed, cancelled`
- agent role: `planner, worker, reporter`

---

## 2. Tables added to support required features

These are **required by features 1/3/5** but were not in the original list. They
are additive; nothing in the requested model was renamed or dropped.

| Table | Why | Columns |
|---|---|---|
| `approval_rules` | Feature 3 names an approval-rule table | `id, name UNIQUE, priority, match_type (string/regex/argv_prefix), pattern, tool_pattern (glob), effect (auto_approve/require_approval/deny), engagement_id NULL=global, enabled, created_at` |
| `task_messages` | Feature 5 human-in-the-loop chat panel | `id, task_id, role (human/agent/system), content, created_at` |
| `task_profiles` | “pick llm_profile(s)”: planner/worker/reporter may differ | `(task_id, agent_role)` PK, `llm_profile_id` |

`tasks.llm_profile_id` remains the default/planner profile. `sessions.model_profile`
stores the resolved `provider/model` string used by that opencode session.

### Columns added for the gate / session tree / opencode mapping

| Column | Why |
|---|---|
| `sessions.parent_session_id` | UI requires a session tree; workers are spawned by planners |
| `sessions.opencode_session_id` | Map a Hackbot session row to opencode's session id |
| `sessions.status` | starting/running/completed/failed/cancelled |
| `tool_calls.status`, `.target`, `.scope_verdict`, `.error`, `.started_at`, `.finished_at` | Gate state, per-target verdict JSON, execution lifecycle |
| `approvals.reason`, `.expires_at`, `.decided_at` | Human rationale, auto-expiry, audit timestamps |
| `tasks.tokens_used`, `.turns_used` | Budget enforcement in phase 2 |
| `evidence.method/url/status_code/sha256/size_bytes/source` | List/report queries without parsing JSON; integrity hash |
| `llm_profiles.api_key_last4`, `.has_api_key` (computed) | Safe UI display — ciphertext is never returned |
| `llm_profiles.extra_headers`, `.enabled` | Local relays need custom headers; disable without deleting |
| `updated_at` on mutable entities | UI sorting / optimistic concurrency (phase 2) |

If any of these additions are unwanted, they can be removed in a new migration
**before** the UI starts querying them.

---

## 3. Semantics the UI/API must respect

### `engagements.scope_rules` (strict JSON; unknown keys rejected)

```json
{
  "allowed_domains": ["app.example.com", "*.example.com"],
  "allowed_cidrs":   ["10.20.0.0/16", "2001:db8::/32"],
  "allowed_ports":   [80, 443, 8443],
  "allowed_schemes": ["http", "https"],
  "denied_domains":  ["admin.example.com"],
  "denied_cidrs":    ["10.20.5.5/32"],
  "denied_ports":    [8080]
}
```

- `allowed_domains` and `allowed_cidrs`: at least one entry is required. Empty
  scope is rejected at creation/update and fails closed at the gate.
- Bare `example.com` matches **only the apex**. `*.example.com` matches any
  subdomain depth but **not** the apex. List both to cover both.
- IP-literal targets must fall inside an `allowed_cidrs` entry. CIDR targets
  must be **fully contained** in an allowed CIDR and must not overlap a denied
  CIDR.
- If `allowed_ports` is non-empty, the port must be known (URL default 80/443
  counts) and listed. If `allowed_schemes` is non-empty, the scheme must be
  known and listed.
- Denies always beat allows. The gate never resolves DNS (see threat model).
- URL parsing uses `net/url`; `http://allowed.com@evil.com` is judged as
  `evil.com`.

### Coverage (`asset_coverage` view)

`tested = true` iff at least one `anchors` row links the asset to a node of type
`fact` or `finding`. `findings_count` counts findings attached to those nodes;
`last_activity_at` is the newest anchored node. This keeps coverage auditable:
every “tested” asset has graph evidence. It is intentionally **not** derived
from tool-call volume.

### Evidence hashing

The hash covers the **stored** `jsonb` text, so it can be re-verified from the DB:

```sql
encode(sha256(convert_to(request::text,'UTF8') || decode('00','hex') || convert_to(response::text,'UTF8')), 'hex')
-- equals evidence.sha256
```

`size_bytes` is the byte length of that same concatenation. `request`/`response`
are arbitrary JSON objects; `jsonb` normalizes whitespace/key order, which is why
the hash is taken after storage, inside the same transaction.

### Secret storage

`llm_profiles.api_key_encrypted` is `nonce || AES-256-GCM(plaintext)` with AAD
`hackbot:llm_profile_api_key:v1` and a 32-byte key from
`HACKBOT_ENCRYPTION_KEY`. The API returns only `api_key_last4` and
`has_api_key`. Rotating the encryption key makes old keys undecryptable by
design (the API says so explicitly).

### Tool-call canonical form (what approval rules match)

| Tool shape | Canonical string |
|---|---|
| structured HTTP (`http_request`, `fetch`, …) | `METHOD URL` (method defaults to `GET` for HTTP tools) |
| shell (`bash`, `shell`, …) | the raw command line |
| anything else | `<tool_name> {<compact JSON>}` |

Rule match types:

- `string`: substring of the canonical string
- `regex`: RE2 match of the canonical string (invalid regex never matches)
- `argv_prefix`: token-prefix match against the canonical argv (shell tokens)
- `tool_pattern`: `path.Match` glob filter applied first (`*`, `http_*`)

Rules run in ascending `priority`; the first match wins. No match ⇒
`require_approval`. **The scope gate always runs before rules and cannot be
overridden by an auto-approve rule.**

Starter policy (migration `0004`, editable/deletable via API):

1. `deny-destructive-shell` (priority 10, regex) — `rm -rf`, `mkfs`, `dd if=`,
   `shutdown`, `reboot`, `wipefs`, `shred`, `halt`.
2. `auto-approve-http-read` (priority 100, regex) — `GET|HEAD|OPTIONS http(s)://…`
   (still scope-gated).

Shell `curl` is **not** auto-approved by this seed (only structured HTTP reads
are); add an `argv_prefix`/`regex` rule if the competition wants that.

---

## 4. Decision log (defaults chosen in phase 1)

| # | Decision | Alternative |
|---|---|---|
| 1 | UUID PKs | bigserial |
| 2 | `text`+`CHECK` enums | native Postgres enums |
| 3 | `info` severity included | start at `low` |
| 4 | `task.status` vocabulary above (incl. `awaiting_approval`) | fewer states |
| 5 | Bare domain = apex only; `*.domain` = subdomains | bare domain covers subdomains too |
| 6 | Port/scheme restrictions fail closed when unknown | ignore unknown port/scheme |
| 7 | `approvals.decision` includes `expired` | separate expiry table |
| 8 | Evidence stores raw JSON + derived hash/HTTP columns | raw only |
| 9 | API keys AES-GCM encrypted; never returned | plaintext column |
| 10 | Phase 1 single shared login; no users/RBAC tables | phase 5 adds `users`/roles (migration 0009) |
| 11 | Report PDF deferred (Markdown implemented) | PDF in phase 1 (now phase 3) |
| 12 | Gate denies CIDR targets wider than an allowed CIDR | trust operator-provided ranges |
| 13 | Default approval policy = human (except GET reads) | auto-approve recon tools |
| 14 | Tool target extraction is conservative (URL/host keys + shell tokens) | scan entire payload for hosts |

### Not in the schema (by design, this phase)

- Phase 1 had no `users`/`roles`/`tenants`; phase 5 adds `users`/roles and an audit log (see the phase 5 section).
- No raw packet/proxy blob store — evidence holds the HTTP envelope as JSON.
- No rate-pacing/scope-sync tables — explicit non-goals.
- No persisted SSE queue — the broker is in-process; REST is the source of truth.

---

## 5. Sign-off checklist (UI work starts after this)

- [ ] Additive tables (`approval_rules`, `task_messages`, `task_profiles`) are acceptable.
- [ ] Additive columns in §2 are acceptable.
- [ ] `info` severity and the status vocabularies in §1 match the UI's expectations.
- [ ] Domain wildcard semantics (bare = apex, `*.` = subdomains) are correct for the competition.
- [ ] Fail-closed port/scheme restrictions are acceptable.
- [ ] `asset_coverage` definition (anchored fact/finding) is the desired “tested” meaning.
- [ ] `approvals.decision = expired` is acceptable (janitor marks 30-min timeouts).
- [ ] Encrypted-only API keys + `last4` display is acceptable.
- [ ] Markdown-only report in phase 1 is acceptable; PDF is deferred to phase 3.
- [x] Phase 1 single shared login; phase 5 adds DB users/roles + audit (migration 0009).

Until sign-off, only backend/docs change. The Next.js app in `web/` is a
placeholder on purpose.

---

# Phase 2 additions (implemented, migration 0005/0006)

The phase-1 model above is unchanged except for the additive columns/tables
below. Nothing was renamed or dropped.

## Tables

| Table | Purpose | Columns |
|---|---|---|
| `llm_usage` | per-session token/turn accounting and budget checks | `id`, `task_id`, `session_id` UNIQUE, `tokens`, `turns`, `created_at` |

## Columns

| Column | Why |
|---|---|
| `tasks.max_workers` (1–8) | planner concurrency knob |
| `tasks.started_at`, `tasks.finished_at` | runner lifecycle |
| `sessions.intent_node_id` | worker → graph intent link for the UI/drill-down |
| `sessions.error` | failure reason surfaced in the console |
| `tool_calls.evidence_id` | direct link from an HTTP tool call to its evidence |
| `tool_calls.raw_event jsonb` | reserved for raw opencode event payloads |
| `approvals.decided_by_user` | JWT subject that made a human decision |
| `approval_rules.pattern_jsonb` | authoritative pattern: string for string/regex, array for argv_prefix |
| `approval_rules.auto_decision` | `approve` / `deny`; `NULL` + effect=require_approval is the legacy explicit pause |
| `approval_rules.created_by` | JWT subject or `system` |
| `llm_profiles.format` | CHECK now also allows `native` |

## Semantics changes

- `llm_profiles` with `format=native` has an empty `base_url` and a
  `provider/model` in `model`; opencode's own provider auth is used. This lets a
  deployment use an already-authenticated opencode (e.g. `opencode-go/...`)
  without copying credentials into Hackbot. No default profile is seeded.
- `approval_rules.argv_prefix` now accepts a jsonb array of 1–8 tokens and uses
  the strict single-simple-command matcher (no pipes/redirections/subshells/
  variable expansion/interpreters; flags ignored; separate flag values remain
  significant). Legacy text patterns are converted to arrays by migration 0005;
  legacy patterns containing flags are downgraded to `require_approval` rather
  than silently broadened.
- `approval_rules.auto_decision` is authoritative. The phase-1 `effect` column
  is retained for compatibility (`auto_approve`/`deny` map to approve/deny;
  `require_approval` maps to no auto-decision).
- `llm_usage` is upserted per session and recomputes `tasks.tokens_used/turns_used`
  idempotently. `0` task budgets mean unlimited.
- The internal plugin tools (`hackbot_submit_intents`,
  `hackbot_submit_worker_report`, `hackbot_record_finding`) are auto-approved by
  the `auto-approve-hackbot-internal` seed rule (priority 5). They are exempt
  from target extraction because they never touch the network; the gate still
  records their `tool_calls` and approvals.

## Phase 2 sign-off

- [ ] `native` profile format is acceptable (opencode owns provider auth).
- [ ] `max_workers` 1–8 is the desired concurrency range.
- [ ] Per-session `llm_usage` with 50k/10 default worker estimate is acceptable.
- [ ] `argv_prefix` strict semantics + flag-value caveat are acceptable.
- [ ] Internal plugin tools auto-approving by rule is acceptable.
- [ ] Evidence link on `tool_calls` is sufficient (no full proxy table).

---

# Phase 3 additions (migration 0007)

Additive only; phase 1/2 tables and semantics are unchanged.

| Object | Columns / purpose |
|---|---|
| `tasks.worker_rotation_enabled` | boolean; A,B,A,B worker assignment when true |
| `task_llm_profiles` | `(task_id, position)` PK, `llm_profile_id` FK, unique `(task_id, llm_profile_id)` — ordered worker list |
| `evidence.task_id` | nullable FK to tasks; new captures include it; legacy rows resolve via tool_calls/findings in list queries |
| `finding_retests` | `id`, `finding_id`, `session_id`, `verdict` (`still_reproducible`/`fixed`/`cannot_confirm`, nullable while running), `evidence_id`, `notes`, `status` (`running/completed/failed`), timestamps |
| `replays` | `id`, `task_id`, `evidence_id`, `finding_id`, `session_id`, `tool_call_id`, `status` (`running/pending_approval/completed/denied/failed`), `result_evidence_id`, `error`, timestamps |

Semantics:

- A task can have a fixed `task_profiles.worker` override (wins over the ordered
  list), an ordered `task_llm_profiles` list, or fall back to the task/default
  profile.
- `PUT /api/tasks/{id}/llm` replaces the role rows + ordered list + rotation flag
  atomically. The orchestrator reads the plan before each planner round, so an
  edit affects future dispatches and never interrupts an in-flight call.
- Replays create a separate evidence row (`replays.result_evidence_id`) after
  the normal gate decision; the original evidence is untouched.
- Retests are suggestions. `findings.status` is only changed by a human/API
  decision; a `fixed` retest verdict offers the change in the UI.
- The Traffic list resolves `evidence.task_id` when missing through linked
  `tool_calls`/`findings`, so pre-0007 captures remain visible.

Phase-3 sign-off checklist:

- [ ] Ordered worker list + fixed override + rotation semantics match operations.
- [ ] Retest verdict vocabulary and human-only fixed flip are correct.
- [ ] Replay rows/statuses and gate-enforced execution are acceptable.
- [ ] `evidence.task_id` / legacy fallback is the desired Traffic scoping.

---

# Phase 4 additions (migration 0008)

| Object | Purpose |
|---|---|
| `tasks.status` check adds **`stalled`** | terminal state for all-profile exhaustion / unrecoverable session failure |
| `tasks.error` (text, default `''`) | operator-readable final reason; UI task detail / Health |
| `sessions.llm_profile_id` (uuid FK, nullable) | attributes each session to the profile used, powering the per-profile health view |

`ReconcileOrphanRuns` updates tasks left in `running/planning/awaiting_approval`
to `stalled` with `server restarted while task was active; inspect logs and resume`,
and marks sessions left `starting/running` as failed. It runs once at boot.

Phase-4 sign-off checklist:
- [ ] `stalled` + `error` wording is acceptable for operators/judges.
- [ ] Profile health attribution via `sessions.llm_profile_id` is sufficient.
- [ ] Boot reconciliation (single-instance assumption) is acceptable.

---

# Phase 5 schema (migration 0009_phase5_workflows.sql)

Phase 5 is additive. No engine/gate tables changed semantics; new columns default
safely and legacy finding statuses remain valid.

## New tables

### users

| Column | Type | Notes |
|---|---|---|
| id | uuid PK | `gen_random_uuid()` |
| username | text unique | 1–120, trimmed |
| password_hash | text | bcrypt (cost 10) |
| role | text | `offense|dfir|blue|patch|admin` |
| enabled | boolean | default true |
| created_at / updated_at | timestamptz | `updated_at` trigger |

The bootstrap admin is upserted from `HACKBOT_AUTH_USERNAME`/password (or its
hash) at API construction, so existing phase-1 logins keep working. The last
enabled admin cannot be demoted/disabled/deleted.

### audit_log

`id, actor, role, method, path, status, resource_type, resource_id, remote,
detail jsonb, created_at`. Written by the authenticated mutating-request
middleware for successful writes; no request bodies/secrets. Indexed by
`created_at` and `(actor, created_at)`.

### campaigns

`id, name (1–200), objective, status active|objective_reached|closed,
created_by, created_at, updated_at`. `updated_at` trigger.

## Changed tables

| Table | Addition |
|---|---|
| tasks | `campaign_id uuid REFERENCES campaigns ON DELETE SET NULL`, `incident_notes text DEFAULT ''`; index `(campaign_id, created_at DESC)` |
| findings | `technique_ids jsonb DEFAULT '[]' CHECK array`, `incident_notes text DEFAULT ''`, `detected text DEFAULT 'unknown' CHECK yes|no|unknown`, `assigned_to text DEFAULT ''`; status CHECK adds `open, assigned, patched, retest_requested, verified_fixed, reopened` (legacy values kept); indexes on `assigned_to` and GIN `technique_ids` |
| exploration_nodes | `technique_ids jsonb DEFAULT '[]'`, `incident_notes text DEFAULT ''`, `detected text DEFAULT 'unknown'`; GIN technique index |
| approvals | `notified_at timestamptz` — one stale-approval webhook claim per pending approval |

## Enum vocabularies (mirrored in `internal/model`)

- `UserRoles = offense, dfir, blue, patch, admin`
- `CampaignStatuses = active, objective_reached, closed`
- `DetectedStates = yes, no, unknown`
- `FindingStatuses = unverified, verified, fixed, wont_fix, open, assigned,
  patched, retest_requested, verified_fixed, reopened`

## Semantics

- **Patch workflow:** patch may only `unverified|verified|open → assigned` and
  `assigned → patched`, plus `assigned_to`. Only a completed retest may set
  `verified_fixed`/`reopened`; the retest handler marks `retest_requested` and
  the retester completion applies the verdict. Patch self-certification is 403.
- **DFIR:** may write `tasks.incident_notes`, `findings.incident_notes`,
  `exploration_nodes.incident_notes`; everything else is read-only.
- **Blue:** may write `findings.detected` / `exploration_nodes.detected`; all
  findings/evidence responses are server-sanitized (`poc`, raw request/response
  removed). Coverage graph is read-only.
- **Audit:** every successful authenticated mutating API call inserts an
  `audit_log` row; actor/role come from JWT context.
- **Campaigns:** a task may belong to zero or one campaign; campaigns may span
  engagements. The kill-chain view derives stages from the static ATT&CK lookup;
  no live ATT&CK API.
- **Notifications:** `approvals.notified_at` makes stale-approval notification
  at-most-once per approval. Finding/campaign events are one webhook call each.

## Static ATT&CK bundle

`internal/attack/techniques.json` — 867 enterprise techniques/sub-techniques
(id, name, tactics), generated once from MITRE CTI and embedded. The Go package
adds a display `stage` from the first tactic. It is not a full ATT&CK database
and is never fetched at runtime.

## Phase 5 sign-off checklist

- [x] Role matrix enforced server-side and field-level (not just UI hiding).
- [x] Bootstrap admin + four non-admin role logins verified; last-admin guard.
- [x] Campaign spans two tasks/engagements with ≥3 ATT&CK techniques and a
      kill-chain UI timeline.
- [x] DFIR incident notes inline on task/finding; standalone campaign/task
      incident timeline exports.
- [x] Blue sanitized findings/traffic server-side; `detected` tri-state.
- [x] Patch status/assigned_to workflow; self-certification rejected; retest
      result moved the finding to `reopened`.
- [x] Finding/campaign/stale-approval webhook notifications tested with a stub.
- [x] Audit log written and queryable by admin/DFIR.
- [x] Engine/gate/driver semantics untouched.

---

# Phase 6 schema (migrations 0010/0011)

Phase 6 is additive. Existing scope/approval/evidence tables keep their
semantics; the gate gains risk metadata and task-level full-auto mode.

## 0010_phase6_tools_scope_mcp.sql

### tool_definitions

| Column | Type / notes |
|---|---|
| id | uuid PK |
| name / slug / opencode_name | display, stable slug, and the actual worker tool name (`hackbot_tool_*` or `hackbot_browser`); all unique where applicable |
| category | recon, web_probe, fuzzing, vuln_scan, injection, js_analysis, tls, misc |
| tier | 1/2/3; tier-3 rows are registered but disabled |
| binary_or_mcp | local_binary / mcp_server |
| invocation | jsonb command template (`{"command","args"}`) or `{"type":"builtin_browser"}` |
| requires_network | bool; target required by the dynamic tool schema |
| default_enabled | tier-1 true, tier-2/3 false |
| risk_tier | safe / needs_approval / destructive |
| note | operator-facing note (tier-3 not integrated, etc.) |

Seed: 42 definitions — 17 tier-1, 19 tier-2, 6 tier-3. Risk counts: 18 safe,
17 needs_approval, 7 destructive. Tier-1 includes httpx/katana/waymore/subjs/
JSA/xnLinkFinder/testssl (safe), ffuf/arjun/nuclei (needs_approval),
dalfox/sqlmap/ghauri/TInjA/commix/nomore403 (destructive), and Playwright
Browser (needs_approval).

### engagement_tool_settings

`(engagement_id, tool_id, enabled, updated_at)` PK `(engagement_id,tool_id)`.
Saving a toolset persists explicit true/false for every tier-1/2 definition so a
disabled default does not fall back to `default_enabled=true`. Tier-3 rows are
not selectable. `tasks.tool_ids` snapshots the effective list at task creation.

### tasks additions

- `approval_mode` — `manual` (default) | `auto`.
- `tool_ids` — jsonb array snapshot of enabled tool UUIDs.

### mcp_server_configs

`id, name unique, transport stdio|http|sse, connection jsonb, enabled,
allowed_agent_roles jsonb (planner|worker|reporter), risk_tier default
needs_approval, note, timestamps`. Enabled servers are merged into the
opencode `mcp` config only for allowed roles; custom MCP tool calls use the
normal gate and default to needs_approval.

## Scope JSON additions (no DDL)

`scope.Rules` accepts `allowed_path_prefixes` and `denied_path_prefixes`.
Prefixes may be absolute URLs (`https://host/path`) or `/path`; matching is
boundary-aware and denies always win. A target with an unknown path fails
closed when path prefixes are configured. Empty scope remains invalid
(default deny); task creation also compiles the scope and refuses empty/invalid
engagements.

## 0011_evidence_browser_source.sql

Replaces `evidence_source_check` with
`CHECK (source IN ('tool','proxy','manual','browser'))`. Playwright network
captures are normal evidence rows with the same SHA-256 and `evidence_id`
binding.

## Phase 6 sign-off checklist

- [x] Tool registry seeded with tier-1/2/3 and risk tiers; tier-3 disabled.
- [x] Per-engagement Toolset screen persists explicit enables/disables; new
      tasks snapshot the list; running tasks are immutable.
- [x] Dynamic worker tools + browser + MCP config are session-scoped; risk feeds
      the gate; safe/needs/destructive and auto/manual behavior verified.
- [x] Structured scope editor with bulk paste, inline validation, excludes
      section, empty-scope block and task asset preview.
- [x] URL path-prefix scope with deny precedence and browser scope-denial.
- [x] Light/dark CSS variables, persisted toggle; coverage/exploration graphs and
      evidence JSON verified in both themes.
- [x] Playwright browser tool with scope-gated actions and bindable network
      evidence (`source=browser`).
- [x] Custom MCP CRUD/test UI, worker-only merge, default needs_approval, first
      call held; echo test server.
- [x] Engine/gate/evidence logic otherwise unchanged.

## Phase 7 additions (migration 0012)

- `skills` — name, description, source (`builtin|imported|ai-generated`),
  markdown content, supporting `files jsonb`, timestamps; built-in
  `scope-first-triage` seed.
- `agent_definitions` — named saved custom agent: base role, system prompt,
  tool/skill ID arrays, optional LLM profile, creator, timestamps.
- `task_role_skills` — `(task_id, role, skill_id)` attachment join; role is
  planner/worker/reporter.
- `session_debug` — one row per session: exact system prompt, user prompt,
  tools JSON, skills JSON, model, created_at. Used by the task debug view.

Coverage completion is derived from the existing Phase 3 coverage data; no new
denominator table. `TaskDetail` exposes raw tested/total and percent.

## Phase 8c (migration 0016)

- `findings.principal_id` (nullable FK).
- `endpoints.host`, `endpoints.asset_id`, host-aware unique `(engagement_id,host,method,path)` after safe backfill.
- `endpoint_tests.principal_key` generated column and unique `(endpoint_id,vulnerability_class,principal_key)`; principal FK ON DELETE CASCADE.
- `principals.static_headers_encrypted`, `principals.token_storage_key`.

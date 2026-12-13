# Failure-mode audit (phase 4, written before fixes)

Scope: one Hackbot process, one Postgres, one opencode child per session, one UI
SSE client. The recording HTTP proxy is **not built** (phase 3 non-goal), so its
failure mode is "not applicable" and direct `hackbot_http_request` capture is the
only evidence path.

Status legend: **GAP** = current behavior fails the phase-4 requirement;
**MITIGATED** = existing behavior plus a phase-4 fix; **OK** = already bounded.

| Dependency / event | What the UI shows today | What the task does today | Required outcome | Status |
|---|---|---|---|---|
| opencode hangs forever / stops emitting events | Task stays `running`; session tree shows `running`; live event panel freezes; no heartbeat | Driver sets a timeout value but **never applies it**; child can run until the task is manually stopped | Kill the whole process group at the session/planner timeout and surface a failed session | **FIXED (phase-4 verification)** |
| opencode crashes / binary missing / callback API unreachable | Session `failed` in the tree; task often `failed` | Driver returns an error; planner aborts the task; worker error currently returns to the loop, which can still finish `completed` with no useful work | Failed session bounded; planner tries the next profile/continues where applicable; workers fail over; task reaches a clear terminal state | **FIXED (phase-4 verification)** |
| LLM profile returns 429/quota/auth mid-task | Session error appears only after the child exits; task may remain `running` while retries are silent | Planner has no failover and fails the task. Worker failover exists only when rotation is **off**; rotation picks one profile and gives up. All-profile failure can still end `completed` | Retry/fail over through the task chain; if every profile fails, terminal `stalled` with `no available LLM profile` reason visible in the UI | **FIXED (phase-4 verification)** |
| every LLM profile disabled/deleted/undecryptable | Task may fail with a terse error; no profile health view | `workerPlan` returns an error and `finishTask(failed)`; no human-readable reason stored | Clear terminal reason and operator health status | **FIXED (phase-4 verification)** |
| Postgres connection dropped mid-write | API returns 500; UI action shows an error; running task may look frozen | pgxpool reconnects on later queries, but the failing write is not retried. `finishTask` can also fail and leave a task `running` forever | Retry transient store operations with bounded backoff; reconcile orphaned runs at boot; no silently stranded task | **FIXED (phase-4 verification)** |
| Postgres down during SSE/read | SSE stays open (no DB per event); REST 5xx; UI shows error | Task/writer continues until it needs DB; UI can reconnect | UI reconnects/retries; operator health marks DB degraded | **MITIGATED (health endpoint + UI error)** |
| SSE network blip / slow client | Browser reconnects; broker has no event IDs and drops when a subscriber buffer fills | Events are fanned out non-blocking; reconnect can duplicate the hello and miss events | Monotonic event IDs + bounded replay buffer + `last_event_id` resume; no duplicate/skip for buffered events | **FIXED (phase-4 verification)** |
| SSE client buffer overflow | Some events disappear; REST is the only recovery | Broker drops event for that subscriber | Replay from last ID on reconnect; REST remains source of truth | **FIXED (phase-4 verification)** |
| LLM profile connection test / fetch-models timeout | UI button spins/errors with provider text; profile stays unchanged | Bounded HTTP client (20 s) / tests show raw error | Keep; add no silent failures | OK |
| approval gate API (plugin callback) unavailable | Pending/auto-approved rows may be missing; session error in the tree | Plugin `fetch` has no retry; exception aborts the session; gate cannot record the row | Bounded client retry on transient transport/5xx; clear session failure if the gate never recovers | **FIXED (phase-4 verification)** |
| approval human never decides | Pending row + SSE; task `running`/worker blocked | Plugin waits up to `HACKBOT_APPROVAL_TIMEOUT_MS` (30 min); janitor expires approvals every 30 s | Task reaches a bounded `stalled`/failed state explaining approval timeout; no indefinite `running` | **FIXED (phase-4 verification)** |
| replay/retest API self-call fails | Replay row `failed` with error; retest row `failed`/`cannot_confirm` | Executor updates replay; retester session error is recorded | Bounded and human-readable; no auto status flips | OK (verify) |
| evidence capture API down | Tool call finishes as `failed`; no evidence row | Plugin throws after the tool call; finding requiring evidence is rejected | Session error visible; no false finding; replay/evidence REST fetch works after recovery | MITIGATED |
| LLM/session budget exhausted | Session/task budget bars; task stops planning | Planner stops; worker budget checks cancel session with `ErrBudgetExceeded` | Terminal state/reason; no runaway tokens | OK |
| UI backend slow (>seconds) | Loading states exist on lists/details; live screens use SSE | Request remains pending; no spinner-less hang on the screens audited in phase 3 | Keep loading/empty/error states; show heartbeat for workers | OK + heartbeat |
| rate-limited target / no tool calls for a while | Live panel can look frozen although the task is working | No periodic task/session event unless a tool call occurs | Per-session heartbeat SSE and UI "last heartbeat" | **FIXED (phase-4 verification)** |
| recording proxy | N/A (not built) | N/A | Document non-goal; direct capture only | N/A |

## Concrete acceptance probes for this phase

1. Start a task against a fake opencode that sleeps forever; confirm the session
   is killed at the configured timeout, the task reaches `stalled`/`failed` with a
   reason, and no child process remains.
2. Start a task whose worker profile returns 429/rate-limit; confirm it tries the
   next profile, and if all fail the task becomes `stalled` with a readable reason.
3. Kill Postgres during a task, restart it, and confirm the task/session/tool-call
   writes recover or the task is reconciled to a terminal state; no row is lost.
4. Drop/reconnect the task SSE stream; confirm no duplicate or missing buffered
   events and the UI resumes from `last_event_id`.

## Phase-4 verification results

| Probe | Result |
|---|---|
| Fake opencode sleeps past the driver timeout | Session killed at the configured timeout; `stalled`/failed task, no process left (`TestCLIRunnerTimeoutKillsSession` + task probe). |
| Worker profile returns 429 | Failed task/probe completed via the next profile: `fake/fail` failed, `fake/ok` completed. |
| All worker profiles 429 | Task reached `stalled` with `no available LLM profile for worker: ... 429 ...`; Health showed profile error rate. |
| Postgres stopped immediately mid-worker, restarted ~2 s later | Worker task completed; task/session/usage rows intact. A gate write issued during the outage returned `auto_approved` after restart; its tool-call row was present. |
| SSE disconnect/reconnect | Reconnect with `last_event_id=56` replayed only IDs 57–60 and included `session.heartbeat`; no duplicate/skip in the buffered window. |
| opencode process kill via task Stop | Process group (shell + `sleep` child) gone; task `cancelled`, session `cancelled`. |
| All profiles invalid/disabled | Task `stalled` with a readable profile reason, not `running`. |
| Demo seed on a clean database | Engagement/task/findings/evidence/graph/rules/approvals rendered across the UI; report 4,985 bytes with evidence and chain. |

Residual, documented limits: the log ring resets on restart; SSE replay is
single-process and bounded at 2,000 events; the plugin's gate callback has no
client-side retry (the server has bounded store retries); a server crash can
orphan an opencode process because the child is in its own process group, and the
boot reconciler marks the task stalled but does not kill a reparented child.
Operators should stop tasks before restarting the server.

## Phase 5 failure modes and probes

| Failure | Behavior / mitigation | Probe |
|---|---|---|
| Role token outlives a role/disable change | JWTs carry the role until expiry; disabling a user blocks new logins but does not revoke an already-issued token. Shorten TTL/rotate JWT secret if needed. | Log in, disable the user, replay the old token: it remains valid until expiry (documented). |
| UI hides a button but API is called directly | Route matrix + field checks return 403. | Blue/DFIR/patch probes in `ACCEPTANCE_PHASE5.md` all PASS. |
| Blue sees raw exploit/evidence | Server sanitization removes `poc` and evidence request/response for blue; `sanitized=1` is opt-in elsewhere. | Direct blue GET finding/evidence: `poc={}`, `request={}`. |
| Patch self-certifies a fix | Patch cannot set `verified_fixed`/`reopened`; retester completion applies only when `retest_requested`. | Patch `verified_fixed` → 403; real retest `still_reproducible` → `reopened`. |
| Retest result lost/raced | Status is applied only if the finding is still `retest_requested`; otherwise the retest row remains for inspection. | Retest history/UI + `finding_retests` row. |
| Notification webhook down | One POST per event, no retry; the request handler does not block on a slow webhook beyond the 10 s client timeout. Stale approval is marked notified when claimed. | Stub receiver captured finding/campaign/approval events; remove URL to disable. |
| Audit insert fails | The write still succeeds; a warning is logged (audit is not a transaction boundary). | Stop DB briefly; API write may fail anyway; audit best-effort documented. |
| Campaign with no tasks/tags | Campaign detail is empty; UI shows empty states; timeline has no cards. | Create empty campaign; kill-chain renders zero cards. |
| Static ATT&CK bundle stale | Bundle is generated once; no live updates. Regenerate `internal/attack/techniques.json` from MITRE CTI to refresh. | `GET /api/attack/techniques` total=867. |
| Last admin removed | API rejects demote/disable/delete when it would leave zero enabled admins. | Update/delete the last admin → 400/validation. |
| Role users forgotten after DB reset | Bootstrap admin is recreated at boot; role users must be recreated in Users or by API. | Fresh DB + admin login + Users page. |

## Phase 6 failure modes and probes

| Failure | Behavior / mitigation | Probe |
|---|---|---|
| Empty scope | Engagement/task creation rejects; UI warning; no allow-all. | Create with no include rows → 400/validation; task create refuses. |
| Scope path prefix ambiguity | Excludes checked first; boundary-aware match; unknown path fails closed. | Browser navigate to excluded `/admin` → 403. |
| Toolset default fallback | Explicit false rows persisted for all tier-1/2; task snapshot. | Save only Playwright; task `tool_ids` length 1. |
| Safe tool pauses | Safe auto-approves in manual mode. | `hackbot_tool_httpx` → 200 auto_approved. |
| Destructive tool auto-approved by broad rule | Destructive forces human in manual mode. | `hackbot_tool_sqlmap` → 202 pending. |
| Full auto bypasses scope | Auto skips approval only; scope gate runs first. | Auto task; out-of-scope target → 403. |
| Browser tool bypassed by curl/shell | Browser-only toolset suppresses core HTTP/shell. | Session registry tools=1; browser task used `hackbot_browser`. |
| Browser bridge down | Tool returns a bridge error; no silent fallback. | Stop bridge; browser action fails. |
| Browser evidence rejected | `evidence.source` includes browser (0011); plugin posts source browser. | Bound login POST evidence; source browser. |
| MCP server default trust | Default needs_approval; custom tool call pending. | `internal-echo_echo` gate → 202. |
| MCP server on wrong roles | Merge only for `allowed_agent_roles`; planner preview empty. | Worker config mcp entry; planner none. |
| Tier-3 accidentally enabled | Backend filters tier<=2; UI disables tier-3. | Toolset PUT tier-3 ignored; checkbox disabled. |
| Theme illegible graph/code | Graph/JSON use CSS variables; both variants checked. | Coverage/exploration/evidence computed colors. |
| Local binary missing | Tool returns execution error; no auto-install. | Call a tool with missing binary. |

## Phase 7 failure modes and probes

| Event | Behavior | Probe |
|---|---|---|
| SSE reconnect | Hook reconnects without remounting the page tree; state retained | Drop/reconnect stream; task-detail DOM stays mounted |
| SSE + poll | Poll only runs when stream is disconnected | Count polling requests while SSE connected; only SSE |
| Empty/failed API refresh | `useApi` keeps previous data; error shown; no Loading swap | Tick while network slow; cards remain |
| Helper LLM unavailable | Deterministic read/draft fallback; engine label tells the operator | Stop opencode; helper still answers drafts |
| Helper attempts action | No action tools; no save endpoints called | Drafts do not change counts until explicit save |
| Skill attached but not loaded | Session debug exposes exact prompt/tools/skills | Attach skill; start new session; check debug |
| New asset mid-task | Coverage denominator grows; inline note quantifies change | Add asset + task event; see note and raw counts |
| Budget near ceiling | Task detail shows headroom; operator can raise mid-run | PATCH budget; verify new ceiling in detail |
| Stale container env | Source `.env` can differ from a running container | Inspect `docker inspect` env; recreate app container |

## Phase 8a scope-gate probes

| Event | Behavior | Probe |
|---|---|---|
| Browser redirect to out-of-scope host | Route aborts; post-action URL check fails; audit row + SSE | Lab `/escape` → 18082; expect `ok=false`, `scope_blocked` row |
| Click opens out-of-scope host | Context route aborts; action returns `ok=false` with blocked URL | Lab `/escape-click`; expect blocked row |
| Browser scope callback down | Bridge aborts HTTP(S) requests (fail closed) | Stop API; browser action fails |
| Full-auto opaque script | Auto-approved; no prompt (scope gate only sees parseable targets) | `python3 poc.py` on full-auto task → 200 auto |
| Interpreter with in-scope-looking arg | Auto-approved in full-auto; human in semi/manual | `python3 poc.py http://in-scope/` → 200 auto on full-auto |
| Explicit deny rule on full-auto | Bypassed by design; scope still authoritative | deny rule + in-scope tool call on full-auto → 200 auto |
| Parsed simple in-scope command | Normal full-auto/rule behavior | `curl http://in-scope/` → 200 auto |

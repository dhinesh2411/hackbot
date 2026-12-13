# opencode agent configs — planner / worker / reporter

**Status:** implemented in phase 2. **No default model or provider is seeded.**
A task must reference an enabled `llm_profiles` row; otherwise `POST /api/tasks/{id}/start`
fails with `task has no llm_profile for role …`. This is deliberate: DeepSeek
v4.1-flash (or any OpenAI-compatible endpoint) is not wired in as a default.

Confirm these configs before pointing production workers at a paid provider.

## How model/provider is resolved

```
task_profiles(task, role)  ──▶  llm_profiles row  ──▶  opencode agent config
        │ fallback
        └── tasks.llm_profile_id
```

| `llm_profiles.format` | What is rendered | Auth |
|---|---|---|
| `native` | no provider block; the agent model is `profile.model` (must be `provider/model`, e.g. `google/gemini-2.5-flash-lite` or `opencode-go/deepseek-v4.1-flash`) | opencode's own configured provider (real `$HOME` data/keyring) |
| `anthropic` | provider `hb_<slug>_<id8>` with `npm: @ai-sdk/anthropic` | decrypted `api_key_encrypted` in the 0600 config, or opencode auth if empty |
| `openai` | provider `hb_…` with `npm: @ai-sdk/openai` | same |
| `openai-compatible` | provider `hb_…` with `npm: @ai-sdk/openai-compatible`, `options.baseURL`, `options.apiKey` | same; local relays may have no key |

`native` was added in migration 0005 so a deployment can use opencode's own
provider auth without copying provider credentials into Hackbot. `base_url` must be
empty for native profiles.

## Role boundaries (enforced by opencode permissions)

Every agent starts from **default deny** and gets only its plugin tools:

| Role | Allowed tools | Steps | Network |
|---|---|---|---|
| `planner` | `hackbot_submit_intents` | 20 | none |
| `worker` | `hackbot_http_request`, `hackbot_run_command`, `hackbot_record_finding`, `hackbot_list_findings`, `hackbot_oob`, `hackbot_h1_search`, `hackbot_submit_worker_report` | 40 | only through the gate |
| `reporter` | none (not run by the phase-2 loop; config/preview only) | 10 | none |

The permission object is rendered with `"*": "deny"`, then exact tool allows.
`execute` (Code Mode's JS runtime, which has its own `fetch`) and all built-in
`bash`/`webfetch`/`read`/`edit`/… tools are denied. Go sorts map keys, so `*`
precedes the explicit allows and opencode's last-match-wins permission lookup
keeps them. This was verified against opencode 2.1.2 with a real model: the
worker saw exactly the four gated tools.

## Example rendered worker config (redacted)

The API exposes the exact config for review:

```bash
curl -s -H "Authorization: Bearer $TOKEN" \
  "localhost:8080/api/tasks/$TASK/opencode-config?role=worker" | jq .
```

Shape (API keys are always `***` in previews):

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "agent": {
    "worker": {
      "mode": "all",
      "model": "opencode-go/deepseek-v4.1-flash",
      "steps": 40,
      "prompt": "You are the Hackbot worker. …",
      "permission": {
        "*": "deny",
        "bash": "deny", "webfetch": "deny", "execute": "deny",
        "read": "deny", "edit": "deny", "task": "deny",
        "hackbot_http_request": "allow",
        "hackbot_run_command": "allow",
        "hackbot_record_finding": "allow",
        "hackbot_submit_worker_report": "allow"
      }
    }
  }
  // provider: { "hb_<slug>_<id8>": { "npm": "...", "options": { "apiKey": "***" }, "models": {…} } }
}
```

The planner config has only `hackbot_submit_intents`. The reporter role has no
tools for the planning loop. Phase 3 retests run a **reporter-labelled session
with the worker toolset** (see below) so they can replay the stored proof; they
cannot submit intents and do not change the finding status themselves.

## Gating plugin

`.opencode/plugins/hackbot/index.js` (embedded from
`internal/opencode/plugin/hackbot.js`) runs in the opencode server and registers
native tools (`options.codemode:false`) plus `execute.before/after` hooks. Every
tool action calls `POST /api/tasks/{id}/tool-calls` **before** touching the
network or a shell:

- scope gate first; out-of-scope calls are denied by `system`, never offered to a human;
- matching rules auto-approve/deny; otherwise the tool call blocks while the
  plugin polls the approval until a human decides;
- `hackbot_http_request` stores the literal request/response as `evidence` and
  returns `evidence_id`; `hackbot_record_finding` requires evidence for
  high/critical (configurable by `HACKBOT_FINDING_EVIDENCE_THRESHOLD`).

The plugin's shell execution gets a sanitized env (no JWT/provider keys, `HOME`
= session workspace), a timeout, and a process-group kill. The opencode process
itself uses the real `HOME` for native provider auth but an isolated
`XDG_CONFIG_HOME` so the user's global agents/MCPs/instructions are not loaded.

## Confirmation checklist

- [ ] Planner model/provider: `________________` (currently from `task_profiles.planner` / task default).
- [ ] Worker model/provider: `________________` (currently from `task_profiles.worker` / task default).
- [ ] Reporter model/provider: `________________` (config preview only).
- [ ] Native profile or explicit OpenAI-compatible provider (base URL + key)?
- [ ] Role tool boundaries above are acceptable (planner cannot execute, worker cannot submit intents, reporter has no tools).
- [ ] `HACKBOT_FINDING_EVIDENCE_THRESHOLD` value (`high` by default).
- [ ] No default model is desired (current behaviour) vs seeding a default profile.

## Phase-2 acceptance run

A real lab task was run with an **explicitly created native test profile**
(`opencode-go/deepseek-v4.1-flash`); nothing was added to the repository defaults.
Results are in [ACCEPTANCE_PHASE2.md](ACCEPTANCE_PHASE2.md).


## Phase 3: multi-LLM assignment, retest and replay

- **Task LLM assignment** (`GET/PUT /api/tasks/{id}/llm`): planner/worker/reporter
  role rows (`task_profiles`) plus an ordered `task_llm_profiles` worker list and
  `tasks.worker_rotation_enabled`. A fixed `task_profiles.worker` overrides the
  list. Rotation on = A,B,A,B by intent index; off = ordered failover (primary,
  then next on session failure). The orchestrator reads the assignment before
  each planner round, so a PUT edits future dispatches without interrupting an
  in-flight call. The UI exposes this on Tasks → Detail → LLM config; Agents
  shows the resolved roles and can set the fixed worker/rotation.
- **Retester:** `POST /api/findings/{id}/retest` creates a session row with
  `agent_role=reporter` but runs `--agent worker` (the proven gated toolset),
  using the task's worker/default profile. Prompt: replay the stored request via
  `hackbot_http_request`, compare, then call `hackbot_submit_worker_report` once
  with a fact `retest_verdict: still_reproducible|fixed|cannot_confirm` and the
  new `evidence_id`. The manager records `finding_retests`; the finding status
  is untouched. The UI only offers "Mark fixed" after a `fixed` verdict and a
  human confirm.
- **Replay:** server-side executor for stored traffic; it creates a normal
  `hackbot_http_request` tool call (scope + rules + human approval as usual) and
  only then sends the HTTP request, storing fresh evidence. Do not add a bypass.
- **UI/graphs:** React Flow + dagre; reports Markdown-only. SSE uses
  `access_token` and reconnects client-side.

Phase-3 acceptance results and screenshots are in
[ACCEPTANCE_PHASE3.md](ACCEPTANCE_PHASE3.md).


## Phase 4: bounded sessions, failover, heartbeat

- **Timeout:** `HACKBOT_SESSION_TIMEOUT`/`HACKBOT_PLANNER_TIMEOUT` are applied by
  the driver as a context deadline. On deadline the process group is SIGKILLed
  and the session ends failed with `opencode session timed out after …`. A
  planner/worker profile that times out is tried next if the chain has another
  profile; all profiles exhausted ⇒ task `stalled` + reason.
- **Chain order:** planner/reporter = explicit role → task default → ordered
  worker list; worker = fixed role (one) → ordered list → default. Rotation
  selects the start index per intent, but a failed worker still fails over
  through the rest of the list. The task's `error` is human-readable and shown
  in the UI/Health.
- **Heartbeat:** the orchestrator publishes `session.heartbeat` every 10 s for
  each active session, independent of tool calls. The task detail shows the age;
  the target can be slow without the UI looking frozen.
- **Retest/replay:** replay is gate-first; retest is a reporter-labelled
  worker-toolset session. Phase 5 permits the retester completion to change a
  finding only when it is `retest_requested` (`fixed → verified_fixed`,
  `still_reproducible → reopened`); patch cannot self-certify and other retests
  leave status unchanged. Profile failover applies to the task's planner/worker
  chain, not to replay.
- **Runbook:** see `docs/RUNBOOK.md` for LLM profile selection, chain setup,
  approval patterns, kill/pause and outage recovery.

## Phase 6 — registry tools, browser and MCP

- The worker plugin receives `HACKBOT_AGENT_ROLE=worker`,
  `HACKBOT_TOOLS_JSON` (enabled task snapshot) and the browser bridge env. It
  registers one dynamic `hackbot_tool_<slug>` per local registry definition and
  `hackbot_browser` when the Playwright row is enabled and the bridge URL is set.
  Every dynamic/browser execute calls the normal gate before acting.
- Local tool input is `{target,args}`; the invocation template is rendered with
  `{{target}}`. Missing binaries are execution errors; no installer.
- Browser input is
  `{action,url,selector,value,text,full_page,timeout_ms}` with actions navigate/
  screenshot/get_dom_text/click/fill/wait_for/get_console_logs/
  get_network_requests. `navigate` gates the new URL; click/fill/read gate the
  current page URL. Browser-only toolsets suppress core HTTP/shell tools.
- MCP servers are merged into `opencode.json` `mcp` only for the session role
  listed in `allowed_agent_roles`; worker sessions get `"*": "allow"` plus
  built-in denies, and the plugin `execute.before` hook gates every MCP tool.
  Default MCP risk is needs_approval.
- No default model/provider; keep the plugin the only tool path. Do not add a
  direct browser/MCP execution path that skips the gate or evidence capture.

## Phase 8c

Tasks linked to a red-team activity receive the activity objective, ROE and
phase/ATT&CK/tool plan in their session prompt; findings and nodes should be
tagged with the technique being executed. Workers can search the bundled
red-team arsenal with `hackbot_redteam_arsenal` and fetch an authorized runbook
with `hackbot_redteam_playbook`; both are read-only internal tools. In Human and Semi-human modes a task
cannot start until its activity is active. In Full auto mode a linked
draft/approved/paused activity is promoted to active automatically (with a
system authorization reference and a default phase plan if missing); scope is
still enforced by the gate. A task role can also carry a saved custom agent (`task_agents`): its prompt is
appended, its tool IDs are intersected with the task tool snapshot, and its
skills are added at session start. The task approval mode and scope gate still
control every call. Workers additionally receive gated `hackbot_endpoint_import`, `hackbot_verify_finding`, the read-only `hackbot_list_findings` (task finding UUIDs/statuses for verification), `hackbot_oob` (HTTP callbacks) and `hackbot_h1_search` (disclosed-report duplicate pre-check). Every call uses `gate()`/`finish()`; planners/reporters do not receive write/verify tools. `hackbot_record_finding` includes endpoint/method/path/param/vulnerability_class and always sends tool_call/session IDs. Registry httpx/katana/nuclei JSONL output is imported after successful runs without failing the tool on ingest errors.

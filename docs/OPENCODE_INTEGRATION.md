# opencode integration plan (phase 2)

> **Phase 2 implemented this with an opencode plugin, not an MCP gateway.**
> The plugin registers native gated tools and blocks every call on the Hackbot
> approval API. The MCP-gateway design below is retained as an alternative for
> future deployments. See [OPENCODE_AGENTS.md](OPENCODE_AGENTS.md) for the
> configs and [ACCEPTANCE_PHASE2.md](ACCEPTANCE_PHASE2.md) for the live run.

## Principle

Hackbot does **not** implement a model-provider router. Every LLM call runs in an
opencode session. Hackbot stores provider credentials in `llm_profiles`, renders
them into opencode's own config format, and invokes opencode per task. opencode
handles providers, streaming, tools and context.

## Implemented in phase 2

| Piece | Location |
|---|---|
| config renderer (providers + 3 agents + default-deny permissions) | `internal/opencode/config.go` |
| isolated workspace (`XDG_CONFIG_HOME`, 0600 config, plugin, output dir) | `internal/opencode/workspace.go` |
| CLI driver (`opencode run --standalone --format json`), event parser, timeout/budget kill | `internal/opencode/driver.go` |
| gating plugin (native `hackbot_*` tools + `execute.before/after`) | `internal/opencode/plugin/hackbot.js` |
| planner/worker loop, graph writeback, usage/budgets | `internal/orchestrator/` |
| start/stop/usage/config-preview API + minimal console | `internal/httpapi/` |
| `native` llm_profile format (opencode owns provider auth) | migration 0005 |

The production path uses a **real** `opencode` process; the deterministic
integration test substitutes a scripted runner. No MCP server is required.

## Topology

```
Hackbot task
  └── planner session (primary)  ── emits intents (JSON)
        ├── worker session 1 (intent A)  ── tools go through the gate
        ├── worker session 2 (intent B)
        └── …
  └── reporter session            ── reads graph/findings, drafts the report
```

- Sessions are separate opencode runs with their own working directory.
- Workers are not opencode “subagents” of the planner: the orchestrator creates
  a Hackbot `sessions` row per worker and dispatches it explicitly. This keeps
  budgets, approvals and retries per intent, and avoids one giant context.
- `sessions.parent_session_id` points at the planner row, giving the UI its tree.
- The reporter never touches targets; it only reads Hackbot data and writes the
  report draft (the exporter remains server-side).

## Model/profile mapping

`task_profiles` (or `tasks.llm_profile_id` as fallback) selects a profile per
role. Each `llm_profiles` row becomes an opencode provider entry:

| Hackbot `llm_profiles` | opencode config |
|---|---|
| `name` | provider id `hb_<slug(name)>` + display name |
| `format=anthropic` | `@ai-sdk/anthropic` package / built-in anthropic |
| `format=openai` | `@ai-sdk/openai` package |
| `format=openai-compatible` | `@ai-sdk/openai-compatible` + `options.baseURL` |
| `model` | key in the provider's `models` map |
| `api_key_encrypted` | **never written to disk**; decrypted into an env var referenced as `{env:…}` |
| `extra_headers` | provider `headers` (or request body, if the provider needs it) |
| `enabled=false` | excluded from generated config; tasks referencing it are rejected |

Agent `model` = `<provider-id>/<model>`, e.g. `hb_deepseek/deepseek-v4.1-flash`.
The phase-2 renderer pins the installed opencode version and emits the shape its
schema accepts. Local opencode 2.0.x accepts the legacy `provider` map:

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "provider": {
    "hb_deepseek": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "Hackbot: local deepseek",
      "options": {
        "baseURL": "http://127.0.0.1:11434/v1",
        "apiKey": "{env:HACKBOT_LLM_KEY_HB_DEEPSEEK}"
      },
      "models": {
        "deepseek-v4.1-flash": { "name": "DeepSeek v4.1 Flash" }
      }
    }
  },
  "agent": {
    "planner": {
      "mode": "primary",
      "model": "hb_deepseek/deepseek-v4.1-flash",
      "prompt": "{file:./prompts/planner.md}",
      "permission": { "bash": "deny", "webfetch": "deny", "edit": "deny" }
    },
    "worker": {
      "mode": "subagent",
      "model": "hb_deepseek/deepseek-v4.1-flash",
      "prompt": "{file:./prompts/worker.md}",
      "permission": { "bash": "deny", "webfetch": "deny", "edit": "allow" }
    },
    "reporter": {
      "mode": "subagent",
      "model": "hb_deepseek/deepseek-v4.1-flash",
      "prompt": "{file:./prompts/reporter.md}",
      "permission": { "bash": "deny", "webfetch": "deny", "edit": "allow" }
    }
  }
}
```

Newer opencode schemas also expose `providers` with `package`/`settings`; the
renderer should prefer the non-deprecated form when the installed version
supports it. Validate both with a golden-config test per pinned version.

### Config generation and secrets

For each session the implemented driver:

1. Creates `$HACKBOT_WORKDIR/<task-id>/<session-id>/` with mode `0700`.
2. Writes `opencode.json` mode `0600` under `<session>/config/opencode/`, with the
   role's system prompt inline and **default-deny** permissions.
3. Writes `.opencode/plugins/hackbot/index.js` (the gating plugin) and an
   `output/` directory.
4. Runs opencode with `XDG_CONFIG_HOME` pointing at `<session>/config` so the
   operator's global agents/MCPs are not loaded, while `HOME` stays real so
   `native` profiles can use opencode's existing provider auth. Custom-provider
   keys are written literally into the 0600 config (no `{env:…}` dependency) and
   the whole tree is removed after the session.
5. Passes only a minimal environment to the child: `PATH`, locale, the real
   `HOME`, the isolated `XDG_CONFIG_HOME`, provider env allowlist, and the
   plugin's `HACKBOT_*` variables. Hackbot's JWT secret, encryption key, DB URL
   and admin password are never included.

The plugin's `run_command` child gets a further sanitized env (no API token or
provider keys, `HOME` = workspace) and a process-group kill on timeout/stop.

## Invocation

Headless, one process per session (simplest isolation):

```bash
opencode run \
  --standalone \
  --agent planner \
  --model hb_deepseek/deepseek-v4.1-flash \
  --format json \
  --title "hackbot <task> planner" \
  "<goal + scope summary + intents contract>"
```

Confirmed on the local CLI: `run` supports `--agent`, `--model`,
`--format json`, `--session`, `--fork`, `--file`, `--title`, `--standalone`.
`serve` exposes the v2 HTTP API (`--hostname`, `--port`) for the SDK path.

- Parse stdout as newline-delimited JSON events; stderr is logs.
- Store opencode's session id on `sessions.opencode_session_id`.
- Continue a session with `--session <id>` (planner HITL, follow-up turns).
- For higher concurrency, switch to one `opencode serve` per host and the SDK;
  the `Client` interface already abstracts both.

The eventual command path must use `exec.CommandContext` with an argv slice (no
shell), a per-session timeout, a capped output buffer, and process-group kill on
cancellation.

## Interception: make the gate unavoidable (implemented)

The plugin is both the tool provider and the gate:

1. **Native gated tools.** With `options.codemode:false`, the plugin adds:
   `hackbot_http_request`, `hackbot_run_command`, `hackbot_record_finding`,
   `hackbot_submit_intents`, `hackbot_submit_worker_report`. These appear in the
   model's native tool list (verified in opencode 2.1.2).
2. **Default-deny permissions.** Each agent config starts from `"*": "deny"` and
   allows only its role's exact tools. Built-in `bash`, `webfetch`, `read`,
   `edit`, `task`, and Code Mode's `execute` (which has its own `fetch`) are
   denied. A worker therefore has no network path except the plugin.
3. **Gate before execution.** Every plugin tool calls
   `POST /api/tasks/{id}/tool-calls` first. On 202 the plugin blocks (polls
   `/api/approvals/{id}`) until a human decides; on 403 it returns a tool error
   to the model. The gate persists `tool_calls` before any execution. If the gate
   is unreachable, the plugin fails closed.
4. **HTTP evidence.** `hackbot_http_request` executes the literal request (no
   redirects), captures request/response up to 256 KiB, stores evidence via
   `POST /api/evidence`, returns `evidence_id`, and PATCHes the tool call result
   with the evidence link.
5. **Defense in depth.** `execute.before/after` hooks mirror any non-`hackbot_`
   tool through the gate; in the current config those tools are denied, so this
   catches future additions/misconfiguration.

The MCP-gateway design (a local MCP server exposing the same two tools) remains
an alternative for deployments that need Code Mode or a separate executor. It
is not used in phase 2. Never run workers with `--auto`; it would auto-approve
opencode's own permissions.

## Event → database mapping

| opencode event | Hackbot write |
|---|---|
| session created | `sessions.opencode_session_id`, `status=running` |
| assistant text | `task_messages` (`role=agent`) + SSE `message.created` |
| tool proposed (`bash`, `webfetch`, MCP) | `tool_calls` via the gate (input, target, scope verdict) |
| tool finished | `tool_calls.output/status`, `finished_at`; evidence for HTTP |
| token usage | `tasks.tokens_used += …`; stop at `budget_tokens` |
| turn boundary | `tasks.turns_used += 1`; stop at `budget_turns` |
| session end/error | `sessions.status`, `ended_at`; task `completed`/`failed` |

Normalize into `internal/opencode.Event` and have one writer per mapping so the
UI can trust the DB. Keep the raw event in `tool_calls.output` only when it is
small; otherwise persist a summary and a hash.

## Planner / worker / reporter contracts

**Planner** (no network tools):
- Input: goal, scope summary (allowed/denied hosts + ports), current assets,
  budget, prior facts.
- Output: strict JSON `{"intents":[{"title","rationale","targets","tool_hints"}]}`.
- Orchestrator validates every proposed target against scope *before* creating
  worker sessions; creates `intent` nodes and `spawns` edges.
- Planner never receives an approval; it cannot execute.

**Worker**:
- Prompt: one intent, the in-scope assets, the budget, and the gate contract
  (“all actions go through `hackbot_http_request` / `hackbot_run_command`; the
  gate may pause for a human”).
- Output: facts (with asset anchors), hints, and findings with evidence ids.
- On budget exhaustion or repeated gate denials, stop and mark the intent
  `failed` with a `hint` node.

**Reporter**:
- Input: graph + findings (read via REST or internal store), template.
- Output: draft report content. The authoritative export remains
  `GET /api/tasks/{id}/report.md`.

## Human-in-the-loop

- UI `POST /api/tasks/{id}/messages` stores a `human` message.
- Orchestrator watches for new human messages and sends them to the planner
  session (`opencode run --session <id> "<message>"`), or to the worker if the
  task is scoped to one intent.
- Agent replies are stored as `agent` messages (and streamed to the UI).
- Approvals are separate from chat: a chat message cannot approve a tool call.
  Only `POST /api/approvals/{id}/decision` can.

## Budgets, retries, failure handling

- Budgets are DB counters; check before each turn and before each worker spawn.
- Tool calls are gated per attempt. A denied call is terminal for that attempt;
  an agent may propose a different call, but the orchestrator does not retry the
  identical input automatically (it would spam the approval queue). Add an
  idempotency key (hash of session+tool+input) in phase 2 if needed.
- Approval timeout (default 30 min) marks the call denied; the worker receives a
  structured “denied by timeout” result and must adapt.
- Orphaned sessions: janitor marks `running` sessions with no events for N
  minutes as `failed`; workspaces are cleaned.
- All child processes get a context timeout and kill the whole process group.

## Security checklist for the bridge

- [ ] Keys only in child env; config on disk is `0600` and contains `{env:…}`.
- [ ] `--auto` never used for workers; built-in `bash`/`webfetch` disabled.
- [ ] Every network action goes through the gating plugin → gate (fail closed).
- [ ] Per-task workspace `0700`, cleaned after persistence.
- [ ] Output caps (bytes/lines) and timeouts on every tool.
- [ ] No shell interpolation; argv slices only.
- [ ] Evidence persisted before the workspace is deleted.
- [ ] Phase 3: container + egress allowlist + DNS pinning.

## Implementation status

1. `internal/opencode/config.go` — done (unit tests, redaction, role permissions).
2. `internal/opencode/driver.go` — done (run mode, JSON events, done-file watcher,
   process-group kill; a real session was exercised).
3. `internal/orchestrator` — done (planner → intents → workers, budgets, graph
   writeback, usage; deterministic API integration test).
4. Gating plugin — done (`plugin/hackbot.js`; live scope-deny, human approval,
   evidence and finding tested).
5. Recording proxy + PDF report — phase 3 (direct evidence capture is used now).
6. Minimal console — done (`/ui/tasks/{id}`); full Next.js UI is phase 3.

## Version notes (opencode 2.1.2)

- Plugin hooks are `execute.before` / `execute.after`; a thrown hook blocks the
  call.
- `--format json` emits `step_start`, `text`, `tool_use`, `step_finish` (with
  token/cost fields) and `error`; the driver parses these.
- `XDG_CONFIG_HOME` isolates config from the operator's global config;
  `HOME` remains real for native provider auth.
- Per-server MCP `codemode:false` is required for native MCP tools; phase 2 uses
  the plugin instead.
- Provider config uses the legacy `provider` map (`npm`/`options`/`models`) in
  the tested version; newer schemas also expose `providers`. Pin and validate on
  upgrade.
- `{env:…}` in provider `options.apiKey` was **not** relied on; custom keys are
  written to the 0600 session config and the tree is removed afterwards.

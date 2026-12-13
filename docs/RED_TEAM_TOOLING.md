# Red-team tooling integration plan

Status: **portal, arsenal catalog, operation templates and playbooks implemented;
external tool adapters are proposed, not auto-installed.**
Hackbot already owns scope, approvals, evidence, ATT&CK mapping and the task
runtime. External projects should plug into those controls instead of bypassing
them.

## Red Team Mode / Operator Portal

- The **Red Team** page has a single-click **Enter Red Team Mode** action with an
  animated transition.
- `/red-team/ops?engagement=<uuid>&activity=<uuid>` is a read-only mission
  view: scope/ROE, active activity and phases, assets/endpoints/coverage,
  tasks, findings and pending approvals, with quick links back to the gated
  console.
- It is a **view**, not a second auth boundary or a second tenant. The existing
  engagement selection, RBAC, scope gate and approval modes remain authoritative.

## Projects reviewed

| Project | What it is | Best integration | Do not do |
|---|---|---|---|
| [capture0x/AdStrike](https://github.com/capture0x/AdStrike) | Python Active-Directory attack framework (58 menu entries, 400+ primitives, session state, MCP server support) | Register as an **optional MCP/CLI adapter** in an isolated AD lab runner. Require per-module approval; import results as evidence/findings with ATT&CK IDs. No credential/domain state in the repo. | Auto-run modules, auto-persistence, or run from the web container without a controlled AD network path. |
| [Giskard-AI/giskard-oss](https://github.com/Giskard-AI/giskard-oss) | AI/agent evals and red-team scanner (`giskard-scan`, multi-turn/RAG) | **AI target profile** + isolated scan job. Configure target endpoint/model/secret, run targeted scan, import report findings/evidence. | Treat it as a network scanner or send customer data to a public endpoint without approval. |
| [microsoft/PyRIT](https://github.com/microsoft/PyRIT) | Microsoft AI red-team framework (scanner, GUI, Python, multi-turn attacks) | **AI red-team adapter**: a sidecar/CLI job with scan profiles, target config, token/rate budgets; normalize results into findings. | Let it autonomously attack arbitrary endpoints outside the engagement scope. |
| [NeoTheCapt/RedteamAgent](https://github.com/NeoTheCapt/RedteamAgent) | AI agent workflow for authorized labs/web pentesting (Claude/OpenCode/Codex, containerized tools, resumable state) | Import as a **custom-agent blueprint / skill pack** (prompt, phases, tool subset) using Hackbot's Agent Builder and task runtime. | Run a second autonomous loop outside Hackbot's approval/evidence model. |
| [JoasASantos/Awesome-Red-Team-Operations](https://github.com/JoasASantos/Awesome-Red-Team-Operations) | Curated methodology/tooling reference, not an executable | Import as a **skill/reference catalog** and map entries to default-disabled tool definitions; humans enable per engagement. | Bulk-download or auto-execute listed tools. |

## Implemented in 2.3.8

- `GET /api/red-team/arsenal` — 1,000+ entry catalog generated from the Awesome
  list, with category/phase/type/adapter facets, search and native-adapter
  matching against the Hackbot tool registry.
- `GET /api/red-team/arsenal/{slug}/playbook.md` — authorized, target-aware
  runbook with scope/ROE, pre-flight, least-invasive steps, evidence/reporting
  and stop conditions. It never executes a tool.
- `POST /api/engagements/{id}/arsenal/{slug}/enable` — enable a native entry's
  registry tool for the engagement; external/reference entries are rejected.
- `GET /api/red-team/templates` — web-blackbox, AD attack-path, AI/LLM/agentic,
  ransomware affiliate, espionage/APT and insider profiles.
- `POST /api/red-team-activities/plan` accepts `template` and returns phase
  goals, ATT&CK IDs and recommended arsenal slugs (`tool_slugs`).
- `/red-team/arsenal` UI and `Arsenal` navigation; activity report includes a
  tooling appendix.
- `GET /api/red-team-activities/{id}/runbook.md` renders an end-to-end operation
  runbook: execution gate, every phase/ATT&CK, checklist, recommended tools with
  native invocation, evidence/reporting and stop conditions.
- Execution modes: Human / Semi-human / Full auto. Full auto never prompts,
  bypasses explicit deny rules (scope still enforced), and auto-activates a
  linked draft/approved/paused activity with a system authorization reference
  and default phase plan if needed.

## Recommended build order

1. **Portal and activity layer — done.** One-click Red Team Mode, mission view,
   ROE/authorization, phase plan, activation gate and linked tasks.
2. **AI target profile + PyRIT/Giskard adapters.** Add an encrypted AI-target
   record (endpoint/model/secret), a scan-profile selector, a sandbox job runner,
   normalized findings and an approval per run. This is the lowest-risk,
   highest-value integration because it is model/agent testing, not AD
   exploitation.
3. **AdStrike adapter.** Wrap it as a worker-only MCP server in a dedicated AD
   lab runner; require explicit engagement opt-in, per-module approval, and
   import only evidence/findings. Never run it against production AD.
4. **RedteamAgent + Awesome list as knowledge.** Generate a custom-agent
   blueprint and a skill pack, then use Hackbot's Agent Builder/task runtime.
5. **Detection feedback / purple loop.** Per-technique detected/not-detected
   outcomes, blue-team notes, activity assessment and SARIF/Markdown export.

## Non-negotiables

- Explicit written authorization, ROE and an in-scope target list before an
  activity can be activated.
- Scope gate and approval mode apply to every external tool call; no back door.
- No automatic persistence, C2 deployment, credential exfiltration or impact
  actions. Those require a human-approved playbook and a lab isolation boundary.
- Budget/rate limits and per-run approvals for AI target scans.
- Keep secrets in the encrypted vault; never in the repository, prompts or logs.

## Licensing / maintenance

AdStrike (GPLv3), Giskard (Apache-2.0), PyRIT (MIT), RedteamAgent and the Awesome
list each carry their own license. Prefer **adapter processes** over vendoring so
their licenses and dependency changes do not rewrite Hackbot's core. Pin each
adapter version and record it in the engagement report.

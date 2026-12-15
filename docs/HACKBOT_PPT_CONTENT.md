# Hackbot PPT content — v2.3.15 (15 slides)

Source: `docs/Hackbot_PPT_v2.3.15.pptx`.

## Slide 1

HACKBOT

- Autonomous AI Red-Team & Pentest Orchestration
- Like mission control for AI security testers — with a scope guard that never sleeps.
- Version 2.3.15  ·  Authorized engagements and competitions only
- MULTI-AGENT
- SCOPE-GATED
- EVIDENCE + 2-OF-2
- RED-TEAM READY

**Speaker note:** Opening. In plain English: Hackbot is the control room. The AI agents do the testing, but Hackbot decides what is allowed, records proof, and produces the report. The model never gets to bypass the scope guard.

## Slide 2

01 · INTRODUCTION

- What is Hackbot — in plain English
- A self-hosted AI orchestration harness for authorized security testing. It plans the work, runs the tools, captures proof, and writes the report.
- MISSION CONTROL
- Plans the test, tracks budget and decisions.
- A lead tester who never loses the checklist.
- AI TESTERS
- Workers run tools against the target in parallel.
- Several testers working different leads at once.
- PROOF + REPORT
- Every finding keeps evidence and a replay.
- A receipt and a written report for every claim.
- ▸  Owns scope, approvals, budgets, evidence and the exploration graph — not the LLM.
- ▸  Built for 6–9 hour competitions and controlled client engagements.
- ▸  Reports: Markdown, PDF, SARIF and red-team runbook.

**Speaker note:** Explain the three roles with the analogy: mission control, AI testers, receipts/report. The audience should remember that the harness owns control and evidence; the model only proposes actions.

## Slide 3

02 · TECHNOLOGY

- The stack — and what each layer does
- HARNESS / ORCHESTRATOR
- ▸  Go 1.26: scheduler, scope gate, budgets, graph, reports
- ▸  PostgreSQL 16: tasks, findings, evidence, audit, coverage
- ▸  opencode runtime: planner and worker sessions (reporter role for retests)
- ▸  JavaScript plugin: intercepts every tool call
- ▸  Docker Compose: repeatable deployment
- ▸  Playwright bridge: real browser flows
- WEB DASHBOARD
- ▸  Next.js 15.5 / React 19 / TypeScript
- ▸  Static export embedded in the Go binary
- ▸  Live tasks, graph, approvals, coverage over SSE
- ▸  REST API + JWT RBAC: admin/offense/dfir/blue/patch
- ▸  Dark/light theme; Red Team operator portal
- ▸  One binary + one database = simple deployment
- 50 registry tools · 1,013 arsenal entries · 1,370+ skills · MCP + browser integration

**Speaker note:** Tech stack for understanding, not a code review. Go is the supervisor; Postgres is memory; opencode is the AI runtime; the plugin is the gate; Next.js is the dashboard. The dashboard is served by the same binary, so deployment is simple.

## Slide 4

03 · MODELS

- LLMs used — and why not just one
- Model-agnostic by design: any OpenAI-compatible profile can be assigned to each role.
- ▸  Live profile: DeepSeek native — good tool use, reasoning and cost
- ▸  Planner: decomposition and coverage-aware next steps
- ▸  Worker: executes tools, captures evidence, writes findings
- ▸  Reporter: turns the graph into a clear narrative
- ▸  Different models per role: quality where it matters, cost where it doesn't
- ▸  Ordered worker list with A,B,A rotation or a fixed worker
- ▸  Failover if a provider/model is unavailable
- ▸  Swap in GPT, Claude, or a local vLLM/Ollama model without code changes
- ▸  API keys encrypted; no provider is seeded by default
- Why: one model for everything is either too expensive or too weak. Role-based routing fixes both.

**Speaker note:** LLM slide. The live demo uses DeepSeek, but the point is model-agnostic. Planner needs reasoning; workers need reliable tool calling and throughput; reporter needs writing quality. This also enables failover and cost control.

## Slide 5

04 · ARCHITECTURE

- Multi-agent — who does what
- ORCHESTRATOR
- Go supervisor
- scope · budget · state
- PLANNER
- Goal → intents
- coverage-aware
- WORKERS
- One intent each
- up to 32 parallel
- REPORTER
- Summary + report
- no network tools
- ▸  Planner submits 1–12+ concrete intents per round; workers run in parallel with a semaphore
- ▸  Workers report facts, hints and new assets; the graph is updated between rounds
- ▸  Custom agents can replace the planner/worker/reporter prompt; red-team activities inject ROE + phases
- ▸  Not one unbounded loop: the supervisor controls rounds, budgets and stop conditions
- ▸  Why multi-agent: parallel coverage, role separation, isolated sessions, cleaner evidence

**Speaker note:** Agent type. It is multi-agent but hierarchical. The orchestrator is deterministic Go code. The planner cannot execute tools; workers can. This separation is what makes parallel testing and guardrails possible at the same time.

## Slide 6

05 · CAPABILITIES

- Tools, skills and integrations
- 50 REGISTRY TOOLS
- ▸  Recon: subfinder, amass, assetfinder, httpx, naabu, nmap, masscan, katana, gau, waymore
- ▸  Web / API: ffuf, feroxbuster, gobuster, dirsearch, arjun, nuclei, nikto, wpscan, whatweb
- ▸  Injection: sqlmap, ghauri, dalfox, commix, TInjA, crlfuzz
- ▸  TLS / JS: testssl, sslscan, sslyze, tlsx, subjs, JSA, xnLinkFinder
- ▸  Misc: nomore403, subzy, cdncheck, urlfinder, shortscan, grpcurl; Playwright; custom MCP
- ▸  Tier-3 registered only: cloud_enum, gcpbucketbrute, theHarvester, sherlock, spray, github_org_scan
- SKILLS + INTERNAL TOOLS
- ▸  1,370+ skills: methodology, hunting, evidence, reporting
- ▸  BEH-65 retest agent: 65-finding compact skill + JSON/CSV
- ▸  1,013-entry Red Team Arsenal with playbooks
- ▸  Internal: submit intents, worker report, record findings
- ▸  OOB callbacks, H1 duplicate search, endpoint import, verifier
- ▸  Per-engagement toolset; task snapshot; risk tier per tool
- Tools execute. Skills teach. MCP connects. Each has a risk tier and goes through the same gate.

**Speaker note:** Explain the three layers: tools are executable binaries/MCP; skills are knowledge/playbooks; MCP connects external services. The gate applies to every executable call regardless of layer.

## Slide 7

06 · PROCESS

- How a test actually runs
- Scope + ROE + activity
- Define allowed targets, rules, authorization.
- Plan
- Planner turns the goal into concrete intents.
- Execute
- Workers run tools through the scope/approval gate.
- Record
- Facts, findings, evidence and graph are updated.
- Report
- Reporter writes the summary; exports are generated.
- CONCRETE EXAMPLE
- ▸  Goal: test app.example.com for access-control bugs
- ▸  Planner creates: map login, test IDOR on orders, test BFLA on admin
- ▸  Three workers run in parallel; each writes evidence
- ▸  Graph links intent → fact → finding
- ▸  Reporter produces the task report

**Speaker note:** Walk through a concrete task. The planner does not run tools; workers do. The graph is the shared memory between rounds. The reporter only summarizes what is already proven.

## Slide 8

07 · GUARDRAILS

- What stops the agent from going out of scope
- THE GATE
- ▸  Every tool call is parsed for targets (host, port, path, CIDR)
- ▸  Evaluated against the engagement scope before approval
- ▸  Fail-closed: empty or invalid scope = no execution
- ▸  Deny wins over any rule; path prefixes supported
- ▸  Out-of-scope: 403 + audit row + SSE alert
- ▸  Opaque shell in human/semi: human approval required
- ALSO ENFORCED
- ▸  Human / Semi-human / Full-auto approval modes
- ▸  Risk tiers: safe, needs_approval, destructive
- ▸  Token/turn budgets and planner round limits
- ▸  Evidence required for high/critical findings
- ▸  2-of-2 verifier before calling a finding verified
- ▸  RBAC + audit log; isolated workspaces; encrypted secrets
- Example: agent tries http://evil.com — the gate blocks it before any approval prompt appears.

**Speaker note:** Guardrails. The key point for management: the model cannot talk its way past the scope gate. The gate is deterministic code plus a plugin that intercepts the tool call. Even full-auto only removes the human pause; it does not remove scope.

## Slide 9

08 · DIFFERENTIATION

- Why this is different
- Scope guard outside the model
- Even a compromised or confused model cannot bypass it.
- Evidence + 2-of-2 verifier
- A finding is not trusted until it can be replayed.
- Red-team arsenal
- 1,013 entries, playbooks and activity runbooks.
- Coverage speed
- Profiles, triage and 32 workers for short events.
- Full-auto competition mode
- No prompts; activity auto-activation; scope still hard.
- Proven web-to-root
- Tomcat and Apache labs reached root with evidence.

**Speaker note:** Differentiators. The first two are the most important: deterministic scope and replayable evidence. The rest are speed and domain coverage. The web-to-root proof shows the full chain, not just a scanner alert.

## Slide 10

09 · ADAPTABILITY

- What happens when a test is blocked
- The planner reads the previous round's facts, hints, coverage and failures — then chooses the next best move.
- Blocker | What the system does | Example
- Scope denied | Stops that line; records hint | evil.com blocked → try in-scope asset
- 401 / auth | Re-logs in the principal; retries once (idempotent or opt-in) | stale session → login → retry
- Tool/route blocked | Switches technique or tool | WAF blocks SQLi → test XSS/IDOR
- Worker failure | Fails over to next model profile | 429 / provider error → next profile
- No new intent | Stops exploring; runs reporter | coverage complete → report

**Speaker note:** Reactive approach. This is the difference between a scanner and an agent: failures become information. Give the examples: SQLi blocked by WAF, manager endpoint blocked, webshell removed before verification. The planner adapts.

## Slide 11

10 · AUTONOMY

- Human-in-the-loop and the confidence matrix
- ▸  Human: every unruled action waits for a person
- ▸  Semi-human: safe auto; risky/destructive/opaque waits
- ▸  Full auto: no prompts; activity auto-activates; scope still hard
- Confidence | Signals checked | Default handling
- HIGH | In scope · safe/read-only · rule approves | Auto-approve — no prompt
- MEDIUM | In scope · needs_approval or write | Semi-human / notify
- LOW | Destructive · opaque shell · no rule | Human approval
- NEVER | Out of scope — any tool, any mode | Hard deny — never offered
- IN PRACTICE
- ▸  High: in-scope, safe/read-only, rule approves → auto
- ▸  Medium: needs_approval or write → semi / notify
- ▸  Low: destructive, opaque shell, no rule → human
- ▸  Never: out of scope → hard deny before rules
- ▸  Full-auto is competition mode; deny rules bypassed, scope still hard
- ▸  Deterministic today; roadmap: learned per-action confidence

**Speaker note:** Autonomy. Define HITL simply: a human approves before a risky action. The confidence matrix is not a feeling; it is a deterministic combination of scope certainty, tool risk, rule match and impact. Full-auto is for labs/competitions; for client work use semi-human. The scope gate remains in all modes.

## Slide 12

11 · OUTPUT

- Reports — who uses what
- Report | Format | Audience / use
- Task report | Markdown, PDF, SARIF 2.1.0 | Tester / DevSecOps / ticket
- Engagement report | Markdown | Client / management
- Task / campaign timeline | Markdown | Incident review / purple team
- Red-team report + runbook | Markdown | Authorized activity / audit
- ▸  Findings and reports carry evidence + SHA-256, repro, CVSS/VRT/CWE and verification status.
- ▸  Reports are generated from the graph and evidence — not from the model's memory.

**Speaker note:** Reports. Explain the difference: task report is technical, engagement report is executive, red-team report/runbook is for authorized activity and audit. All are backed by evidence, not model claims.

## Slide 13

12 · NEXT

- Conclusion and improvement
- WHAT IS STRONG
- ▸  Deterministic scope + approval boundary
- ▸  Multi-agent speed with evidence quality
- ▸  Verified findings and replayable evidence
- ▸  Red-team planning + arsenal + runbook
- ▸  Coverage profiles/triage for short events
- ▸  Reports ready for competition or client review
- NEXT IMPROVEMENTS
- ▸  Egress/DNS SSRF controls + unsafe full-auto guard
- ▸  Adaptive concurrency and 429 handling
- ▸  Learned confidence scoring
- ▸  Per-principal mTLS and signed ROE
- ▸  PyRIT/Giskard/AdStrike adapters
- ▸  GHCR image, release automation, CI E2E

**Speaker note:** Conclusion. Close with the balance: fast when it can, gated when it must. The next improvements are about production safety and external-tool depth, not core capability.

## Slide 14

APPENDIX

- Glossary and a real end-to-end example
- GLOSSARY
- ▸  Scope: the only targets the engagement allows
- ▸  ROE: rules of engagement (time, limits, escalation)
- ▸  Intent: one concrete testing objective
- ▸  Evidence: request/response proof with hashes
- ▸  Verifier: replays evidence twice to confirm
- ▸  Coverage matrix: endpoint × class × identity checklist
- EXAMPLE: WEB → ROOT
- ▸  Target: Tomcat 8.5.19 (CVE-2017-12615)
- ▸  Worker PUTs a unique JSP shell via trailing slash
- ▸  Runs id → uid=0(root)
- ▸  Records critical finding + evidence
- ▸  Verifier reproduces 2-of-2 → verified
- ▸  Deletes only its shell; report generated
- ▸  Second lab: Apache CVE-2021-41773 → daemon → SUID find → root

**Speaker note:** Appendix for questions. Use the glossary if the audience is non-technical. The web-to-root example makes the abstract workflow concrete: upload, execute, prove, verify, clean up, report.

## Slide 15

13 · GREETINGS

Thank you

- Questions, demo, or a target walkthrough?

**Speaker note:** Closing. Invite questions. Remind the audience that all testing must be authorized and in scope.

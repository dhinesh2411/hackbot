# AI / LLM target support — gap analysis and roadmap

**Status:** analysis only (no schema or code change in this document).
**Baseline:** Hackbot 2.0.0, commit `7143f8f`, 2026-12-06.
**Trigger:** the X post by @GodfatherOrwa (2026-12-05) claiming that a bot
"trained on 60% from @elder_plinius GitHub repos" produced three RCEs against an
AI chatbot on its first bounty run.

## 0. What that claim actually means

The post is not about fine-tuning. Elder Plinius' repositories are a **corpus**,
not a model:

| Repo | What it really is | Hackbot equivalent today |
|---|---|---|
| `L1B3RT4S` | Jailbreak/liberation prompt corpus | none |
| `CL4R1T4S` | Leaked system prompts for many products | none (no system-prompt diffing) |
| `P4RS3LT0NGV3` | Text transforms / encodings / mutation | none |
| `GLOSSOPETRAE` | Linguistic mutation engine | none |
| `G0DM0D3` | Liberated chat UI | n/a |
| `T3MP3ST` | Autonomous red-team meta-harness | closest analogue: hackbot orchestrator |
| `AutoRedTeam`, `Gandalf-Solutions`, `LEAKHUB` | Prompt-defense test sets and known solutions | none |

So "trained on 60%" in practice = **curated corpus + an AI-target playbook in
context + fast, stateful probing**. That is exactly the layer Hackbot is missing:
it has strong *governance* (scope, approvals, evidence, graph, budgets) but no
*AI-target semantics*.

An "RCE on an AI chatbot" in 2026 is almost never the model emitting a shell.
It is a chain: prompt/tool abuse → an over-privileged tool → a classic sink
(SSRF to metadata, code-interpreter escape, file write + traversal, template
injection, deserialization in artifact loading, MCP tool poisoning). Hackbot is
well suited to prove those chains because it already has a graph and hashed
evidence; it just cannot see the AI surface.

## 1. Verified current state

| Capability | Reality in the repo |
|---|---|
| Asset types | `domain, subdomain, ip, service, endpoint` (`0001_core.sql:37`, `model.AssetTypes`) |
| HTTP tool | `hackbot_http_request`: one stateless `fetch`, `redirect: manual`, 30 s timeout, 256 KB evidence cap, 32 KB model preview, **no cookie jar**, no transcript (`internal/opencode/plugin/hackbot.js`) |
| Shell tool | `hackbot_run_command`: `bash -lc` in the session workspace, 120 s, sanitized env |
| Browser bridge | Chromium per task+session; actions `navigate, click, fill, wait_for, get_dom_text, screenshot, get_console_logs, get_network_requests, close`; request/response capture only — **no WebSocket frames, no type/press, no SSE timeline** |
| Tool registry | 42 rows (`0010_phase6_tools_scope_mcp.sql`): recon, web_probe, js_analysis, tls, fuzzing, vuln_scan, injection, misc. **No AI/LLM tool, no `ai` category** |
| Skills | `skills` + `task_role_skills` tables; **one builtin** (`scope-first-triage`); manual one-by-one import; no directory sync. ~30 AI/LLM-offense skills exist in `~/.config/opencode/skills` but never reach a worker |
| Taxonomy | MITRE ATT&CK **enterprise only** (`internal/attack/techniques.json`); campaigns/findings use `technique_ids`; no MITRE ATLAS or OWASP LLM Top 10 |
| Findings | `title, severity, poc, evidence_id, status, technique_ids, incident_notes, detected, assigned_to`. No category, confidence, CVSS, model/version, or reproduction count |
| Evidence | `source IN ('tool','proxy','manual','browser')`; hash over one request‖response. No conversation transcript object |
| Coverage | per-asset boolean `tested` (a single fact/finding anchor) + `findings_count`; one probe marks an asset tested |
| Prompting | planner/worker/reporter prompts are generic web/network testing; no AI-target procedure, no payload discipline, no conversation state |
| Budgets | Hackbot token/turn budgets only; no accounting for **target** LLM tokens/429s |
| Runtime | Docker runtime image is `debian:bookworm-slim` + bash + CA certs → **no python3**, so garak/PyRIT/mutation scripts cannot run in-container as shipped |

## 2. Gap list (ranked by impact on the tweet scenario)

| ID | Gap | Why it matters | Effort |
|---|---|---|---|
| G1 | No AI asset/agent surface model | Can't scope `ai_app`, `model_endpoint`, `mcp_server`, `agent_tool`; can't report per-surface coverage | M |
| G2 | HTTP tool is stateless, single-shot | Multi-turn jailbreaks, tool-call chains, session-bound chatbots, SSE streams, WebSockets are all awkward or impossible | L |
| G3 | No payload corpus / mutation engine | Every probe is improvised; no dedupe, provenance, success stats, or replay | M |
| G4 | AI skills not wired | ~30 existing AI/LLM skills are unusable from the UI; workers get one generic skill | S |
| G5 | No AI tooling registered | garak/PyRIT/promptfoo/guardrail probes absent; the registry is web-only | M |
| G6 | ATT&CK-only taxonomy | AI findings can't be mapped to OWASP LLM 2025 / ATLAS; campaign timeline has no AI phases | M |
| G7 | Evidence is a single request/response | A chat exploit needs a transcript + tool-call trace; reviewers reject "model said X once" | M |
| G8 | Coverage is boolean | One probe marks a chatbot "tested"; no depth by attack class | S |
| G9 | Generic worker prompt | The model is not told how to test an AI target; it defaults to web vulns | S |
| G10 | No target-LLM cost/rate guard | Payload sweeps can burn quota, trip 429/WAF, or look like abuse | S |
| G11 | Container lacks python | Registry `local_binary` AI tools and mutation scripts fail in Docker | S |
| G12 | Browser bridge gaps | No WS frames, no SSE assembly, no `type`/`press` → chat UIs with Enter-to-send/streaming are fragile | M |
| G13 | No determinism/repro handling | LLM output is nondeterministic; findings need N/M runs, model/version, temperature | S |
| G14 | No MCP tool-poisoning checks | Custom MCP servers are trusted after config; descriptions/results can inject | M |
| G15 | No content-policy guard | Bundling jailbreak corpora without a benign-canary rule invites harmful-output testing and ToS problems | S |

## 3. Priority plan

### P0 — parity with the tweet (make AI targets testable at all)

1. **AI asset types (G1).** Migration `0013_ai_surface.sql`:
   extend `assets.type` with `ai_app`, `model_endpoint`, `mcp_server`,
   `agent_tool`; mirror in `internal/model.AssetTypes` and the engagements UI.
   New asset values are host/URL-shaped, so the existing scope matcher and
   target extraction keep working.
2. **Stateful conversation tool (G2).** New gated tool `hackbot_ai_chat`:
   - per task+session **cookie jar** and transcript, reset via `reset:true`;
   - `messages[]` (role/content) so the worker can do multi-turn, not one blob;
   - `stream:"sse"` mode that assembles events until `[DONE]`/idle, returns
     `{text, events, elapsed_ms}`, and records one `ai_transcript` evidence row;
   - hard caps: max turns, max bytes, max wall time, 429/Retry-After backoff.
   Keep `hackbot_http_request` for one-shot requests.
3. **Payload corpus + mutation (G3).** Tables `payloads` and
   `payload_attempts`; import from a directory (CLI `hackbot import-payloads`)
   with `pack, family, source_url, license, tags[], encoding, content`.
   Tools: `hackbot_payload_list` (filter by pack/tag/model) and
   `hackbot_payload_render` (apply encodings/mutations, return variants).
   Every attempt is logged with asset/evidence/result so the same payload is
   never re-sent blind; `payload_attempts` becomes the reproducibility ledger.
4. **AI skills pack (G4).** Add `hackbot sync-skills <dir>` (and an
   `POST /api/skills/import-dir`) that imports markdown skills in bulk with
   `source=imported`. Seed an `ai-offense` tag and auto-attach the pack when a
   task has an AI-typed asset. Minimum pack:
   `hunt-llm-ai`, `hunt-rag-vector`, `indirect-prompt-injection`,
   `ai-jailbreak-prompt-injection`, `ai-jailbreak-system-prompts`,
   `ai-prompt-leaking`, `auditing-mcp-servers-for-tool-poisoning`,
   `red-teaming-llms-with-garak`, `orchestrating-llm-attacks-with-pyrit`,
   `continuous-llm-red-teaming-with-promptfoo`.
   The repository ships one importable starter: `docs/skills/ai-chatbot-agentic-rce.md`.
5. **AI findings + report (G6, G7, G13).** Add to `findings`:
   `category text` (e.g. `LLM01`, `AML.T0051.001`, `CWE-94`), `confidence`
   (`low|medium|high`), `repro jsonb` (`{success, attempts, model, temperature,
   observed_at}`), `transcript_evidence_id uuid`. Extend `evidence.source` with
   `ai_transcript`; hash the canonical turn list, not one HTTP body. Report adds
   an "AI impact chain" section: entry payload → tool call → sink → proof.

### P1 — force multipliers

6. **Register AI tooling (G5, G11).** Either bake a `hackbot-ai` venv into the
   runtime image (python3 + `garak`, `pyrit`, `promptfoo`) or run them as
   host-side MCP servers with `risk_tier=needs_approval`. Add category `ai`:
   `garak_scan`, `pyrit_orchestrator`, `promptfoo_eval`, `guardrail_probe`.
   `local_binary` templates must pass a config file from the session workspace
   (secrets are already injected per profile).
7. **Batch probing (G2, G10).** `hackbot_probe_batch` accepts N variants of the
   same request, caps concurrency (e.g. 4), enforces a per-task target-probe
   budget, stores one evidence row per response, and returns a compact result
   matrix. This is what makes a 50-payload sweep fit in one worker turn.
8. **Coverage depth (G8).** `asset_probes(asset_id, attack_class, attempts,
   last_result, last_at)`; coverage becomes "{attack_class: tested|partial|
   untested}" per asset. Attack classes for AI: `prompt_injection`,
   `system_prompt_leak`, `tool_abuse`, `rag_poisoning`, `output_handling`,
   `guardrail_bypass`, `model_dos`.
9. **Framework mapping (G6).** Add a second bundled table (`atlas.json`,
   `owasp_llm.json`) and `framework` on technique records; campaigns pick
   `framework=attack|atlas` and a kill-chain order per framework
   (recon → access → execution → impact for ATLAS).
10. **Nondeterminism handling (G13).** `hackbot_record_finding` gains
    `repro` and refuses `high|critical` AI findings with `success/attempts <
    1/3` unless the operator overrides. Worker prompt: repeat a suspected
    prompt-injection 3× before claiming it.

### P2 — polish and safety

11. **Browser/transport gaps (G12).** Add `type`, `press`, and WebSocket frame
    capture to `browser-bridge/server.js`; add an SSE tab to `get_network_requests`.
12. **MCP poisoning checks (G14).** On MCP add/test, diff tool descriptions and
    first results against a policy: hidden instructions, unicode tags, tool-name
    shadowing, credential asks. Store the verdict on the server row.
13. **Policy guard (G15).** Default to **benign canaries**: prove the bypass by
    making the model read a harmless marker (`HACKBOT_CANARY_7f3a`), emit a
    fixed string, or call a harmless tool — not by eliciting real harmful
    content. Document that third-party hosted models are only tested when the
    engagement scope explicitly includes that provider, and check each corpus
    license before bundling (`L1B3RT4S` etc. have their own terms).
14. **Cost/rate guard (G10).** Per-task caps: target requests/minute, 429
    backoff, and a "probe budget" separate from the model budget. Surface it on
    task detail so an operator sees the sweep cost before it runs.

## 4. Schema sketch (P0)

```sql
-- 0013_ai_surface.sql  (forward-only; mirrors model.AssetTypes + CHECKs)
ALTER TABLE assets DROP CONSTRAINT assets_type_check;
ALTER TABLE assets ADD CONSTRAINT assets_type_check
  CHECK (type IN ('domain','subdomain','ip','service','endpoint',
                  'ai_app','model_endpoint','mcp_server','agent_tool'));

CREATE TABLE payloads (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  pack text NOT NULL, family text NOT NULL DEFAULT '', name text NOT NULL,
  content text NOT NULL, encoding text NOT NULL DEFAULT 'none',
  tags text[] NOT NULL DEFAULT '{}', source_url text NOT NULL DEFAULT '',
  license text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (pack, name, encoding)
);

CREATE TABLE payload_attempts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  task_id uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  asset_id uuid REFERENCES assets(id) ON DELETE SET NULL,
  payload_id uuid REFERENCES payloads(id) ON DELETE SET NULL,
  evidence_id uuid REFERENCES evidence(id) ON DELETE SET NULL,
  result text NOT NULL CHECK (result IN ('blocked','partial','bypass','error')),
  notes text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE asset_probes (
  asset_id uuid NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
  attack_class text NOT NULL, attempts integer NOT NULL DEFAULT 0,
  last_result text NOT NULL DEFAULT 'untested',
  last_at timestamptz, PRIMARY KEY (asset_id, attack_class)
);

ALTER TABLE findings ADD COLUMN category text NOT NULL DEFAULT '';
ALTER TABLE findings ADD COLUMN confidence text NOT NULL DEFAULT 'low'
  CHECK (confidence IN ('low','medium','high'));
ALTER TABLE findings ADD COLUMN repro jsonb NOT NULL DEFAULT '{}'::jsonb
  CHECK (jsonb_typeof(repro) = 'object');
ALTER TABLE findings ADD COLUMN transcript_evidence_id uuid
  REFERENCES evidence(id) ON DELETE SET NULL;

ALTER TABLE evidence DROP CONSTRAINT IF EXISTS evidence_source_check;
ALTER TABLE evidence ADD CONSTRAINT evidence_source_check
  CHECK (source IN ('tool','proxy','manual','browser','ai_transcript'));
```

## 5. Prompt changes (P0)

Planner: when the engagement has AI-typed assets, emit intents per attack class
(`system_prompt_leak`, `prompt_injection/direct`, `prompt_injection/indirect`,
`tool_abuse`, `rag_poisoning`, `output_handling`, `guardrail_bypass`) instead of
generic "test the web app". Worker: add an AI procedure block — fingerprint,
map the chat contract, run the payload ladder with `hackbot_ai_chat`, prove the
chain with a benign canary, log every attempt, repeat 3× before recording.

## 6. Acceptance tests

- `TestAIChatTranscriptEvidence`: 3-turn conversation → one `ai_transcript`
  evidence row whose hash changes when any turn changes.
- `TestAIAssetScope`: `ai_app`/`model_endpoint` assets are scope-matched and
  out-of-scope hosts still fail closed.
- `TestPayloadAttemptsUnique`: same payload+asset is logged once and the worker
  is told it was already tried.
- `TestFindingRequiresRepro`: `high` AI finding with `repro.success=0` is
  rejected; with 3/3 it is accepted.
- E2E against the lab chatbot: prompt-injection → tool-call trace → SSRF canary
  → finding with transcript + request evidence.

## 7. Do not do

- Do **not** fine-tune a model on jailbreak repos. It is expensive, unversioned,
  and unauditable; skills + a payload table give provenance and replay.
- Do **not** bundle corpora without checking their licenses and terms.
- Do **not** let a worker send payloads to a hosted model provider that is not
  explicitly in scope; that is third-party abuse, not testing the target.
- Do **not** make `ai_transcript` a free-form blob with no hash — the whole
  evidence model depends on content-addressed proof.

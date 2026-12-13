# Coverage speed for short event windows

The Coverage Matrix is `endpoints × vulnerability classes × principals`. A task
with 9 endpoints, 20 classes and 3 identities has **540 cells**. That is useful
for a multi-day assessment, but too large for a 6–9 hour event.

## 1. Pick a smaller coverage profile

Set the profile on **Engagements → Coverage profile**:

| Profile | Classes | Example matrix (9 endpoints × 3 identities) |
|---|---|---|
| `quick` | 6: IDOR, BFLA, SQLi, XSS, SSRF, auth_bypass | **162** |
| `standard` (default) | 12: quick + path_traversal, arbitrary_file_write, file_upload, command_injection, information_disclosure, business_logic | **324** |
| `deep` | all 20 canonical classes | **540** |

Evidence and findings can still use any canonical class; the profile only
controls how many cells the matrix counts and displays. Existing engagements
default to `standard`. For a 6–9 hour event, start with `quick` and switch to
`standard` only if the target justifies it.

## 2. Let task start triage non-applicable cells

`POST /api/engagements/{id}/coverage/triage` marks cells that cannot apply as
`inconclusive` in one bulk transaction:

- state-changing classes on `GET`/`HEAD`/`OPTIONS`;
- parameter-dependent classes on parameterless endpoints.

It never claims a class is clean and never overwrites a real test. Task start
runs it automatically, and the **Coverage Matrix** page has a
**Triage non-applicable** button. On a quick profile this can remove dozens to
hundreds of impossible cells before the planner reads the matrix.

## 3. Run more work in parallel

- Planner intents per round: **12** by default
  (`HACKBOT_MAX_INTENTS_PER_ROUND`).
- Task `max_workers`: **1–32**, UI default **8**.
- Each worker is a separate opencode session. On 32 GB, 8–16 is the practical
  range; 32 is available for short bursts but may exhaust memory and hit remote
  LLM rate limits.
- The planner fills up to the intent limit per round, and the worker semaphore
  runs up to `max_workers` at once.

Recommended event task:

```text
coverage_profile: quick
max_workers: 12
approval_mode: full-auto
budget_tokens: 4000000
budget_turns: 1000
```

## 4. Why a GPU does not automatically help

The current workers call a remote LLM API (DeepSeek profile). A GPU only helps
if you point the LLM profile at a local OpenAI-compatible server (vLLM, Ollama,
llama.cpp) and size the model to VRAM. Parallel HTTP/tool work is CPU/network
bound; the GPU is idle for remote API calls. If you add a local model, keep
`max_workers` within the model server's concurrency and KV-cache capacity.

## 5. Expected effect

For the 9 × 20 × 3 example:

- `quick` reduces the denominator from 540 to 162 (3.3×).
- Triage can remove most parameterless GET cells immediately.
- 12 intents/round + 8–16 workers increases throughput roughly 4–8× versus the
  old 3 intents and 2 workers.

The remaining time is dominated by real HTTP/tool work and LLM turns, not the
matrix bookkeeping.

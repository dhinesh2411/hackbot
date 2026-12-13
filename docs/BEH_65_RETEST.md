# BEH-65 retest configuration

Two skills are imported into Hackbot from the BEH 2026 findings package:

| Skill | Size | Purpose |
|---|---:|---|
| `beh-65-findings` | ~128 KB | Full 65-finding playbook with every description, impact and reproduction step |
| `beh-65-retest` | ~13 KB | Compact index + checklist; full request data stays in the attached `findings-65.json` / `.csv` |

The compact skill is the one attached to the saved worker agent, because
Hackbot's automatic skill selector caps a role at 40,000 characters. The full
skill remains in the catalog for manual reading or direct attachment.

## Saved agent

**BEH-65 Retester** (`5d538c35-7d20-4207-b8e9-02e1cc431e3b`)

- Base role: `worker`
- Skill: `beh-65-retest`
- LLM profile: `deepseek native`
- Tools: task tool snapshot (no extra restriction)
- Prompt: adapt the 65 finding patterns to the current scope; never replay the
  historical lab hosts; prioritize Critical/High; record one canonical finding
  per root cause; verify high/critical before cleanup; mark clean coverage
  honestly; stop on scope denial/detection/operator STOP.

## How to use it

1. Create/select an engagement with the current authorized scope.
2. Create a task with a clear goal and the target endpoints.
3. Open the task detail, attach **BEH-65 Retester** to the **worker** role.
4. Start in Human, Semi-human or Full auto.
5. The worker session receives the compact skill, the 65-entry index and the
   JSON/CSV files. It reads the relevant entries before testing.
6. Verify high/critical findings while the artifact/path is live, then export
   the report.

API equivalent:

```bash
curl -X PUT "http://127.0.0.1:8080/api/tasks/$TASK/agents" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"role":"worker","agent_definition_id":"5d538c35-7d20-4207-b8e9-02e1cc431e3b"}'
```

## Measured prompt cost

A live worker session with the compact skill resolved to:

- **17,740 characters** of system prompt (including the 12.7 KB skill),
- 21 tools,
- one skill: `beh-65-retest`.

That is well below the 40 KB auto-selection cap and much lighter than the full
128 KB skill.

## Safety

The 65 findings are records of an authorized CTF/lab engagement. The lab hosts
and accounts are historical. Replay only against systems you own or have written
permission to test. Hackbot's scope gate and approval mode still apply to every
request.

# opencode integration seam (phase 2)

`Client` in `client.go` is the only interface the orchestrator will need.
No implementation is wired in phase 1 — tasks/sessions/tool_calls already
carry the fields it will populate (`sessions.opencode_session_id`,
`sessions.parent_session_id`, `tool_calls.input/output`, `approvals`).

Design and configuration mapping: [../../docs/OPENCODE_INTEGRATION.md](../../docs/OPENCODE_INTEGRATION.md).

# Phase 8b Step 2 acceptance — traffic + cross-principal diff

Date: 2026-12-06. Step 2 only; Step 3 was not started.

## Implemented
- Cross-principal replay: `POST /api/evidence/{id}/replay` accepts
  `{principal_id}`; the replay executor decrypts that principal's latest
  encrypted session and applies its cookies/headers to the stored request,
  after the normal scope/approval gate.
- Replay result records target principal and diff:
  status original/replay + match, content length delta, body SHA-256
  match, and rough body-similarity score.
- EvidenceViewer adds a principal picker and inline diff panel.
- Traffic page explicitly states: shell and CLI-tool traffic is not captured;
  use tool-call logs for those commands.
- Browser bridge now accumulates HAR entries (request/response) and WebSocket
  frames (via Playwright socket events); `get_har` returns them. HTTP tool
  traffic continues to use the existing evidence capture path, so there is no
  parallel evidence store.

## Live acceptance
- User evidence captured under `regular_user` against
  `http://host.docker.internal:18080/api/me` (host lab, role-gated).
- Replayed with `admin` principal:
  - replay completed, target principal = admin
  - status match true (200/200)
  - body hash mismatch
  - length delta 2 bytes
  - body similarity 0% (the role bodies are different)
- This is the required real response difference. A non-role-gated endpoint may
  correctly show match/no difference.

## Verification
- `go test ./...` — green (run before final UI/harness build)
- `tsc` / Next build — green
- Migration `0014_phase8b_replay_principal_diff.sql` applied live
- App v2.0.1, bridge/lab healthy

## Limitation
HAR/WebSocket frames are captured in the bridge session and returned by
`get_har`; they are not yet persisted into a dedicated traffic table/UI.
Shell/registry-tool traffic is explicitly not captured; the traffic screen
states this boundary. Step 3 must not start until these Step 2 boundaries are
accepted.

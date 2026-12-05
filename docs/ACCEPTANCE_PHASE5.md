# Phase 5 acceptance — RBAC, campaigns, DFIR/blue/patch

Date: 2026-12-05. Stack: Docker Desktop WSL2, Hackbot image (Go + static UI),
Postgres 16, host opencode 2.1.2. The offensive engine, scope gate, approval
gate and driver semantics were not changed; phase 5 is additive.

## 1. Role-based access control

Users are stored in `users` (bcrypt password hashes, role enum, enabled). The
bootstrap admin is refreshed from `HACKBOT_AUTH_USERNAME`/password at boot.
JWT claims carry the role; the server route matrix and field-level checks enforce
it. Every successful authenticated mutating API call is recorded in
`audit_log` (actor, role, method, path, status, resource, remote, timestamp; no
request bodies/secrets).

Demo role users created for the walkthrough:

| User | Role | Demo password |
|---|---|---|
| `offense1` | offense | `offense-demo-123` |
| `dfir1` | dfir | `dfir-demo-123` |
| `blue1` | blue | `blue-demo-123` |
| `patch1` | patch | `patch-demo-123` |

These are local demo credentials, not production accounts.

### Server probes (all PASS)

| Probe | Result |
|---|---|
| offense GET tasks / LLM profiles | 200 |
| offense GET users / POST approval-rules / GET audit | 403 |
| dfir GET tasks, users, audit | 200 |
| dfir PATCH task `incident_notes` | 200 |
| dfir PATCH task `goal` / POST approval-rules / PATCH user | 403 |
| blue GET findings/coverage | 200 |
| blue finding detail `poc={}`, evidence `request={}` | sanitized |
| blue PATCH `detected=yes` | 200 |
| blue PATCH status / GET tasks / LLM / approvals | 403 |
| patch GET findings / evidence | 200 |
| patch GET tasks / approvals / LLM / campaigns | 403 |
| patch assign → patched | 200 / 200 |
| patch self-certify `verified_fixed` | 403 |
| patch trigger retest on patched finding | 202 |
| admin GET users / approval-rules | 200 |
| DFIR campaign read; blue/patch campaign read | 200 / 403 / 403 |

Audit log contained 26 rows during the probe run (31 after cleanup/notification
probes), including role users, task notes, detected, campaign/task assignment,
technique tags and retest actions.

## 2. Campaign + ATT&CK kill chain

- Campaign: **DEMO - Foothold to DVWA objective**
  (`ada8ae4e-10d3-43d3-9ce3-1908245182fd`), status `objective_reached`.
- Two tasks spanning engagements: demo task
  `a2f8dac5-09b3-4f6c-8c51-1bbb1105c7d7` and DVWA task
  `2ca03c3c-728d-4960-97da-d2981d78ecb5`.
- Six findings tagged with **T1190**, **T1078**, **T1059** (three distinct
  techniques) across the two tasks.
- Campaign detail: 2 tasks, 19 findings, 11 intent/finding nodes (tagged facts additionally eligible).
- UI campaign page rendered **7 kill-chain columns** and **30 plotted cards**
  with technique names; status objective reached.
- Static ATT&CK catalog: 867 enterprise techniques/sub-techniques downloaded
  once from MITRE CTI and embedded (`internal/attack/techniques.json`, 100 KB).
  No runtime ATT&CK API dependency.
- Kill-chain stages: recon → initial_access → execution → persistence →
  privilege_escalation → lateral_movement → objective. The first tagged tactic
  places a finding/node; untagged items appear in objective.

## 3. DFIR handoff

- DFIR added incident notes to the demo task and finding via the UI/API; notes
  render inline on task/finding screens.
- Campaign incident timeline export: **110,732 bytes**, standalone Markdown with
  chronological tool calls + findings + approvals and task/goal context.
- Task incident timeline export: **3,428 bytes**, same format.
- Exports are served by `/api/campaigns/{id}/incident-timeline.md` and
  `/api/tasks/{id}/incident-timeline.md` and do not require the UI.

## 4. Blue team

- Findings/traffic sanitized toggle defaults **on and locked** for blue.
- Server-side blue response: `poc={}`, evidence `request={}`, `response={}`;
  raw commands/exploit strings are not sent. The UI showed the sanitized notice
  and no replay control.
- Blue set `detected=yes` on a finding; the detected tri-state is stored and
  shown in the finding list/detail.
- Blue can read findings and coverage graph; tasks, approvals, LLM profiles and
  campaign endpoints return 403.

## 5. Patch workflow

- Statuses added: `open → assigned → patched → retest_requested →
  verified_fixed | reopened` (legacy `unverified/verified/fixed/wont_fix` kept
  for compatibility).
- Patch assigned a DVWA finding to `patch1`, moved it to `patched`, and was
  blocked from `verified_fixed` (403).
- Patch triggered a real retester session. The retest returned
  `still_reproducible`; the manager moved the finding to **`reopened`** and the
  UI showed the retest history. Patch cannot self-certify a fix.
- `assigned_to` is stored; the patch findings view defaults to “my assigned”.

## 6. Notifications

A local stub webhook captured exactly one outbound call per event:

1. `finding.created` for a high finding (threshold `medium` in the test).
2. `campaign.objective_reached` when the campaign status changed.
3. `approval.pending` after the configured 1-minute age (janitor).

The stub webhook and test env URL were removed after verification; configure
`HACKBOT_NOTIFY_WEBHOOK_URL`, `HACKBOT_NOTIFY_MIN_SEVERITY` and
`HACKBOT_NOTIFY_APPROVAL_AGE` for the team’s Slack-compatible endpoint.

## Verification commands

```bash
go test ./...
go test -race ./internal/httpapi/...
go test ./internal/httpapi -run 'TestRoleRouteMatrix|TestPatchTransitionAllowed|TestBlueSanitization' -v
go vet ./... && gofmt -l .
cd web && npx tsc --noEmit && npm run build
```

All green. UI screenshots: `/tmp/opencode/p5-campaign.png`,
`/tmp/opencode/p5-blue-finding3.png`, `/tmp/opencode/p5-patch-finding3.png`.
Campaign/timeline exports: `/tmp/opencode/p5-campaign-ui-timeline.md`,
`/tmp/opencode/p5-campaign-timeline.md`, `/tmp/opencode/p5-task-timeline.md`.
Webhook evidence: `/tmp/opencode/p5-webhook/events.jsonl`.

## Assumptions / limits

- The campaign is seeded/created against the existing DEMO + Pentest Ground
  tasks; it is not baked into `seed_demo.sql`.
- ATT&CK stage mapping is a display heuristic (first tactic) over the static
  bundle, not a full ATT&CK database.
- Sanitization is server-enforced for blue and opt-in for other roles via
  `sanitized=1`; patch/DFIR can see raw evidence as their workflows require.
- Notifications are one-way Slack-compatible webhooks (one call/event, no retry
  and no preferences UI).
- Audit records route/resource metadata, not request bodies or secrets.
- No changes were made to engine execution, scope/approval gate ordering or
  driver/gate semantics.

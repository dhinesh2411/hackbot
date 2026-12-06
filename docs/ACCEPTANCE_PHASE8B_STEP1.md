# Phase 8b Step 1 acceptance — principals & sessions

Date: 2026-12-06. Step 1 only; Step 2 was not started.

## Implemented
- Migration `0013_phase8b_principals.sql`:
  - `principals` (engagement-scoped name, role_label, auth_method, JSON login macro)
  - `principal_sessions` (encrypted state, captured_at, expires_at)
  - nullable `evidence.principal_id` (existing rows stay NULL; no backfill guessing)
- AES-256-GCM encryption reuses the existing `HACKBOT_ENCRYPTION_KEY` via
  `internal/cryptoutil`; no second key.
- API: principals CRUD, login-macro storage, encrypted session save/get,
  test-login, evidence `principal_id`.
- Browser bridge: `login` action executes `{action,selector,value}` macro steps
  (navigate/fill/click/wait_for/totp-fill) and captures cookies + storageState;
  `use_session` restores cookies/localStorage.
- Worker tools: `hackbot_login(principal_id)` and `hackbot_as(principal_id)`;
  active principal is applied to HTTP request headers/cookies and all
  browser/tool evidence writes.
- Principals UI under the engagement context: CRUD, login-macro JSON editor,
  test login.

## Live acceptance evidence
Lab: `http://127.0.0.1:18080` (alice=user, bob=admin; role-gated `/api/me`).

- Created `regular_user` (`role_label=user`) and `admin`
  (`role_label=admin`) in engagement `3b499ae5-499e-43f0-b445-248434e60044`.
- `test-login` for both returned HTTP 200 and created distinct session rows.
- `principal_sessions.session_state_encrypted` lengths: **330 bytes** each
  (DB query, not plaintext).
- Restored session and navigated `/api/me`:
  - `regular_user` → `{"role":"user","secret":"USER-ONLY"}`
  - `admin` → `{"role":"admin","secret":"ADMIN-ONLY"}`
- Evidence API writes tagged with each principal returned the corresponding
  `principal_id`.
- Principals page built and live; no console errors on page load.

## Not yet done
- Step 2 traffic recorder/HAR, replay-as-principal diff, traffic UI note.
- Step 3 endpoint inventory/coverage matrix.
- Step 4 fingerprint/verifier.

Known limitation carried into Step 2 design: shell/registry tool traffic will be
explicitly shown as not captured in the traffic screen and KNOWN_LIMITATIONS;
browser + HTTP-tool traffic is the Step 2 capture boundary.

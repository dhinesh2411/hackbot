# Per-principal browser isolation smoke test

Run this manually against a disposable local target (the bridge requires a
running Chromium and a valid Hackbot API scope callback):

1. Start the bridge with `HACKBOT_BROWSER_TOKEN` and `PORT` set.
2. Create two principals in one engagement/session, e.g. `principal-a` and
   `principal-b`, with distinct cookie states.
3. POST `/action` with `{"action":"use_session","task_id":"t","session_id":"s",
   "principal_id":"principal-a","state":{"cookies":[{"name":"sid","value":"a"}]}}`.
4. Repeat with `principal_id":"principal-b"` and a cookie value of `b`.
5. For each principal, POST a `get_dom_text` or target-page request and inspect
   the target's cookie header/server echo. `principal-a` must only ever send
   `sid=a`; `principal-b` must only send `sid=b`.
6. POST `/action` with `{"action":"close","task_id":"t","session_id":"s",
   "principal_id":"principal-a"}` and verify `principal-b` still responds.
7. Repeat with no `principal_id` and verify it uses the separate `default`
   context.

Expected: three distinct Playwright contexts keyed as
`taskId:sessionId:principalId` (or `:default`), no shared cookie jar, and
closing one principal leaves the others alive.

## WebSocket scope smoke

1. Serve a page on an in-scope origin that opens
   `new WebSocket("wss://evil.example/socket")` after a click.
2. Drive that click through `hackbot_browser`; expect the socket to close with
   code `1008`, a `scope_blocked` tool call, a denied `browser_scope_gate`
   approval, and a `scope_violation` SSE event.
3. Repeat with an in-scope WebSocket endpoint allowed by the engagement scope;
   it must connect and appear in the bridge's WebSocket frame capture.

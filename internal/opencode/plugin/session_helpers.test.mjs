import test from "node:test"
import assert from "node:assert/strict"
import {
  buildPrincipalAuth,
  cookieHeaderFromJar,
  isIdempotentMethod,
  isSessionExpired,
  principalContextKey,
  mergeSetCookie,
  splitSetCookieHeader,
  shouldRetry401,
  shouldRetryAuth,
  shouldRetryRequest,
} from "./session_helpers.mjs"

test("isSessionExpired only accepts active future sessions", () => {
  assert.equal(isSessionExpired(null), true)
  assert.equal(isSessionExpired({ status: "expired" }), true)
  assert.equal(isSessionExpired({ status: "active" }), false)
  assert.equal(isSessionExpired({ status: "active", expires_at: new Date(Date.now() + 60000).toISOString() }), false)
  assert.equal(isSessionExpired({ status: "active", expires_at: new Date(Date.now() - 1000).toISOString() }), true)
})

test("shouldRetryAuth retries only 401, exactly once", () => {
  assert.equal(shouldRetry401(401, false), true)
  assert.equal(shouldRetry401(403, false), false)
  assert.equal(shouldRetry401(500, false), false)
  assert.equal(shouldRetry401(401, true), false)
  assert.equal(shouldRetryAuth(401, false), true)
  assert.equal(shouldRetryAuth(403, false), false)
})

test("principalContextKey isolates browser URL maps per principal", () => {
  assert.equal(principalContextKey("principal-a"), "principal-a")
  assert.equal(principalContextKey("principal-b"), "principal-b")
  assert.notEqual(principalContextKey("principal-a"), principalContextKey("principal-b"))
  assert.equal(principalContextKey(""), "default")
  const urls = new Map()
  urls.set(principalContextKey("principal-a"), "https://a.example/")
  urls.set(principalContextKey("principal-b"), "https://b.example/")
  assert.equal(urls.get(principalContextKey("principal-a")), "https://a.example/")
  assert.equal(urls.get(principalContextKey("principal-b")), "https://b.example/")
})

test("retry policy permits one 401 retry only when safe or explicit", () => {
  assert.equal(shouldRetryRequest(401, "GET", false), true)
  assert.equal(shouldRetryRequest(401, "POST", false), false)
  assert.equal(shouldRetryRequest(401, "POST", true), true)
  assert.equal(shouldRetryRequest(401, "PATCH", true), true)
  assert.equal(shouldRetryRequest(403, "GET", true), false)
  assert.equal(shouldRetryRequest(401, "GET", true, true), false)
})

test("isIdempotentMethod identifies safe methods", () => {
  for (const m of ["GET", "get", "HEAD", "OPTIONS"]) assert.equal(isIdempotentMethod(m), true)
  for (const m of ["POST", "PUT", "PATCH", "DELETE", ""]) assert.equal(isIdempotentMethod(m), false)
})

test("buildPrincipalAuth merges static/state headers and cookie jar", () => {
  const principal = { auth_method: "bearer", token_storage_key: "tok", auto_login: true }
  const auth = buildPrincipalAuth(principal, {
    static_headers: { "X-Static": "s", Authorization: "Bearer static" },
    state: {
      headers: { "x-static": "state-wins" },
      cookies: [{ name: "sid", value: "abc", domain: "app", path: "/" }],
      storage: { origins: [{ origin: "https://app", localStorage: [{ name: "tok", value: "local" }] }] },
    },
    session: { status: "active", expires_at: "2030-01-01T00:00:00Z" },
  })
  assert.equal(auth.headers.Authorization, "Bearer static")
  assert.equal(auth.headers["x-static"], "state-wins")
  assert.equal(auth.cookies, "sid=abc")
  assert.equal(auth.jar.length, 1)
  assert.equal(auth.status, "active")
  assert.equal(auth.autoLogin, true)
})

test("splitSetCookieHeader does not split Expires dates", () => {
  const headers = splitSetCookieHeader(
    "sid=abc; Path=/; Expires=Wed, 21 Oct 2030 07:28:00 GMT, theme=dark; Path=/",
  )
  assert.equal(headers.length, 2)
  assert.match(headers[0], /Expires=Wed, 21 Oct 2030/)
  assert.equal(headers[1], "theme=dark; Path=/")
})

test("mergeSetCookie rotates, appends, and deletes by name/domain/path", () => {
  const jar = [{ name: "sid", value: "old", domain: "app.example.com", path: "/" }]
  let next = mergeSetCookie(jar, [
    "sid=new; Path=/; Domain=app.example.com; Max-Age=60",
    "theme=dark; Path=/; Domain=app.example.com",
  ])
  const sid = next.find((c) => c.name === "sid")
  assert.equal(sid.value, "new")
  assert.ok(sid.expires)
  assert.equal(next.find((c) => c.name === "theme").value, "dark")
  next = mergeSetCookie(next, "sid=gone; Path=/; Domain=app.example.com; Max-Age=0")
  assert.equal(next.find((c) => c.name === "sid"), undefined)
  assert.equal(cookieHeaderFromJar(next), "theme=dark")
})

test("mergeSetCookie inherits domain/path when Set-Cookie omits them", () => {
  const jar = [{ name: "sid", value: "old", domain: "app.example.com", path: "/" }]
  const next = mergeSetCookie(jar, ["sid=rotated; HttpOnly"])
  assert.equal(next[0].domain, "app.example.com")
  assert.equal(next[0].path, "/")
  assert.equal(next[0].value, "rotated")
})

// Pure session helpers shared by the Hackbot plugin and its Node tests.

export function isSessionExpired(meta) {
  if (!meta) return true
  const status = String(meta.status || "").toLowerCase()
  if (status !== "active") return true
  const raw = meta.expires_at
  if (!raw) return false
  const parsed = Date.parse(String(raw))
  return Number.isFinite(parsed) && parsed <= Date.now()
}

export function shouldRetry401(status, alreadyRetried) {
  if (alreadyRetried) return false
  return Number(status) === 401
}

export const shouldRetryAuth = shouldRetry401

export function principalContextKey(principalId) {
  return principalId ? String(principalId) : "default"
}

export function isIdempotentMethod(method) {
  const m = String(method || "").toUpperCase()
  return m === "GET" || m === "HEAD" || m === "OPTIONS"
}

export function shouldRetryRequest(status, method, retryOnAuth, alreadyRetried = false) {
  if (!shouldRetry401(status, alreadyRetried)) return false
  return isIdempotentMethod(method) || retryOnAuth === true
}

function hasHeader(headers, name) {
  const l = String(name).toLowerCase()
  return Object.keys(headers || {}).some((k) => k.toLowerCase() === l)
}

export function buildPrincipalAuth(principal, sessionResp) {
  const state = sessionResp && sessionResp.state ? sessionResp.state : {}
  const staticHeaders = sessionResp && sessionResp.static_headers && typeof sessionResp.static_headers === "object"
    ? sessionResp.static_headers
    : {}
  const merged = new Map()
  for (const [k, v] of Object.entries(staticHeaders)) {
    merged.set(String(k).toLowerCase(), [String(k), String(v)])
  }
  for (const [k, v] of Object.entries(state.headers || {})) {
    merged.set(String(k).toLowerCase(), [String(k), String(v)])
  }
  const headers = {}
  for (const [, pair] of merged) headers[pair[0]] = pair[1]
  if (String(principal && principal.auth_method || "").toLowerCase() === "bearer" &&
      principal && principal.token_storage_key && !hasHeader(headers, "authorization")) {
    const origins = state && state.storage && Array.isArray(state.storage.origins) ? state.storage.origins : []
    for (const origin of origins) {
      const items = Array.isArray(origin.localStorage) ? origin.localStorage : []
      const hit = items.find((x) => x && x.name === principal.token_storage_key)
      if (hit && hit.value) {
        headers.Authorization = "Bearer " + hit.value
        break
      }
    }
  }
  const jar = Array.isArray(state.cookies) ? state.cookies.map((c) => ({ ...c })) : []
  const session = sessionResp && sessionResp.session ? sessionResp.session : {}
  return {
    headers,
    cookies: cookieHeaderFromJar(jar),
    jar,
    status: String(session.status || ""),
    expiresAt: session.expires_at || null,
    autoLogin: !!(principal && principal.auto_login),
  }
}

export function splitSetCookieHeader(raw) {
  const text = String(raw || "")
  if (!text.trim()) return []
  // A comma starts a new cookie only when followed by a cookie name and '='.
  // This deliberately leaves Expires=Wed, 21 Oct ... intact.
  return text.split(/,(?=\s*[!#$%&'*+\-.^_`|~0-9A-Za-z]+=)/).map((s) => s.trim()).filter(Boolean)
}

function parseSetCookie(header) {
  const text = String(header || "").trim()
  if (!text) return null
  const parts = text.split(";")
  const first = parts.shift() || ""
  const eq = first.indexOf("=")
  if (eq <= 0) return null
  const cookie = {
    name: first.slice(0, eq).trim(),
    value: first.slice(eq + 1).trim(),
    domain: "",
    path: "",
    expires: "",
  }
  if (cookie.name === "") return null
  if (cookie.value.length >= 2 && cookie.value[0] === '"' && cookie.value[cookie.value.length - 1] === '"') {
    cookie.value = cookie.value.slice(1, -1)
  }
  const attrs = {}
  for (const part of parts) {
    const i = part.indexOf("=")
    if (i > 0) attrs[part.slice(0, i).trim().toLowerCase()] = part.slice(i + 1).trim()
  }
  if (attrs.domain) cookie.domain = attrs.domain.replace(/^\./, "").toLowerCase()
  if (attrs.path) cookie.path = attrs.path
  const maxAge = attrs["max-age"] !== undefined ? Number(attrs["max-age"]) : undefined
  let deletion = false
  if (maxAge !== undefined && Number.isFinite(maxAge)) {
    if (maxAge <= 0) deletion = true
    else cookie.expires = new Date(Date.now() + maxAge * 1000).toISOString()
  } else if (attrs.expires) {
    const parsed = Date.parse(attrs.expires)
    if (Number.isFinite(parsed)) {
      if (parsed <= Date.now()) deletion = true
      else cookie.expires = new Date(parsed).toISOString()
    }
  }
  return { cookie, deletion }
}

function cookieKey(cookie) {
  return String(cookie.name || "") + "\u0000" + String(cookie.domain || "") + "\u0000" + String(cookie.path || "/")
}

// mergeSetCookie returns a new cookie-array with Set-Cookie headers applied.
// Cookies are keyed by name+domain+path; Max-Age/Expires deletions remove an
// existing entry. Default domain/path are inherited from a matching cookie.
export function mergeSetCookie(jar, setCookieHeaders) {
  const out = Array.isArray(jar) ? jar.map((c) => ({ ...c })) : []
  let headers = setCookieHeaders
  if (!Array.isArray(headers)) headers = headers ? splitSetCookieHeader(headers) : []
  for (const header of headers) {
    const parsed = parseSetCookie(header)
    if (!parsed) continue
    let { cookie } = parsed
    if (!cookie.domain || !cookie.path) {
      const previous = out.find((c) => c && c.name === cookie.name)
      if (previous) {
        if (!cookie.domain) cookie.domain = previous.domain || ""
        if (!cookie.path) cookie.path = previous.path || "/"
      }
    }
    if (!cookie.path) cookie.path = "/"
    const key = cookieKey(cookie)
    if (parsed.deletion) {
      for (let i = out.length - 1; i >= 0; i--) {
        if (cookieKey(out[i]) === key) out.splice(i, 1)
      }
      continue
    }
    const index = out.findIndex((c) => cookieKey(c) === key)
    if (index >= 0) out[index] = cookie
    else out.push(cookie)
  }
  return out
}

export function cookieHeaderFromJar(jar) {
  if (!Array.isArray(jar)) return ""
  return jar
    .filter((c) => c && c.name)
    .map((c) => String(c.name) + "=" + String(c.value == null ? "" : c.value))
    .join("; ")
}

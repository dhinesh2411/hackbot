// Hackbot opencode plugin.
//
// Registers native tools (codemode:false) and routes EVERY tool call through the
// Hackbot gate before it can touch the network or a shell. The plugin is written
// to be self-contained: the Go orchestrator writes it into each isolated
// workspace and supplies configuration via environment variables.

import { Plugin } from "@opencode/plugin"
import { mkdir, rename, writeFile } from "node:fs/promises"
import { join, resolve, sep } from "node:path"
import { spawn } from "node:child_process"
import { createHash } from "node:crypto"
import { buildPrincipalAuth, cookieHeaderFromJar, isSessionExpired, mergeSetCookie, principalContextKey, shouldRetryRequest, splitSetCookieHeader } from "./session_helpers.mjs"

const API = (process.env.HACKBOT_API_URL || "").replace(/\/+$/, "")
const TOKEN = process.env.HACKBOT_API_TOKEN || ""
const TASK_ID = process.env.HACKBOT_TASK_ID || ""
const SESSION_ID = process.env.HACKBOT_SESSION_ID || ""
const INTENT_NODE_ID = process.env.HACKBOT_INTENT_NODE_ID || ""
const WORKSPACE = process.env.HACKBOT_WORKSPACE || process.cwd()
const OUTPUT_DIR = process.env.HACKBOT_OUTPUT_DIR || join(WORKSPACE, "output")
const APPROVAL_TIMEOUT_MS = intEnv("HACKBOT_APPROVAL_TIMEOUT_MS", 30 * 60 * 1000)
const HTTP_TIMEOUT_MS = intEnv("HACKBOT_HTTP_TIMEOUT_MS", 30000)
const COMMAND_TIMEOUT_MS = intEnv("HACKBOT_COMMAND_TIMEOUT_MS", 120000)
const EVIDENCE_MAX_BYTES = intEnv("HACKBOT_EVIDENCE_MAX_BYTES", 256 * 1024)
const MODEL_BODY_MAX_BYTES = intEnv("HACKBOT_TOOL_BODY_MAX_BYTES", 32 * 1024)
const EVIDENCE_THRESHOLD = (process.env.HACKBOT_FINDING_EVIDENCE_THRESHOLD || "high").toLowerCase()
const SEVERITY_RANK = { info: 0, low: 1, medium: 2, high: 3, critical: 4 }
const AGENT_ROLE = process.env.HACKBOT_AGENT_ROLE || ""
const BROWSER_URL = (process.env.HACKBOT_BROWSER_URL || "").replace(/\/+$/, "")
const BROWSER_TOKEN = process.env.HACKBOT_BROWSER_TOKEN || ""
const DISABLE_HTTP_SHELL = process.env.HACKBOT_DISABLE_HTTP_SHELL === "1"
const REGISTRY_TOOLS = (() => {
  try {
    const v = JSON.parse(process.env.HACKBOT_TOOLS_JSON || "[]")
    return Array.isArray(v) ? v : []
  } catch { return [] }
})()
let browserCurrentURLs = new Map()
let browserReady = new Set()
let activePrincipalID = ""
let activePrincipalHeaders = {}
let activePrincipalCookies = ""
let activePrincipalStatus = ""
let activePrincipalExpiresAt = null
let activePrincipalAutoLogin = false
let activePrincipalCookieJar = []

function intEnv(name, def) {
  const n = Number.parseInt(process.env[name] || "", 10)
  return Number.isFinite(n) && n > 0 ? n : def
}

function sleep(ms) {
  return new Promise((r) => setTimeout(r, ms))
}

function requireConfig() {
  const missing = []
  if (!API) missing.push("HACKBOT_API_URL")
  if (!TOKEN) missing.push("HACKBOT_API_TOKEN")
  if (!TASK_ID) missing.push("HACKBOT_TASK_ID")
  if (!SESSION_ID) missing.push("HACKBOT_SESSION_ID")
  if (missing.length) {
    throw new Error("hackbot plugin missing env: " + missing.join(", "))
  }
}

async function apiFetch(path, options = {}) {
  const headers = {
    "content-type": "application/json",
    authorization: "Bearer " + TOKEN,
    ...(options.headers || {}),
  }
  const res = await fetch(API + path, { ...options, headers })
  const text = await res.text()
  let body = null
  if (text) {
    try { body = JSON.parse(text) } catch { body = null }
  }
  return { res, body, text }
}

async function gate(toolName, input) {
  const sent = await apiFetch("/api/tasks/" + TASK_ID + "/tool-calls", {
    method: "POST",
    body: JSON.stringify({
      session_id: SESSION_ID,
      tool_name: toolName,
      input: input ?? {},
    }),
  })
  if (sent.res.status === 200) {
    if (!sent.body || !sent.body.tool_call_id) throw new Error("gate: empty tool_call_id")
    return { toolCallId: sent.body.tool_call_id, decision: sent.body.decision }
  }
  if (sent.res.status === 202) {
    if (!sent.body || !sent.body.approval_id || !sent.body.tool_call_id) {
      throw new Error("gate: pending without approval_id")
    }
    const deadline = Date.now() + APPROVAL_TIMEOUT_MS
    while (Date.now() < deadline) {
      await sleep(1000)
      const cur = await apiFetch("/api/approvals/" + sent.body.approval_id)
      if (cur.res.status === 404) throw new Error("gate: approval disappeared")
      const decision = cur.body && cur.body.decision
      if (decision === "approved") {
        return { toolCallId: sent.body.tool_call_id, decision }
      }
      if (decision === "denied" || decision === "expired") {
        const reason = (cur.body && cur.body.reason) || ""
        throw new Error("gate: tool call " + decision + (reason ? ": " + reason : ""))
      }
    }
    throw new Error("gate: approval timed out")
  }
  const msg = (sent.body && sent.body.error && sent.body.error.message) || sent.text || ("gate denied HTTP " + sent.res.status)
  throw new Error(msg)
}

async function finish(toolCallId, status, output, errorMessage, evidenceId) {
  if (!toolCallId) return
  const payload = { status, error: errorMessage || "" }
  if (output !== undefined && output !== null) payload.output = output
  if (evidenceId) payload.evidence_id = evidenceId
  try {
    const r = await apiFetch("/api/tool-calls/" + toolCallId, { method: "PATCH", body: JSON.stringify(payload) })
    if (r.res.status >= 300) console.error("hackbot: finish failed", r.res.status, r.text.slice(0, 300))
  } catch (e) {
    console.error("hackbot: finish error", String(e))
  }
}

async function postEvidence(payload) {
  const r = await apiFetch("/api/evidence", { method: "POST", body: JSON.stringify(payload) })
  if (r.res.status !== 201) {
    throw new Error("evidence capture failed: " + ((r.body && r.body.error && r.body.error.message) || r.text))
  }
  return r.body
}

function normalizeHeaders(input) {
  const out = {}
  if (input && typeof input === "object") {
    for (const [k, v] of Object.entries(input)) {
      if (v === undefined || v === null) continue
      out[String(k)] = String(v)
    }
  }
  return out
}

function hasHeader(headers, name) {
  const l = name.toLowerCase()
  return Object.keys(headers).some((k) => k.toLowerCase() === l)
}

async function readCapped(res, maxBytes) {
  if (!res.body) return { text: "", truncated: false }
  const reader = res.body.getReader()
  const chunks = []
  let total = 0
  let truncated = false
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    if (!value) continue
    total += value.length
    if (total > maxBytes) {
      const keep = maxBytes - (total - value.length)
      if (keep > 0) chunks.push(value.slice(0, keep))
      truncated = true
      try { await reader.cancel() } catch {}
      break
    }
    chunks.push(value)
  }
  const size = chunks.reduce((n, c) => n + c.length, 0)
  const merged = new Uint8Array(size)
  let off = 0
  for (const c of chunks) { merged.set(c, off); off += c.length }
  return { text: new TextDecoder().decode(merged), truncated }
}

function abortableSignal(context) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(new Error("timeout")), HTTP_TIMEOUT_MS)
  const onAbort = () => controller.abort(context && context.signal && context.signal.reason)
  if (context && context.signal) {
    if (context.signal.aborted) controller.abort(context.signal.reason)
    else context.signal.addEventListener("abort", onAbort, { once: true })
  }
  return {
    signal: controller.signal,
    cleanup() {
      clearTimeout(timer)
      if (context && context.signal) context.signal.removeEventListener("abort", onAbort)
    },
  }
}

function buildMultipart(spec) {
  if (!spec || typeof spec !== "object") throw new Error("multipart: object required")
  const form = new FormData()
  const fields = {}
  if (spec.fields && typeof spec.fields === "object") {
    for (const [k, v] of Object.entries(spec.fields)) {
      if (v === undefined || v === null) continue
      fields[String(k)] = String(v)
      form.append(String(k), String(v))
    }
  }
  const files = []
  const items = Array.isArray(spec.files) ? spec.files : []
  let total = 0
  for (const f of items) {
    const field = String(f.field || "").trim()
    if (!field) throw new Error("multipart: file field is required")
    const filename = String(f.filename || "file.bin")
    const type = String(f.content_type || "application/octet-stream")
    const b64 = String(f.content_b64 || "")
    if (!b64) throw new Error("multipart: content_b64 is required for " + field)
    let buf
    try { buf = Buffer.from(b64, "base64") } catch { throw new Error("multipart: invalid base64 for " + field) }
    total += buf.length
    if (total > 5*1024*1024) throw new Error("multipart: files exceed 5 MiB")
    form.append(field, new Blob([buf], { type }), filename)
    files.push({ field, filename, content_type: type, size: buf.length, sha256: createHash("sha256").update(buf).digest("hex"), content_b64: b64 })
  }
  // Evidence bodies are capped by the API; keep small files replayable and
  // mark larger ones as metadata-only rather than sending an empty file.
  if (total > 1200 * 1024) {
    for (const f of files) f.content_b64 = ""
  }
  return { form, fields, files }
}

async function httpRequest(input, context) {
  const method = String(input.method || "GET").toUpperCase()
  const url = String(input.url || "")
  if (!/^https?:\/\//i.test(url)) throw new Error("http_request: url must be http(s)")
  const explicitPrincipalID = String(input.principal_id || "").trim()
  let ctx = explicitPrincipalID ? await loadPrincipalAuthContext(explicitPrincipalID) : activeAuthContext()
  const autoLogin = input.auto_login === undefined ? ctx.auth.autoLogin : input.auto_login === true
  if (autoLogin && ctx.principalID && isSessionExpired(contextSessionMeta(ctx))) {
    ctx = await performPrincipalLoginFor(ctx.principalID, { activate: ctx.active })
  }
  const coverage = input.vulnerability_class && input.coverage_result
    ? { vulnerability_class: String(input.vulnerability_class), result: String(input.coverage_result) }
    : null
  const headers = requestHeaders(input.headers, ctx)
  let body = input.body
  let bodyB64 = ""
  if (input.body_b64 !== undefined && input.body_b64 !== null && input.body_b64 !== "") {
    if (body !== undefined && body !== null) throw new Error("http_request: use body or body_b64, not both")
    try { body = Buffer.from(String(input.body_b64), "base64") } catch { throw new Error("http_request: body_b64 is not valid base64") }
    if (body.length > 1200 * 1024) throw new Error("http_request: body_b64 exceeds the 1.2 MiB replay cap")
    bodyB64 = String(input.body_b64)
    if (!hasHeader(headers, "content-type")) headers["content-type"] = "application/octet-stream"
  } else if (body !== undefined && body !== null && typeof body !== "string") {
    body = JSON.stringify(body)
    if (!hasHeader(headers, "content-type")) headers["content-type"] = "application/json"
  }
  let form = null
  let multipartMeta = null
  if (input.multipart) {
    if (body !== undefined && body !== null) throw new Error("http_request: use body or multipart, not both")
    const built = buildMultipart(input.multipart)
    form = built.form
    multipartMeta = { fields: built.fields, files: built.files }
    for (const k of Object.keys(headers)) {
      const l = k.toLowerCase()
      if (l === "content-type" || l === "content-length") delete headers[k]
    }
    if (method === "GET" || method === "HEAD") throw new Error("http_request: multipart requires POST/PUT/PATCH")
  }
  if (form === null && body !== undefined && body !== null) headers["content-length"] = String(Buffer.byteLength(body))

  const gateMultipart = multipartMeta
    ? { fields: multipartMeta.fields, files: multipartMeta.files.map((f) => ({ field: f.field, filename: f.filename, content_type: f.content_type, size: f.size, sha256: f.sha256 })) }
    : undefined
  const g = await gate("hackbot_http_request", {
    method, url, headers,
    body: form === null ? body : undefined,
    body_b64: bodyB64 || undefined,
    multipart: gateMultipart,
    vulnerability_class: coverage ? coverage.vulnerability_class : undefined,
    coverage_result: coverage ? coverage.result : undefined,
    principal_id: ctx.principalID || null,
  })
  const ab = abortableSignal(context)
  try {
    const doFetch = async (requestHeaderSet, requestCtx) => {
      const res = await fetch(url, {
        method,
        headers: requestHeaderSet,
        body: form !== null ? form : (body === undefined || body === null ? undefined : body),
        redirect: "manual",
        signal: ab.signal,
      })
      const capped = await readCapped(res, EVIDENCE_MAX_BYTES)
      await applySetCookies(res, requestCtx)
      return { res, capped }
    }

    const original = await doFetch(headers, ctx)
    let chosen = original
    let hint = ""
    if (original.res.status === 403) {
      hint = "403 is authorization, not expiry"
    } else if (shouldRetryRequest(original.res.status, method, input.retry_on_auth) && autoLogin && ctx.principalID) {
      try {
        ctx = await performPrincipalLoginFor(ctx.principalID, { activate: ctx.active })
        const retryHeaders = requestHeaders(input.headers, ctx)
        const retry = await doFetch(retryHeaders, ctx)
        if (retry.res.status === 401 || retry.res.status === 403) {
          hint = "auto-login retried once after HTTP " + original.res.status + "; request still failed"
          chosen = original
        } else {
          chosen = retry
          hint = "auto-login retried once after HTTP " + original.res.status
        }
      } catch (e) {
        hint = "auto-login retry failed: " + String(e && e.message ? e.message : e)
        chosen = original
      }
    }

    const respHeaders = Object.fromEntries(chosen.res.headers.entries())
    const preview = chosen.capped.text.slice(0, MODEL_BODY_MAX_BYTES)
    const evidence = await postEvidence({
      task_id: TASK_ID,
      request: form !== null
        ? { method, url, headers, multipart: multipartMeta }
        : { method, url, headers, body: bodyB64 ? null : (body === undefined ? null : body), body_b64: bodyB64 || undefined },
      response: { status: chosen.res.status, headers: respHeaders, body: chosen.capped.text, truncated: chosen.capped.truncated },
      method,
      url,
      status_code: chosen.res.status,
      source: "tool",
      coverage: coverage || undefined,
      principal_id: ctx.principalID || null,
    })
    const out = {
      status: chosen.res.status,
      headers: respHeaders,
      body: preview,
      body_truncated: chosen.capped.truncated || chosen.capped.text.length > preview.length,
      evidence_id: evidence.id,
      principal_id: ctx.principalID || null,
    }
    if (hint) out.hint = hint
    await finish(g.toolCallId, "completed", out, "", evidence.id)
    return { content: JSON.stringify(out) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  } finally {
    ab.cleanup()
  }
}

function safeEnv() {
  const env = {
    PATH: process.env.PATH || "/opt/hackbot-tools:/usr/local/bin:/usr/bin:/bin",
    HOME: WORKSPACE,
    TMPDIR: join(WORKSPACE, "tmp"),
    LANG: process.env.LANG || "C.UTF-8",
    LC_ALL: process.env.LC_ALL || process.env.LANG || "C.UTF-8",
    TERM: process.env.TERM || "dumb",
  }
  if (process.env.TZ) env.TZ = process.env.TZ
  return env
}

function resolveCwd(input) {
  if (!input.cwd) return WORKSPACE
  const p = resolve(WORKSPACE, String(input.cwd))
  if (p !== WORKSPACE && !p.startsWith(WORKSPACE + sep)) {
    throw new Error("run_command: cwd must stay inside the workspace")
  }
  return p
}

function runShell(command, cwd, context) {
  return new Promise((resolvePromise, reject) => {
    const child = spawn("/bin/bash", ["-lc", command], {
      cwd,
      env: safeEnv(),
      detached: true,
      stdio: ["ignore", "pipe", "pipe"],
    })
    let stdout = ""
    let stderr = ""
    let truncated = false
    const cap = EVIDENCE_MAX_BYTES
    const collect = (stream, which) => {
      stream.on("data", (chunk) => {
        const s = chunk.toString("utf8")
        if (which === "out") {
          if (stdout.length < cap) stdout += s.slice(0, cap - stdout.length)
          else truncated = true
        } else {
          if (stderr.length < cap) stderr += s.slice(0, cap - stderr.length)
          else truncated = true
        }
      })
    }
    collect(child.stdout, "out")
    collect(child.stderr, "err")
    let finished = false
    const kill = () => {
      try { process.kill(-child.pid, "SIGKILL") } catch { try { child.kill("SIGKILL") } catch {} }
    }
    const timer = setTimeout(kill, COMMAND_TIMEOUT_MS)
    const onAbort = () => kill()
    if (context && context.signal) {
      if (context.signal.aborted) kill()
      else context.signal.addEventListener("abort", onAbort, { once: true })
    }
    const done = (code, signal) => {
      if (finished) return
      finished = true
      clearTimeout(timer)
      if (context && context.signal) context.signal.removeEventListener("abort", onAbort)
      resolvePromise({ code: code === null ? -1 : code, signal: signal || "", stdout, stderr, truncated })
    }
    child.on("error", (e) => {
      if (finished) return
      finished = true
      clearTimeout(timer)
      reject(e)
    })
    child.on("close", done)
  })
}

async function runCommand(input, context) {
  const command = String(input.command || "")
  if (!command.trim()) throw new Error("run_command: empty command")
  const cwd = resolveCwd(input)
  const g = await gate("hackbot_run_command", { command, cwd })
  try {
    const out = await runShell(command, cwd, context)
    const preview = {
      exit_code: out.code,
      signal: out.signal,
      stdout: out.stdout.slice(0, MODEL_BODY_MAX_BYTES),
      stderr: out.stderr.slice(0, MODEL_BODY_MAX_BYTES),
      truncated: out.truncated || out.stdout.length > MODEL_BODY_MAX_BYTES || out.stderr.length > MODEL_BODY_MAX_BYTES,
    }
    await finish(g.toolCallId, "completed", preview, out.code === 0 ? "" : "exit " + out.code)
    return { content: JSON.stringify(preview) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

function writeAtomic(path, text) {
  const tmp = path + ".tmp-" + process.pid + "-" + Date.now()
  return writeFile(tmp, text, { mode: 0o600 }).then(() => rename(tmp, path))
}

async function writeOutput(name, obj) {
  await mkdir(OUTPUT_DIR, { recursive: true, mode: 0o700 })
  await writeAtomic(join(OUTPUT_DIR, name), JSON.stringify(obj, null, 2))
}

async function submitIntents(input) {
  if (!Array.isArray(input.intents)) throw new Error("submit_intents: intents must be an array")
  const g = await gate("hackbot_submit_intents", input)
  try {
    await writeOutput("intents.json", { intents: input.intents })
    await finish(g.toolCallId, "completed", { count: input.intents.length }, "", null)
    return { content: JSON.stringify({ ok: true, count: input.intents.length }) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

async function submitWorkerReport(input) {
  const g = await gate("hackbot_submit_worker_report", input)
  try {
    await writeOutput("worker_report.json", {
      facts: Array.isArray(input.facts) ? input.facts : [],
      hints: Array.isArray(input.hints) ? input.hints : [],
      new_assets: Array.isArray(input.new_assets) ? input.new_assets : [],
    })
    await finish(g.toolCallId, "completed", { ok: true }, "", null)
    return { content: JSON.stringify({ ok: true }) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

async function recordFinding(input) {
  const title = String(input.title || "").trim()
  if (!title) throw new Error("record_finding: title is required")
  const severity = String(input.severity || "info").toLowerCase()
  if (!(severity in SEVERITY_RANK)) throw new Error("record_finding: invalid severity")
  const evidenceId = input.evidence_id ? String(input.evidence_id) : ""
  const g = await gate("hackbot_record_finding", input)
  try {
    if (SEVERITY_RANK[severity] >= SEVERITY_RANK[EVIDENCE_THRESHOLD] && !evidenceId) {
      const msg = "record_finding: " + severity + " findings require evidence_id; capture evidence with hackbot_http_request first"
      console.warn("hackbot: " + msg)
      await finish(g.toolCallId, "failed", null, msg)
      throw new Error(msg)
    }
    const payload = {
      task_id: TASK_ID,
      title,
      severity,
      poc: input.poc === undefined ? {} : input.poc,
      status: "unverified",
      tool_call_id: g.toolCallId,
      session_id: SESSION_ID,
    }
    for (const k of ["endpoint","method","path","param","vulnerability_class","cvss_vector","cvss_score","vrt","cwe","remediation"]) if (input[k] !== undefined) payload[k] = input[k]
    if (INTENT_NODE_ID) payload.node_id = INTENT_NODE_ID
    if (evidenceId) payload.evidence_id = evidenceId
    const r = await apiFetch("/api/findings", { method: "POST", body: JSON.stringify(payload) })
    if (r.res.status !== 201) {
      const msg = "record_finding failed: " + ((r.body && r.body.error && r.body.error.message) || r.text)
      await finish(g.toolCallId, "failed", null, msg)
      throw new Error(msg)
    }
    const findingId = r.body && r.body.id
    let duplicates = []
    try {
      const q = [title, input.vulnerability_class || "", input.cwe || ""].filter(Boolean).join(" ")
      const h1 = await apiFetch("/api/h1/search?q=" + encodeURIComponent(q) + "&limit=3")
      if (h1.res.ok && h1.body && h1.body.enabled) duplicates = h1.body.items || []
    } catch {}
    const out = { finding_id: findingId, severity, evidence_id: evidenceId || null, possible_duplicates: duplicates }
    if (SEVERITY_RANK[severity] >= SEVERITY_RANK["high"]) {
      out.next_step = "call hackbot_verify_finding with this finding_id before removing the shell/upload/artifact it needs"
    }
    await finish(g.toolCallId, "completed", out, "", evidenceId)
    return { content: JSON.stringify(out) }
  } catch (e) {
    // finish() is idempotent enough: if it already ran failed, this is a no-op
    // update to the same terminal state; guard by only finishing for unexpected errors.
    if (!(e && e.message && String(e.message).startsWith("record_finding"))) {
      await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    }
    throw e
  }
}

async function listFindings(input) {
  const limit = Math.min(Math.max(Number(input.limit) || 20, 1), 100)
  const g = await gate("hackbot_list_findings", { limit })
  try {
    const r = await apiFetch("/api/findings?task_id=" + TASK_ID + "&limit=" + limit)
    if (!r.res.ok) throw new Error("list_findings failed: " + r.text)
    const items = ((r.body && r.body.items) || []).map((f) => ({
      id: f.id,
      title: f.title,
      severity: f.severity,
      status: f.status,
      verification_status: f.verification_status || "unverified",
      evidence_id: f.evidence_id || null,
    }))
    await finish(g.toolCallId, "completed", { count: items.length }, "", null)
    return { content: JSON.stringify({ items }) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

async function oobTool(input) {
  const action = String(input.action || "list").toLowerCase()
  const g = await gate("hackbot_oob", { action, label: input.label || "", hit_id: input.hit_id || "" })
  try {
    let r
    if (action === "new") {
      r = await apiFetch("/api/tasks/" + TASK_ID + "/oob", { method: "POST", body: JSON.stringify({ label: input.label || "" }) })
    } else if (action === "evidence") {
      const hitID = String(input.hit_id || "").trim()
      if (!hitID) throw new Error("oob: hit_id is required for evidence")
      r = await apiFetch("/api/tasks/" + TASK_ID + "/oob/hits/" + encodeURIComponent(hitID) + "/evidence", { method: "POST", body: "{}" })
    } else {
      r = await apiFetch("/api/tasks/" + TASK_ID + "/oob")
    }
    if (!r.res.ok) throw new Error("oob failed: " + r.text)
    const evidenceID = action === "evidence" && r.body && r.body.id ? r.body.id : null
    await finish(g.toolCallId, "completed", r.body, "", evidenceID)
    return { content: JSON.stringify(r.body) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

async function h1Search(input) {
  const query = String(input.query || "").trim()
  if (query.length < 2) throw new Error("h1_search: query must be at least 2 characters")
  const limit = Math.min(Math.max(Number(input.limit) || 5, 1), 20)
  const g = await gate("hackbot_h1_search", { query, limit })
  try {
    const r = await apiFetch("/api/h1/search?q=" + encodeURIComponent(query) + "&limit=" + limit)
    if (!r.res.ok) throw new Error("h1_search failed: " + r.text)
    await finish(g.toolCallId, "completed", r.body, "", null)
    return { content: JSON.stringify(r.body) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

async function redTeamArsenal(input) {
  const query = String(input.query || "").trim()
  const limit = Math.min(Math.max(Number(input.limit) || 8, 1), 20)
  const phase = String(input.phase || "").trim()
  const qs = new URLSearchParams({ limit: String(limit) })
  if (query) qs.set("q", query)
  if (phase) qs.set("phase", phase)
  if (input.native === true) qs.set("native", "1")
  const g = await gate("hackbot_redteam_arsenal", { query, phase, limit })
  try {
    const r = await apiFetch("/api/red-team/arsenal?" + qs.toString())
    if (!r.res.ok) throw new Error("redteam_arsenal failed: " + r.text)
    const items = ((r.body && r.body.items) || []).map((it) => ({
      slug: it.slug, name: it.name, phase: it.phase, kind: it.kind,
      adapter: it.adapter, tool_slug: it.tool_slug, risk_tier: it.risk_tier,
      description: it.description, techniques: it.techniques, url: it.url,
    }))
    const out = { total: r.body.total, items }
    await finish(g.toolCallId, "completed", { count: items.length }, "", null)
    return { content: JSON.stringify(out) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

async function redTeamPlaybook(input) {
  const slug = String(input.slug || "").trim().toLowerCase()
  if (!slug) throw new Error("redteam_playbook: slug is required")
  const g = await gate("hackbot_redteam_playbook", { slug })
  try {
    const r = await apiFetch("/api/red-team/arsenal/" + encodeURIComponent(slug) + "/playbook.md?task_id=" + TASK_ID)
    if (!r.res.ok) throw new Error("redteam_playbook failed: " + r.text)
    await finish(g.toolCallId, "completed", { slug, chars: r.text.length }, "", null)
    return { content: r.text }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

function parseInvocation(raw) {
  if (!raw) return {}
  if (typeof raw === "object") return raw
  try { return JSON.parse(String(raw)) } catch { return {} }
}

function renderArgTemplate(value, target) {
  return String(value).replaceAll("{{target}}", target)
}

function runProcess(command, args, context) {
  return new Promise((resolvePromise, reject) => {
    const child = spawn(command, args, {
      cwd: WORKSPACE,
      env: safeEnv(),
      detached: true,
      stdio: ["ignore", "pipe", "pipe"],
    })
    let stdout = "", stderr = "", truncated = false
    const cap = EVIDENCE_MAX_BYTES
    const collect = (stream, which) => {
      stream.on("data", (chunk) => {
        const s = chunk.toString("utf8")
        if (which === "out") {
          if (stdout.length < cap) stdout += s.slice(0, cap - stdout.length)
          else truncated = true
        } else {
          if (stderr.length < cap) stderr += s.slice(0, cap - stderr.length)
          else truncated = true
        }
      })
    }
    collect(child.stdout, "out")
    collect(child.stderr, "err")
    let finished = false
    const kill = () => {
      try { process.kill(-child.pid, "SIGKILL") } catch { try { child.kill("SIGKILL") } catch {} }
    }
    const timer = setTimeout(kill, COMMAND_TIMEOUT_MS)
    const onAbort = () => kill()
    if (context && context.signal) {
      if (context.signal.aborted) kill()
      else context.signal.addEventListener("abort", onAbort, { once: true })
    }
    const done = (code, signal) => {
      if (finished) return
      finished = true
      clearTimeout(timer)
      if (context && context.signal) context.signal.removeEventListener("abort", onAbort)
      resolvePromise({ code: code === null ? -1 : code, signal: signal || "", stdout, stderr, truncated })
    }
    child.on("error", (e) => {
      if (finished) return
      finished = true
      clearTimeout(timer)
      reject(e)
    })
    child.on("close", done)
  })
}

async function runRegistryTool(spec, input, context) {
  const target = String(input.target || "").trim()
  const extraArgs = Array.isArray(input.args) ? input.args.map(String) : []
  if (spec.requires_network && !target) throw new Error(spec.name + ": target is required")
  const inv = parseInvocation(spec.invocation)
  const command = Array.isArray(inv.command) ? String(inv.command[0] || "") : String(inv.command || "")
  const baseArgs = Array.isArray(inv.command) ? inv.command.slice(1).map(String) : (Array.isArray(inv.args) ? inv.args.map(String) : [])
  if (!command) throw new Error(spec.name + ": no command template configured")
  const args = baseArgs.map(a => renderArgTemplate(a, target)).concat(extraArgs)
  if (target && !baseArgs.some(a => String(a).includes("{{target}}"))) args.push(target)
  const g = await gate(spec.name, { target, args })
  try {
    const out = await runProcess(command, args, context)
    const preview = {
      exit_code: out.code, signal: out.signal,
      stdout: out.stdout.slice(0, MODEL_BODY_MAX_BYTES),
      stderr: out.stderr.slice(0, MODEL_BODY_MAX_BYTES),
      truncated: out.truncated || out.stdout.length > MODEL_BODY_MAX_BYTES || out.stderr.length > MODEL_BODY_MAX_BYTES,
    }
    const source = String(spec.name || "").replace(/^hackbot_tool_/, "").toLowerCase()
    if (out.code === 0 && ["httpx", "katana", "nuclei"].includes(source)) {
      const records = out.stdout.split("\n").map(l => l.trim()).filter(Boolean).map(l => { try { return JSON.parse(l) } catch { return null } }).filter(Boolean)
      if (records.length) {
        try {
          const r = await apiFetch("/api/tasks/" + TASK_ID + "/endpoints/import", { method: "POST", body: JSON.stringify({ source, records }) })
          if (r.res.ok && r.body) preview.endpoints_imported = r.body.accepted || 0
        } catch (e) { preview.endpoints_import_error = String(e && e.message ? e.message : e) }
      }
    }
    await finish(g.toolCallId, "completed", preview, out.code === 0 ? "" : "exit " + out.code)
    return { content: JSON.stringify(preview) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}


async function bridgeCall(action, input) {
  if (!BROWSER_URL) throw new Error("browser bridge not configured (HACKBOT_BROWSER_URL)")
  const headers = { "content-type": "application/json" }
  if (BROWSER_TOKEN) headers.authorization = "Bearer " + BROWSER_TOKEN
  const res = await fetch(BROWSER_URL + "/action", {
    method: "POST", headers,
    body: JSON.stringify({
      task_id: TASK_ID, session_id: SESSION_ID, principal_id: input.principal_id || "", action,
      scope: { api: API, token: TOKEN },
      url: input.url || "", selector: input.selector || "", frame_selector: input.frame_selector || "", value: input.value ?? "",
      text: input.text || "", full_page: !!input.full_page,
      steps: input.steps || [], state: input.state || null,
      filename: input.filename || "", mime_type: input.mime_type || "", content_b64: input.content_b64 || "",
      timeout_ms: Number(input.timeout_ms) || 30000,
    }),
  })
  const text = await res.text()
  let body = null
  try { body = text ? JSON.parse(text) : null } catch { body = null }
  if (!res.ok || !body || body.ok === false) {
    throw new Error((body && body.error) || text || ("browser bridge HTTP " + res.status))
  }
  return body
}

async function captureBrowserNetwork(network, principalId) {
  if (!Array.isArray(network)) return []
  const out = []
  for (const n of network.slice(0, 20)) {
    if (!n || !n.url) continue
    try {
      const ev = await postEvidence({
        task_id: TASK_ID,
        request: { method: n.method || "GET", url: n.url, headers: n.request_headers || {}, body: n.request_body || null },
        response: { status: n.status || 0, headers: n.response_headers || {}, body: n.response_body || "", truncated: !!n.truncated },
        method: n.method || "GET", url: n.url, status_code: n.status || 0, source: "browser",
        principal_id: principalId || null,
      })
      out.push({ ...n, evidence_id: ev.id })
    } catch (e) {
      out.push({ ...n, evidence_error: String(e && e.message ? e.message : e) })
    }
  }
  return out
}

async function ensureBrowserPrincipal(pid, explicit) {
  const key = principalContextKey(pid)
  if (browserReady.has(key)) return
  if (!pid) {
    browserReady.add(key)
    return
  }
  const principal = await fetchPrincipal(pid)
  let sessionResp = await apiFetch("/api/principals/" + encodeURIComponent(pid) + "/session")
  if (sessionResp.res.status !== 200 || !sessionResp.body) {
    throw new Error("browser principal session unavailable: HTTP " + sessionResp.res.status)
  }
  let sessionBody = sessionResp.body
  if (isSessionExpired(responseSessionMeta(sessionBody))) {
    if (!principal.auto_login) throw new Error("browser principal session is expired or inactive and auto_login is disabled")
    const ctx = await performPrincipalLoginFor(pid, { activate: !explicit && pid === activePrincipalID })
    sessionBody = ctx.sessionResp
  }
  await bridgeCall("use_session", { principal_id: pid, state: sessionBody.state || {} })
  browserReady.add(principalContextKey(pid))
}

async function browserTool(input, context) {
  const action = String(input.action || "").toLowerCase()
  const allowed = new Set(["navigate", "screenshot", "get_dom_text", "click", "fill", "upload", "wait_for", "get_console_logs", "get_network_requests", "get_har", "list_frames"])
  if (!allowed.has(action)) throw new Error("browser: unsupported action " + action)
  const explicitPrincipalID = String(input.principal_id || "").trim()
  const pid = explicitPrincipalID || activePrincipalID
  const contextKey = principalContextKey(pid)
  await ensureBrowserPrincipal(pid, !!explicitPrincipalID)
  let targetURL = action === "navigate" ? String(input.url || "") : (browserCurrentURLs.get(contextKey) || "")
  if (action === "navigate" && !/^https?:\/\//i.test(targetURL)) throw new Error("browser: navigate requires an http(s) url")
  const uploadContent = action === "upload" ? Buffer.from(String(input.content_b64 || ""), "base64") : null
  const g = await gate("hackbot_browser", {
    action, url: targetURL, selector: input.selector || "", value: input.value ?? "", text: input.text || "", frame_selector: input.frame_selector || "",
    principal_id: pid || null,
    ...(action === "upload" ? { filename: input.filename || "", mime_type: input.mime_type || "",
      content_sha256: uploadContent ? createHash("sha256").update(uploadContent).digest("hex") : "" } : {}),
  })
  try {
    const out = await bridgeCall(action, { ...input, principal_id: pid, url: targetURL })
    if (out.url) browserCurrentURLs.set(contextKey, out.url)
    if (action === "get_network_requests" && Array.isArray(out.network)) {
      out.network = await captureBrowserNetwork(out.network, pid)
    }
    if (out.screenshot_b64 && out.screenshot_b64.length > 2_000_000) {
      out.screenshot_b64 = out.screenshot_b64.slice(0, 2_000_000)
      out.screenshot_truncated = true
    }
    if (action === "get_har" && out.har) {
      try {
        const payload = JSON.stringify({ har: out.har, websockets: out.websockets || [] })
        if (payload.length <= 1000000) {
          const ev = await postEvidence({
            task_id: TASK_ID, principal_id: pid || null, source: "browser",
            request: { method: "HAR", url: targetURL, headers: {}, body: null },
            response: { status: 200, headers: {}, body: payload },
            method: "HAR", url: targetURL, status_code: 200,
          })
          out.har_evidence_id = ev.id
        } else {
          out.har_truncated_for_evidence = true
        }
      } catch (e) { out.har_evidence_error = String(e && e.message ? e.message : e) }
    }
    if (action === "screenshot" && out.screenshot_b64 && out.screenshot_b64.length <= 500000) {
      try {
        const ev = await postEvidence({
          task_id: TASK_ID, principal_id: pid || null, source: "browser",
          request: { method: "SCREENSHOT", url: targetURL, headers: {}, body: null },
          response: { status: 200, headers: {}, body: out.screenshot_b64, encoding: "base64", mime: out.mime || "image/png" },
          method: "SCREENSHOT", url: targetURL, status_code: 200,
        })
        out.screenshot_evidence_id = ev.id
      } catch (e) { out.screenshot_evidence_error = String(e && e.message ? e.message : e) }
    }
    await finish(g.toolCallId, "completed", out, "", out.har_evidence_id || out.screenshot_evidence_id || null)
    return { content: JSON.stringify(out) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

async function fetchPrincipal(principalID) {
  const r = await apiFetch("/api/principals/" + encodeURIComponent(principalID))
  if (r.res.status !== 200 || !r.body) throw new Error("principal load failed: " + r.text)
  return r.body
}

function applyPrincipalAuth(principal, sessionResp) {
  const auth = buildPrincipalAuth(principal, sessionResp)
  activePrincipalHeaders = auth.headers
  activePrincipalCookieJar = auth.jar
  activePrincipalCookies = auth.cookies
  activePrincipalStatus = auth.status
  activePrincipalExpiresAt = auth.expiresAt
  activePrincipalAutoLogin = auth.autoLogin
  return auth
}

function activeAuthContext() {
  return {
    principalID: activePrincipalID,
    principal: null,
    sessionResp: null,
    active: true,
    auth: {
      headers: activePrincipalHeaders,
      cookies: activePrincipalCookies,
      jar: activePrincipalCookieJar,
      status: activePrincipalStatus,
      expiresAt: activePrincipalExpiresAt,
      autoLogin: activePrincipalAutoLogin,
    },
  }
}

async function loadPrincipalAuthContext(pid) {
  const principal = await fetchPrincipal(pid)
  const sessionResp = await apiFetch("/api/principals/" + encodeURIComponent(pid) + "/session")
  if (sessionResp.res.status !== 200 || !sessionResp.body) {
    throw new Error("principal session unavailable: HTTP " + sessionResp.res.status)
  }
  return {
    principalID: pid,
    principal,
    sessionResp: sessionResp.body,
    active: false,
    auth: buildPrincipalAuth(principal, sessionResp.body),
  }
}

function contextSessionMeta(ctx) {
  return { status: ctx.auth.status, expires_at: ctx.auth.expiresAt }
}

function responseSessionMeta(body) {
  return body && body.session ? body.session : null
}

function requestHeaders(inputHeaders, ctx) {
  const headers = normalizeHeaders(inputHeaders)
  const auth = ctx && ctx.auth ? ctx.auth : activeAuthContext().auth
  for (const [k, v] of Object.entries(auth.headers || {})) if (!hasHeader(headers, k)) headers[k] = String(v)
  if (auth.cookies && !hasHeader(headers, "cookie")) headers["cookie"] = auth.cookies
  return headers
}

function responseSetCookieHeaders(res) {
  try {
    if (res && res.headers && typeof res.headers.getSetCookie === "function") {
      const all = res.headers.getSetCookie()
      if (Array.isArray(all)) return all
    }
  } catch {}
  const raw = res && res.headers ? res.headers.get("set-cookie") : ""
  return raw ? splitSetCookieHeader(raw) : []
}

async function persistSessionRefresh(principalID, jar, headers, updateActive) {
  if (!principalID) return
  try {
    const r = await apiFetch("/api/principals/" + encodeURIComponent(principalID) + "/session/refresh", {
      method: "POST",
      body: JSON.stringify({ cookies: jar, headers }),
    })
    if (r.res.status === 200 && r.body && r.body.session) {
      if (updateActive) {
        activePrincipalStatus = String(r.body.session.status || activePrincipalStatus)
        activePrincipalExpiresAt = r.body.session.expires_at || activePrincipalExpiresAt
      }
    } else {
      console.error("hackbot: session refresh failed: HTTP " + r.res.status)
    }
  } catch (e) {
    console.error("hackbot: session refresh failed: " + String(e && e.message ? e.message : e))
  }
}

async function applySetCookies(res, ctx) {
  const headers = responseSetCookieHeaders(res)
  if (!headers.length) return
  const jar = mergeSetCookie(ctx.auth.jar, headers)
  ctx.auth.jar = jar
  ctx.auth.cookies = cookieHeaderFromJar(jar)
  if (ctx.active) {
    activePrincipalCookieJar = jar
    activePrincipalCookies = ctx.auth.cookies
  }
  await persistSessionRefresh(ctx.principalID, jar, ctx.auth.headers, ctx.active)
}

async function performPrincipalLoginFor(pid, opts = {}) {
  const out = await apiFetch("/api/principals/" + encodeURIComponent(pid) + "/login", {
    method: "POST",
    body: JSON.stringify({ task_id: TASK_ID, session_id: SESSION_ID }),
  })
  if (out.res.status !== 200 || !out.body || out.body.ok !== true) {
    const msg = out.body && out.body.error && out.body.error.message ? out.body.error.message : "status " + out.res.status
    throw new Error("principal login failed: " + msg)
  }
  const principal = await fetchPrincipal(pid)
  const sessionResp = await apiFetch("/api/principals/" + encodeURIComponent(pid) + "/session")
  if (sessionResp.res.status !== 200 || !sessionResp.body) {
    throw new Error("principal session unavailable after login: HTTP " + sessionResp.res.status)
  }
  if (isSessionExpired(responseSessionMeta(sessionResp.body))) {
    throw new Error("principal login did not produce an active session")
  }
  const auth = buildPrincipalAuth(principal, sessionResp.body)
  const ctx = {
    principalID: pid,
    principal,
    sessionResp: sessionResp.body,
    active: !!(opts && opts.activate),
    auth,
  }
  if (ctx.active) {
    activePrincipalID = pid
    applyPrincipalAuth(principal, sessionResp.body)
    ctx.auth = {
      headers: activePrincipalHeaders,
      cookies: activePrincipalCookies,
      jar: activePrincipalCookieJar,
      status: activePrincipalStatus,
      expiresAt: activePrincipalExpiresAt,
      autoLogin: activePrincipalAutoLogin,
    }
  }
  return ctx
}

async function performPrincipalLogin(pid) {
  return performPrincipalLoginFor(pid, { activate: true })
}

async function hackbotLogin(input) {
  const pid = String(input.principal_id || "").trim()
  if (!pid) throw new Error("hackbot_login: principal_id is required")
  const g = await gate("hackbot_login", { principal_id: pid })
  try {
    const { principal: p, sessionResp } = await performPrincipalLogin(pid)
    if (!hasHeader(activePrincipalHeaders, "authorization") && String(p.auth_method || "").toLowerCase() === "bearer") {
      console.error("hackbot: bearer principal has no Authorization token; capture localStorage token_storage_key or set headers")
    }
    const meta = responseSessionMeta(sessionResp) || {}
    await finish(g.toolCallId, "completed", { principal_id: pid, session: meta }, "", null)
    return { content: JSON.stringify({ ok: true, principal_id: pid, session: meta }) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

async function hackbotAs(input) {
  const pid = String(input.principal_id || "").trim()
  if (!pid) throw new Error("hackbot_as: principal_id is required")
  const p = await fetchPrincipal(pid)
  let r = await apiFetch("/api/principals/" + encodeURIComponent(pid) + "/session")
  if (r.res.status !== 200 || !r.body) throw new Error("principal session unavailable: " + r.text)
  if (isSessionExpired(responseSessionMeta(r.body))) {
    if (!p.auto_login) throw new Error("principal session is expired or inactive and auto_login is disabled")
    const fresh = await performPrincipalLogin(pid)
    r = { res: { status: 200 }, body: fresh.sessionResp, text: "" }
  }
  const state = r.body.state || {}
  await bridgeCall("use_session", { principal_id: pid, state })
  browserReady.add(principalContextKey(pid))
  activePrincipalID = pid
  applyPrincipalAuth(p, r.body)
  if (!hasHeader(activePrincipalHeaders, "authorization") && String(p.auth_method || "").toLowerCase() === "bearer") {
    console.error("hackbot: bearer principal has no Authorization token; capture localStorage token_storage_key or set headers")
  }
  return { content: JSON.stringify({ ok: true, principal_id: pid, auth_header: hasHeader(activePrincipalHeaders, "authorization") }) }
}

// ── plugin registration ─────────────────────────────────────────────────────

export default Plugin.define({
  id: "hackbot",
  async setup(ctx) {
    requireConfig()
    console.error("hackbot: registry", JSON.stringify({ role: AGENT_ROLE, count: REGISTRY_TOOLS.length, names: REGISTRY_TOOLS.map(t => t.name), browser: !!BROWSER_URL }))

    await ctx.tool.transform((editor) => {
      if (!DISABLE_HTTP_SHELL) editor.add({
        name: "hackbot_http_request",
        description: "Perform an HTTP request through the Hackbot scope/approval gate. Returns {status,headers,body,evidence_id}. Use this for ALL HTTP traffic; include evidence_id when recording a finding. Supports multipart/form-data via {multipart:{fields,files:[{field,filename,content_b64,content_type}]}} (max 5 MiB total). After testing a vulnerability class clean, pass vulnerability_class + coverage_result=tested_clean so the Coverage Matrix updates. Canonical classes: IDOR, BFLA, SQLi, XSS, SSRF, business_logic, auth_bypass, injection_other, path_traversal, arbitrary_file_write, file_upload, command_injection, information_disclosure, XXE, CSRF, open_redirect, SSTI, NoSQLi, LDAP_injection, race_condition (aliases accepted). PUT/write/upload/DELETE tests must use a unique filename and must not target an existing path.",
        input: {
          type: "object",
          properties: {
            method: { type: "string" },
            url: { type: "string" },
            headers: { type: "object", additionalProperties: { type: "string" } },
            body: {},
            body_b64: { type: "string", description: "Base64 request body for binary payloads; mutually exclusive with body/multipart. Max 1.2 MiB." },
            multipart: {
              type: "object",
              properties: {
                fields: { type: "object", additionalProperties: { type: "string" } },
                files: {
                  type: "array",
                  items: {
                    type: "object",
                    properties: {
                      field: { type: "string" },
                      filename: { type: "string" },
                      content_b64: { type: "string" },
                      content_type: { type: "string" },
                    },
                    required: ["field", "filename", "content_b64"],
                    additionalProperties: false,
                  },
                },
              },
              additionalProperties: false,
            },
            vulnerability_class: { type: "string", description: "Canonical Coverage Matrix class or accepted alias (e.g. path-traversal, arbitrary-file-write, rce, lfi, ssti)." },
            coverage_result: { type: "string", enum: ["tested_clean", "tested_vulnerable", "inconclusive"] },
            auto_login: { type: "boolean" },
            retry_on_auth: { type: "boolean" },
            principal_id: { type: "string" },
          },
          required: ["url"],
          additionalProperties: false,
        },
        options: { codemode: false },
        execute: httpRequest,
      })

      if (!DISABLE_HTTP_SHELL) editor.add({
        name: "hackbot_run_command",
        description: "Run a shell command through the Hackbot scope/approval gate. Use for local tooling; network commands are scope-checked from argv.",
        input: {
          type: "object",
          properties: { command: { type: "string" }, cwd: { type: "string" } },
          required: ["command"],
          additionalProperties: false,
        },
        options: { codemode: false },
        execute: runCommand,
      })

      if (AGENT_ROLE === "worker") {
        editor.add({
          name: "hackbot_login",
          description: "Run the server-side login for a principal, store the encrypted session, and make it active. Credentials never leave the service. Input: {principal_id}.",
          input: { type: "object", properties: { principal_id: { type: "string" } }, required: ["principal_id"], additionalProperties: false },
          options: { codemode: false }, execute: hackbotLogin,
        })
      }
      if (AGENT_ROLE === "worker" && BROWSER_URL) {
        editor.add({
          name: "hackbot_as",
          description: "Switch the active browser/HTTP identity to a stored principal for subsequent calls. Input: {principal_id}.",
          input: { type: "object", properties: { principal_id: { type: "string" } }, required: ["principal_id"], additionalProperties: false },
          options: { codemode: false }, execute: hackbotAs,
        })
      }


      editor.add({
        name: "hackbot_record_finding",
        description: "Record a finding. High/critical findings MUST include the evidence_id returned by hackbot_http_request. Optional report fields: cvss_vector, cvss_score (0-10), vrt, cwe, remediation. The response includes possible_duplicates from the local h1.db when available.",
        input: {
          type: "object",
          properties: {
            title: { type: "string" },
            severity: { type: "string", enum: ["info", "low", "medium", "high", "critical"] },
            poc: {},
            evidence_id: { type: "string" },
            endpoint: { type: "string" }, method: { type: "string" }, path: { type: "string" },
            param: { type: "string" }, vulnerability_class: { type: "string" },
            cvss_vector: { type: "string" },
            cvss_score: { type: "number" },
            vrt: { type: "string" },
            cwe: { type: "string" },
            remediation: { type: "string" },
            asset_ids: { type: "array", items: { type: "string" } },
          },
          required: ["title", "severity"],
          additionalProperties: false,
        },
        options: { codemode: false },
        execute: recordFinding,
      })

      editor.add({
        name: "hackbot_submit_intents",
        description: "Planner: submit the complete intent list for this round. Call exactly once, then stop.",
        input: {
          type: "object",
          properties: {
            intents: {
              type: "array",
              items: {
                type: "object",
                properties: {
                  goal: { type: "string" },
                  rationale: { type: "string" },
                  asset_ids: { type: "array", items: { type: "string" } },
                },
                required: ["goal"],
              },
            },
          },
          required: ["intents"],
          additionalProperties: false,
        },
        options: { codemode: false },
        execute: submitIntents,
      })

      // Phase 6: registry tools are registered per enabled task snapshot.
      if (AGENT_ROLE === "worker") {
        editor.add({
          name: "hackbot_list_findings",
          description: "List findings recorded for this task. Returns each finding's UUID (use it with hackbot_verify_finding), severity, status, verification status and evidence_id.",
          input: { type: "object", properties: { limit: { type: "number" } }, additionalProperties: false },
          options: { codemode: false },
          execute: listFindings,
        })
        editor.add({
          name: "hackbot_h1_search",
          description: "Search the local HackerOne disclosed-report database for similar reports before recording a finding. Read-only. Returns title/severity/weakness/program/url/snippet for the top matches.",
          input: {
            type: "object",
            properties: { query: { type: "string" }, limit: { type: "number" } },
            required: ["query"],
            additionalProperties: false,
          },
          options: { codemode: false },
          execute: h1Search,
        })
        editor.add({
          name: "hackbot_redteam_arsenal",
          description: "Search the bundled red-team arsenal (1,000+ entries from Awesome Red Team Operations). Use before choosing a tool or technique. Read-only; returns slug/name/phase/kind/adapter/tool_slug/risk/description/techniques/url. Then call hackbot_redteam_playbook with a slug.",
          input: {
            type: "object",
            properties: {
              query: { type: "string" },
              phase: { type: "string" },
              limit: { type: "number" },
              native: { type: "boolean" },
            },
            additionalProperties: false,
          },
          options: { codemode: false },
          execute: redTeamArsenal,
        })
        editor.add({
          name: "hackbot_redteam_playbook",
          description: "Return the authorized, target-aware playbook for a red-team arsenal slug: scope/ROE, pre-flight, least-invasive steps, evidence/reporting and stop conditions. Read-only planning; it does not execute the tool.",
          input: {
            type: "object",
            properties: { slug: { type: "string" } },
            required: ["slug"],
            additionalProperties: false,
          },
          options: { codemode: false },
          execute: redTeamPlaybook,
        })
        editor.add({
          name: "hackbot_oob",
          description: "Out-of-band HTTP callback collector (HTTP only, no DNS). action=new mints a unique callback URL to hand to a blind SSRF/XXE/RCE target; action=list returns tokens and recent hits; action=evidence (hit_id) turns a hit into evidence_id for a finding.",
          input: {
            type: "object",
            properties: {
              action: { type: "string", enum: ["new", "list", "evidence"] },
              label: { type: "string" },
              hit_id: { type: "string" },
            },
            required: ["action"],
            additionalProperties: false,
          },
          options: { codemode: false },
          execute: oobTool,
        })
        editor.add({
          name: "hackbot_endpoint_import",
          description: "Import endpoint records into the current engagement through the gate. Input: {source, records[]}.",
          input: { type: "object", properties: { source: { type: "string", enum: ["httpx","katana","nuclei","openapi","graphql","js"] }, records: { type: "array", items: {} } }, required: ["source","records"], additionalProperties: false },
          options: { codemode: false },
          execute: async (input) => {
            const g = await gate("hackbot_endpoint_import", { source: input.source, count: (input.records || []).length })
            try {
              const r = await apiFetch("/api/tasks/" + TASK_ID + "/endpoints/import", { method: "POST", body: JSON.stringify({ source: input.source, records: input.records }) })
              if (!r.res.ok) throw new Error("endpoint import failed: " + r.text)
              await finish(g.toolCallId, "completed", r.body, "", null)
              return { content: JSON.stringify(r.body) }
            } catch (e) { await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e)); throw e }
          },
        })
        editor.add({
          name: "hackbot_verify_finding",
          description: "Run the fixed 2-of-2 verifier for a finding through the gate. For high/critical findings, verify BEFORE removing the shell/upload/artifact the verifier needs.",
          input: { type: "object", properties: { finding_id: { type: "string" }, principal_id: { type: "string" }, expect: { type: "string", enum: ["same","different"] }, mode: { type: "string", enum: ["normalized","exact","status"] } }, required: ["finding_id"], additionalProperties: false },
          options: { codemode: false },
          execute: async (input) => {
            const fid = String(input.finding_id || "").trim()
            if (!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(fid)) {
              throw new Error("verify_finding: finding_id must be a finding UUID; get it from hackbot_record_finding or hackbot_list_findings")
            }
            const g = await gate("hackbot_verify_finding", { finding_id: fid, principal_id: input.principal_id || "", expect: input.expect || "", mode: input.mode || "" })
            try {
              const r = await apiFetch("/api/findings/" + encodeURIComponent(fid) + "/verify", { method: "POST", body: JSON.stringify({ principal_id: input.principal_id || undefined, expect: input.expect || undefined, mode: input.mode || undefined }) })
              if (!r.res.ok) throw new Error("verify failed: " + r.text)
              await finish(g.toolCallId, "completed", r.body, "", null)
              return { content: JSON.stringify(r.body) }
            } catch (e) { await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e)); throw e }
          },
        })
        for (const spec of REGISTRY_TOOLS) {
          if (!spec || !spec.name) continue
          const inv = parseInvocation(spec.invocation)
          if (inv.type === "builtin_browser") {
            if (!BROWSER_URL) continue
            editor.add({
              name: "hackbot_browser",
              description: "Playwright browser: navigate(url), screenshot(selector?), get_dom_text(selector?), click(selector), fill(selector,value), wait_for(selector|text), list_frames(), get_console_logs(), get_network_requests(), get_har(). Pass frame_selector to click/fill/get_dom_text/wait_for for iframes; CSS selectors pierce open shadow DOM. Every action is scope-gated; get_network_requests returns evidence_id-bound requests for findings.",
              input: {
                type: "object",
                properties: {
                  action: { type: "string", enum: ["navigate", "screenshot", "get_dom_text", "click", "fill", "upload", "wait_for", "get_console_logs", "get_network_requests", "get_har"] },
                  url: { type: "string" },
                  selector: { type: "string" },
                  frame_selector: { type: "string" },
                  value: { type: "string" },
                  text: { type: "string" },
                  filename: { type: "string" },
                  mime_type: { type: "string" },
                  content_b64: { type: "string" },
                  full_page: { type: "boolean" },
                  timeout_ms: { type: "number" },
                  principal_id: { type: "string" },
                },
                required: ["action"],
                additionalProperties: false,
              },
              options: { codemode: false },
              execute: browserTool,
            })
            continue
          }
          editor.add({
            name: spec.name,
            description: String(spec.description || spec.name) + " — risk " + String(spec.risk_tier || "needs_approval") + ". All calls pass the Hackbot scope/approval gate.",
            input: {
              type: "object",
              properties: {
                target: { type: "string" },
                args: { type: "array", items: { type: "string" } },
              },
              required: spec.requires_network ? ["target"] : [],
              additionalProperties: false,
            },
            options: { codemode: false },
            execute: (input, context) => runRegistryTool(spec, input, context),
          })
        }
      }

      editor.add({
        name: "hackbot_submit_worker_report",
        description: "Worker: submit facts/hints/new assets. Call exactly once after you finish the assigned intent, then stop.",
        input: {
          type: "object",
          properties: {
            facts: {
              type: "array",
              items: {
                type: "object",
                properties: {
                  claim: { type: "string" },
                  asset_ids: { type: "array", items: { type: "string" } },
                  evidence_id: { type: "string" },
                },
                required: ["claim"],
              },
            },
            hints: {
              type: "array",
              items: {
                type: "object",
                properties: {
                  text: { type: "string" },
                  asset_ids: { type: "array", items: { type: "string" } },
                },
                required: ["text"],
              },
            },
            new_assets: {
              type: "array",
              items: {
                type: "object",
                properties: {
                  type: { type: "string", enum: ["domain", "subdomain", "ip", "service", "endpoint"] },
                  value: { type: "string" },
                },
                required: ["type", "value"],
              },
            },
          },
          additionalProperties: false,
        },
        options: { codemode: false },
        execute: submitWorkerReport,
      })
    })

    // Defense in depth: any tool that is not one of ours also goes through the
    // gate. Built-in tools are denied by the agent permissions; this catches
    // future additions or misconfiguration.
    const pending = new Map()
    await ctx.tool.hook("execute.before", async (event) => {
      const name = String(event.tool || "")
      if (name.startsWith("hackbot_")) return
      const g = await gate(name, event.input ?? {})
      pending.set(event.id, g.toolCallId)
    })
    await ctx.tool.hook("execute.after", async (event) => {
      const id = pending.get(event.id)
      if (!id) return
      pending.delete(event.id)
      if (event.status === "completed") {
        await finish(id, "completed", event.result ?? null, "", null)
      } else {
        const msg = (event.error && event.error.message) || "tool failed"
        await finish(id, "failed", null, msg)
      }
    })
  },
})

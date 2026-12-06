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
let browserCurrentURL = ""
let activePrincipalID = ""
let activePrincipalHeaders = {}
let activePrincipalCookies = ""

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

async function httpRequest(input, context) {
  const method = String(input.method || "GET").toUpperCase()
  const url = String(input.url || "")
  if (!/^https?:\/\//i.test(url)) throw new Error("http_request: url must be http(s)")
  const headers = normalizeHeaders(input.headers)
  for (const [k, v] of Object.entries(activePrincipalHeaders || {})) if (!hasHeader(headers, k)) headers[k] = String(v)
  if (activePrincipalCookies && !hasHeader(headers, "cookie")) headers["cookie"] = activePrincipalCookies
  let body = input.body
  if (body !== undefined && body !== null && typeof body !== "string") {
    body = JSON.stringify(body)
    if (!hasHeader(headers, "content-type")) headers["content-type"] = "application/json"
  }
  if (body !== undefined && body !== null) headers["content-length"] = String(Buffer.byteLength(body))

  const g = await gate("hackbot_http_request", { method, url, headers, body })
  const ab = abortableSignal(context)
  try {
    const res = await fetch(url, {
      method,
      headers,
      body: body === undefined || body === null ? undefined : body,
      redirect: "manual",
      signal: ab.signal,
    })
    const respHeaders = Object.fromEntries(res.headers.entries())
    const capped = await readCapped(res, EVIDENCE_MAX_BYTES)
    const preview = capped.text.slice(0, MODEL_BODY_MAX_BYTES)
    const evidence = await postEvidence({
      task_id: TASK_ID,
      request: { method, url, headers, body: body === undefined ? null : body },
      response: { status: res.status, headers: respHeaders, body: capped.text, truncated: capped.truncated },
      method,
      url,
      status_code: res.status,
      source: "tool",
      principal_id: activePrincipalID || null,
    })
    const out = {
      status: res.status,
      headers: respHeaders,
      body: preview,
      body_truncated: capped.truncated || capped.text.length > preview.length,
      evidence_id: evidence.id,
    }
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
    PATH: process.env.PATH || "/usr/local/bin:/usr/bin:/bin",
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
    }
    if (INTENT_NODE_ID) payload.node_id = INTENT_NODE_ID
    if (evidenceId) payload.evidence_id = evidenceId
    const r = await apiFetch("/api/findings", { method: "POST", body: JSON.stringify(payload) })
    if (r.res.status !== 201) {
      const msg = "record_finding failed: " + ((r.body && r.body.error && r.body.error.message) || r.text)
      await finish(g.toolCallId, "failed", null, msg)
      throw new Error(msg)
    }
    const findingId = r.body && r.body.id
    await finish(g.toolCallId, "completed", { finding_id: findingId, severity }, "", evidenceId)
    return { content: JSON.stringify({ finding_id: findingId, severity, evidence_id: evidenceId || null }) }
  } catch (e) {
    // finish() is idempotent enough: if it already ran failed, this is a no-op
    // update to the same terminal state; guard by only finishing for unexpected errors.
    if (!(e && e.message && String(e.message).startsWith("record_finding"))) {
      await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    }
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
      task_id: TASK_ID, session_id: SESSION_ID, action,
      scope: { api: API, token: TOKEN },
      url: input.url || "", selector: input.selector || "", value: input.value ?? "",
      text: input.text || "", full_page: !!input.full_page,
      steps: input.steps || [], state: input.state || null,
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

async function captureBrowserNetwork(network) {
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
        principal_id: activePrincipalID || null,
      })
      out.push({ ...n, evidence_id: ev.id })
    } catch (e) {
      out.push({ ...n, evidence_error: String(e && e.message ? e.message : e) })
    }
  }
  return out
}

async function browserTool(input, context) {
  const action = String(input.action || "").toLowerCase()
  const allowed = new Set(["navigate", "screenshot", "get_dom_text", "click", "fill", "wait_for", "get_console_logs", "get_network_requests", "get_har"])
  if (!allowed.has(action)) throw new Error("browser: unsupported action " + action)
  let targetURL = action === "navigate" ? String(input.url || "") : browserCurrentURL
  if (action === "navigate" && !/^https?:\/\//i.test(targetURL)) throw new Error("browser: navigate requires an http(s) url")
  const g = await gate("hackbot_browser", {
    action, url: targetURL, selector: input.selector || "", value: input.value ?? "", text: input.text || "",
  })
  try {
    const out = await bridgeCall(action, { ...input, url: targetURL })
    if (out.url) browserCurrentURL = out.url
    if (action === "get_network_requests" && Array.isArray(out.network)) {
      out.network = await captureBrowserNetwork(out.network)
    }
    if (out.screenshot_b64 && out.screenshot_b64.length > 2_000_000) {
      out.screenshot_b64 = out.screenshot_b64.slice(0, 2_000_000)
      out.screenshot_truncated = true
    }
    await finish(g.toolCallId, "completed", out, "", null)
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

async function hackbotLogin(input) {
  const pid = String(input.principal_id || "").trim()
  if (!pid) throw new Error("hackbot_login: principal_id is required")
  const p = await fetchPrincipal(pid)
  const steps = Array.isArray(p.login_macro) ? p.login_macro : []
  if (!steps.length) throw new Error("hackbot_login: principal has no login macro")
  const g = await gate("hackbot_login", { principal_id: pid })
  try {
    const out = await bridgeCall("login", { steps })
    const state = out.state || { cookies: [], storage: { origins: [] } }
    const saved = await apiFetch("/api/principals/" + encodeURIComponent(pid) + "/session", {
      method: "POST", body: JSON.stringify({ state }),
    })
    if (saved.res.status !== 201) throw new Error("principal session save failed: " + saved.text)
    activePrincipalID = pid
    activePrincipalCookies = (state.cookies || []).map(c => c.name + "=" + c.value).join("; ")
    activePrincipalHeaders = {}
    await finish(g.toolCallId, "completed", { principal_id: pid, session: saved.body }, "", null)
    return { content: JSON.stringify({ ok: true, principal_id: pid, session: saved.body }) }
  } catch (e) {
    await finish(g.toolCallId, "failed", null, String(e && e.message ? e.message : e))
    throw e
  }
}

async function hackbotAs(input) {
  const pid = String(input.principal_id || "").trim()
  if (!pid) throw new Error("hackbot_as: principal_id is required")
  const r = await apiFetch("/api/principals/" + encodeURIComponent(pid) + "/session")
  if (r.res.status !== 200 || !r.body) throw new Error("principal session unavailable: " + r.text)
  const state = r.body.state || {}
  await bridgeCall("use_session", { state })
  activePrincipalID = pid
  activePrincipalCookies = (state.cookies || []).map(c => c.name + "=" + c.value).join("; ")
  const h = state.headers && typeof state.headers === "object" ? state.headers : {}
  activePrincipalHeaders = normalizeHeaders(h)
  return { content: JSON.stringify({ ok: true, principal_id: pid }) }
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
        description: "Perform an HTTP request through the Hackbot scope/approval gate. Returns {status,headers,body,evidence_id}. Use this for ALL HTTP traffic; include evidence_id when recording a finding.",
        input: {
          type: "object",
          properties: {
            method: { type: "string" },
            url: { type: "string" },
            headers: { type: "object", additionalProperties: { type: "string" } },
            body: {},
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

      if (AGENT_ROLE === "worker" && BROWSER_URL) {
        editor.add({
          name: "hackbot_login",
          description: "Run the stored login macro for a principal, capture cookies/storageState into Hackbot (encrypted) and make it active. Input: {principal_id}.",
          input: { type: "object", properties: { principal_id: { type: "string" } }, required: ["principal_id"], additionalProperties: false },
          options: { codemode: false }, execute: hackbotLogin,
        })
        editor.add({
          name: "hackbot_as",
          description: "Switch the active browser/HTTP identity to a stored principal for subsequent calls. Input: {principal_id}.",
          input: { type: "object", properties: { principal_id: { type: "string" } }, required: ["principal_id"], additionalProperties: false },
          options: { codemode: false }, execute: hackbotAs,
        })
      }

      editor.add({
        name: "hackbot_record_finding",
        description: "Record a finding. High/critical findings MUST include the evidence_id returned by hackbot_http_request.",
        input: {
          type: "object",
          properties: {
            title: { type: "string" },
            severity: { type: "string", enum: ["info", "low", "medium", "high", "critical"] },
            poc: {},
            evidence_id: { type: "string" },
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
        for (const spec of REGISTRY_TOOLS) {
          if (!spec || !spec.name) continue
          const inv = parseInvocation(spec.invocation)
          if (inv.type === "builtin_browser") {
            if (!BROWSER_URL) continue
            editor.add({
              name: "hackbot_browser",
              description: "Playwright browser: navigate(url), screenshot(selector?), get_dom_text(selector?), click(selector), fill(selector,value), wait_for(selector|text), get_console_logs(), get_network_requests(). Every action is scope-gated; get_network_requests returns evidence_id-bound requests for findings.",
              input: {
                type: "object",
                properties: {
                  action: { type: "string", enum: ["navigate", "screenshot", "get_dom_text", "click", "fill", "wait_for", "get_console_logs", "get_network_requests", "get_har"] },
                  url: { type: "string" },
                  selector: { type: "string" },
                  value: { type: "string" },
                  text: { type: "string" },
                  full_page: { type: "boolean" },
                  timeout_ms: { type: "number" },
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

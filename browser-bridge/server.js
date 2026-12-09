// Hackbot Playwright browser bridge.
//
// Runs on the host (or any sidecar reachable from the opencode container) and
// keeps one browser context/page per task+session. The Hackbot plugin gates
// every action through the scope/approval API before calling this service.
import { createServer } from "node:http";
import { chromium } from "playwright-core";
import { sessionKey } from "./session_key.mjs";

const PORT = Number(process.env.PORT || 19120);
const TOKEN = process.env.HACKBOT_BROWSER_TOKEN || "";
const CHROME = process.env.CHROME_PATH || "/usr/bin/chromium";
const HEADLESS = (process.env.BROWSER_HEADLESS || "true") !== "false";
const IGNORE_HTTPS = (process.env.BROWSER_IGNORE_HTTPS || "true") !== "false";
const MAX_BODY = 256 * 1024;
const sessions = new Map();

function json(res, code, body) {
  const raw = JSON.stringify(body);
  res.writeHead(code, { "content-type": "application/json", "content-length": Buffer.byteLength(raw) });
  res.end(raw);
}
function auth(req) {
  if (!TOKEN) return true;
  return (req.headers.authorization || "") === "Bearer " + TOKEN;
}
async function browserScopeCheck(s, url, resourceType, method, action) {
  if (!s.scope || !s.scope.api || !s.scope.token) {
    return { allowed: false, reason: "scope callback is not configured (fail closed)" };
  }
  try {
    const res = await fetch(s.scope.api.replace(/\/+$/, "") + "/api/tasks/" + encodeURIComponent(s.taskId) + "/browser-scope", {
      method: "POST",
      headers: { "content-type": "application/json", authorization: "Bearer " + s.scope.token },
      body: JSON.stringify({
        session_id: s.sessionId, url, method, resource_type: resourceType, action,
      }),
    });
    const body = await res.json().catch(() => null);
    if (!res.ok || !body) {
      return { allowed: false, reason: "scope callback HTTP " + res.status };
    }
    return body;
  } catch (e) {
    return { allowed: false, reason: "scope callback failed: " + String(e && e.message ? e.message : e) };
  }
}

async function enforcePageURL(s) {
  const url = s.page.url();
  if (!/^https?:\/\//i.test(url)) return;
  const check = await browserScopeCheck(s, url, "document", "GET", "post_action_url_check");
  if (!check.allowed) {
    s.blocked.push({ url, at: new Date().toISOString(), reason: check.reason });
    if (s.blocked.length > 300) s.blocked.splice(0, s.blocked.length - 300);
    await s.page.goto("about:blank", { timeout: 2000 }).catch(() => {});
    throw new Error("post-action scope blocked: " + (check.reason || "out of scope"));
  }
}

async function applyStateToContext(page, rawState) {
  const state = rawState && typeof rawState === "object" ? rawState : {};
  if (Array.isArray(state.cookies) && state.cookies.length) await page.context().addCookies(state.cookies);
  if (state.storage && Array.isArray(state.storage.origins)) {
    for (const origin of state.storage.origins) {
      if (!origin || !origin.origin) continue;
      if (page.url().startsWith(origin.origin)) {
        await page.evaluate((items) => {
          for (const it of items || []) localStorage.setItem(it.name, it.value);
        }, origin.localStorage || []).catch(() => {});
      }
    }
  }
}

async function getSession(taskId, sessionId, principalId, scope) {
  const key = sessionKey(taskId, sessionId, principalId);
  let s = sessions.get(key);
  if (s && s.page && !s.page.isClosed()) {
    if (scope && scope.api) s.scope = scope;
    return s;
  }
  if (s) { try { await s.context.close(); } catch {} sessions.delete(key); }
  const browser = await chromium.launch({
    executablePath: CHROME, headless: HEADLESS,
    args: ["--no-sandbox", "--disable-dev-shm-usage"],
  });
  const context = await browser.newContext({ ignoreHTTPSErrors: IGNORE_HTTPS });
  context._hackbotBrowser = browser;
  const page = await context.newPage();
  s = { context, page, console: [], network: [], har: [], ws: [], blocked: [], pending: new Set(),
        taskId, sessionId, principalId: principalId || "", scope: scope || null };
  // WebSocket handshakes do not pass through context.route, so enforce the
  // engagement scope on the WebSocketRoute before connecting to the server.
  // This is installed on the context (not just the page) so popups/new pages
  // inherit the same scope enforcement. Chromium/Playwright versions without
  // this API fall back to normal routing.
  if (typeof context.routeWebSocket === "function") {
    await context.routeWebSocket(/.*/, async (ws) => {
      const url = ws.url();
      const check = await browserScopeCheck(s, url, "websocket", "GET", "websocket");
      if (!check.allowed) {
        s.blocked.push({ url, at: new Date().toISOString(), reason: check.reason });
        if (s.blocked.length > 300) s.blocked.splice(0, s.blocked.length - 300);
        await ws.close({ code: 1008, reason: "scope" }).catch(() => {});
        return;
      }
      await ws.connectToServer();
    });
  }
  // Enforce scope on EVERY request the context makes: initial navigations,
  // redirects, subresources, XHR/fetch, popups and in-page navigation. The
  // action-level gate is only the first line; this is the network-level one.
  await context.route("**/*", async (route) => {
    const request = route.request();
    const url = request.url();
    if (!/^https?:\/\//i.test(url)) return route.continue();
    const check = await browserScopeCheck(s, url, request.resourceType(), request.method(), "request");
    if (check.allowed) return route.continue();
    s.blocked.push({ url, method: request.method(), resource_type: request.resourceType(),
                     at: new Date().toISOString(), reason: check.reason });
    if (s.blocked.length > 300) s.blocked.splice(0, s.blocked.length - 300);
    await route.abort("blockedbyclient").catch(() => {});
  });
  sessions.set(key, s);
  page.on("console", (m) => {
    s.console.push({ type: m.type(), text: m.text().slice(0, 4000), at: new Date().toISOString() });
    if (s.console.length > 300) s.console.splice(0, s.console.length - 300);
  });
  page.on("request", (req) => {
    const entry = {
      id: s.network.length + 1, method: req.method(), url: req.url(),
      resource_type: req.resourceType(), request_headers: req.headers(),
      request_body: (req.postData() || "").slice(0, MAX_BODY), status: 0,
      response_headers: {}, response_body: "", at: new Date().toISOString(),
    };
    s.network.push(entry);
    s.har.push({ ...entry, _har: { request: { method: req.method(), url: req.url(), headers: req.headers(), postData: (req.postData() || "").slice(0, MAX_BODY) }, response: null } });
    if (s.network.length > 300) s.network.splice(0, s.network.length - 300);
    if (s.har.length > 500) s.har.splice(0, s.har.length - 500);
  });
  page.on("response", async (resp) => {
    try {
      const req = resp.request();
      const entry = [...s.network].reverse().find(x => x.url === req.url() && x.method === req.method() && x.status === 0);
      if (!entry) return;
      entry.status = resp.status();
      entry.response_headers = resp.headers();
      const text = await resp.text().catch(() => "");
      entry.response_body = String(text).slice(0, MAX_BODY);
      entry.truncated = String(text).length > MAX_BODY;
      const h = [...s.har].reverse().find(x => x._har && x._har.request.url === req.url() && x._har.request.method === req.method() && !x._har.response);
      if (h) h._har.response = { status: resp.status(), headers: resp.headers(), content: { text: String(text).slice(0, MAX_BODY), size: Buffer.byteLength(text), mimeType: (resp.headers()["content-type"] || "") } };
    } catch {}
  });
  page.on("websocket", (ws) => {
    const rec = { url: ws.url(), frames: [] };
    s.ws.push(rec);
    ws.on("framesent", (e) => { rec.frames.push({ direction: "sent", opcode: e.opcode, payload: String(e.payload).slice(0, 65536), at: new Date().toISOString() }); });
    ws.on("framereceived", (e) => { rec.frames.push({ direction: "received", opcode: e.opcode, payload: String(e.payload).slice(0, 65536), at: new Date().toISOString() }); });
    if (s.ws.length > 50) s.ws.splice(0, s.ws.length - 50);
  });
  page.on("requestfailed", (req) => {
    const entry = [...s.network].reverse().find(x => x.url === req.url() && x.method === req.method() && x.status === 0);
    if (entry) { entry.status = -1; entry.error = req.failure()?.errorText || "request failed"; }
  });
  return s;
}
async function closeAll() {
  for (const s of sessions.values()) {
    try { await s.context.close(); } catch {}
    try { if (s.context._hackbotBrowser) await s.context._hackbotBrowser.close(); } catch {}
  }
  sessions.clear();
}
process.on("SIGTERM", async () => { await closeAll(); process.exit(0); });
process.on("SIGINT", async () => { await closeAll(); process.exit(0); });

createServer(async (req, res) => {
  if (req.method === "GET" && req.url === "/healthz") return json(res, 200, { ok: true, sessions: sessions.size });
  if (req.method !== "POST" || req.url !== "/action") return json(res, 404, { ok: false, error: "not found" });
  if (!auth(req)) return json(res, 401, { ok: false, error: "unauthorized" });
  let raw = "";
  for await (const chunk of req) {
    raw += chunk;
    if (raw.length > 2_000_000) return json(res, 413, { ok: false, error: "body too large" });
  }
  let body;
  try { body = JSON.parse(raw || "{}"); } catch { return json(res, 400, { ok: false, error: "invalid json" }); }
  const taskId = String(body.task_id || "");
  const sessionId = String(body.session_id || "");
  const principalId = String(body.principal_id || "");
  const action = String(body.action || "").toLowerCase();
  if (!taskId || !sessionId) return json(res, 400, { ok: false, error: "task_id and session_id are required" });
  try {
    const scope = body.scope && typeof body.scope === "object"
      ? { api: String(body.scope.api || ""), token: String(body.scope.token || "") }
      : null;
    const s = await getSession(taskId, sessionId, principalId, scope);
    const page = s.page;
    const blockedBefore = s.blocked.length;
    const timeout = Math.max(1000, Math.min(Number(body.timeout_ms) || 30000, 120000));
    page.setDefaultTimeout(timeout);
    let out = { ok: true, action, url: page.url() };
    const frameScope = body.frame_selector ? page.frameLocator(String(body.frame_selector)) : page;
    switch (action) {
      case "navigate": {
        if (!/^https?:\/\//i.test(String(body.url || ""))) throw new Error("navigate requires an http(s) url");
        const resp = await page.goto(String(body.url), { waitUntil: "domcontentloaded", timeout });
        out.status = resp ? resp.status() : 0;
        break;
      }
      case "click":
        await frameScope.locator(String(body.selector || "")).first().click({ timeout });
        break;
      case "fill":
        await frameScope.locator(String(body.selector || "")).first().fill(String(body.value ?? ""), { timeout });
        break;
      case "upload": {
        const buf = Buffer.from(String(body.content_b64 || ""), "base64");
        await frameScope.locator(String(body.selector || "")).first().setInputFiles({
          name: String(body.filename || "upload.bin"), mimeType: String(body.mime_type || "application/octet-stream"), buffer: buf,
        }, { timeout });
        break;
      }
      case "wait_for": {
        const selector = String(body.selector || "");
        const text = String(body.text || "");
        if (selector) await frameScope.locator(selector).first().waitFor({ state: "visible", timeout });
        else if (text) await frameScope.getByText(text, { exact: false }).first().waitFor({ state: "visible", timeout });
        else throw new Error("wait_for requires selector or text");
        break;
      }
      case "get_dom_text": {
        const selector = String(body.selector || "");
        out.text = selector
          ? await frameScope.locator(selector).first().innerText({ timeout })
          : await frameScope.locator("body").innerText({ timeout });
        out.text = String(out.text).slice(0, 200000);
        break;
      }
      case "screenshot": {
        const selector = String(body.selector || "");
        const buf = selector
          ? await frameScope.locator(selector).first().screenshot({ timeout })
          : await page.screenshot({ fullPage: !!body.full_page, timeout });
        out.screenshot_b64 = buf.toString("base64");
        out.mime = "image/png";
        break;
      }
      case "list_frames":
        out.frames = page.frames().map(f => ({ name: f.name(), url: f.url() }));
        break;
      case "get_console_logs":
        out.console = s.console.slice(-200);
        break;
      case "get_network_requests":
        out.network = s.network.slice(-200);
        break;
      case "login": {
        await applyStateToContext(page, body.state);
        const steps = Array.isArray(body.steps) ? body.steps : [];
        if (!steps.length) throw new Error("login requires macro steps");
        for (const step of steps) {
          const a = String(step.action || "").toLowerCase();
          if (a === "navigate") {
            if (!/^https?:\/\//i.test(String(step.url || ""))) throw new Error("login navigate requires http(s) url");
            await page.goto(String(step.url), { waitUntil: "domcontentloaded", timeout });
          } else if (a === "fill") {
            await page.locator(String(step.selector || "")).first().fill(String(step.value ?? ""), { timeout });
          } else if (a === "click") {
            await page.locator(String(step.selector || "")).first().click({ timeout });
            await page.waitForLoadState("domcontentloaded", { timeout: Math.min(5000, timeout) }).catch(() => {});
          } else if (a === "wait_for") {
            await page.locator(String(step.selector || "")).first().waitFor({ state: "visible", timeout });
          } else if (a === "totp") {
            // A TOTP step may be supplied as a precomputed value by the operator
            // (the UI macro stores a value); secret generation is intentionally
            // not exposed in the browser bridge.
            if (step.selector) await page.locator(String(step.selector)).first().fill(String(step.value ?? ""), { timeout });
          } else {
            throw new Error("unsupported login step " + a);
          }
        }
        const failureSelector = String(body.failure_selector || "").trim();
        if (failureSelector) {
          const failed = await page.locator(failureSelector).first().isVisible().catch(() => false);
          if (failed) throw new Error("login failure selector is visible");
        }
        const successSelector = String(body.success_selector || "").trim();
        if (successSelector) {
          await page.locator(successSelector).first().waitFor({ state: "visible", timeout });
        }
        const successURLContains = String(body.success_url_contains || "").trim();
        if (successURLContains && !page.url().includes(successURLContains)) {
          throw new Error("login success URL does not match");
        }
        out.state = { cookies: await page.context().cookies(), storage: await page.context().storageState() };
        out.url = page.url();
        break;
      }
      case "use_session": {
        await applyStateToContext(page, body.state);
        out.ok = true;
        break;
      }
      case "get_har":
        out.har = { log: { version: "1.2", creator: { name: "Hackbot", version: "2.0.1" }, entries: s.har } };
        out.websockets = s.ws;
        break;
      case "close":
        await s.context.close();
        sessions.delete(sessionKey(taskId, sessionId, principalId));
        break;
      default:
        throw new Error("unsupported action " + action);
    }
    // Belt-and-suspenders: after a navigation/click/fill, re-check the actual
    // page URL (not just the URL the gate saw before the action).
    if (["navigate", "click", "fill"].includes(action)) {
      if (action === "click") {
        await page.waitForLoadState("domcontentloaded", { timeout: Math.min(5000, timeout) }).catch(() => {});
      }
      await enforcePageURL(s);
    }
    out.url = page.url();
    out.title = await page.title().catch(() => "");
    if (s.blocked.length) out.blocked = s.blocked.slice(-20);
    if (s.blocked.length > blockedBefore) {
      const newest = s.blocked[s.blocked.length - 1];
      return json(res, 200, { ok: false, error: "scope blocked: " + (newest.reason || newest.url), url: out.url, blocked: out.blocked });
    }
    return json(res, 200, out);
  } catch (e) {
    return json(res, 200, { ok: false, error: String(e && e.message ? e.message : e) });
  }
}).listen(PORT, "0.0.0.0", () => {
  console.log(`hackbot browser bridge listening on 0.0.0.0:${PORT} (chromium ${CHROME})`);
});

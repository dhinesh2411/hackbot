// Hackbot Playwright browser bridge.
//
// Runs on the host (or any sidecar reachable from the opencode container) and
// keeps one browser context/page per task+session. The Hackbot plugin gates
// every action through the scope/approval API before calling this service.
import { createServer } from "node:http";
import { chromium } from "playwright-core";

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
async function getSession(taskId, sessionId) {
  const key = taskId + ":" + sessionId;
  let s = sessions.get(key);
  if (s && s.page && !s.page.isClosed()) return s;
  if (s) { try { await s.context.close(); } catch {} sessions.delete(key); }
  const browser = await chromium.launch({
    executablePath: CHROME, headless: HEADLESS,
    args: ["--no-sandbox", "--disable-dev-shm-usage"],
  });
  const context = await browser.newContext({ ignoreHTTPSErrors: IGNORE_HTTPS });
  context._hackbotBrowser = browser;
  const page = await context.newPage();
  s = { context, page, console: [], network: [], pending: new Set() };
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
    if (s.network.length > 300) s.network.splice(0, s.network.length - 300);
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
    } catch {}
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
  const action = String(body.action || "").toLowerCase();
  if (!taskId || !sessionId) return json(res, 400, { ok: false, error: "task_id and session_id are required" });
  try {
    const s = await getSession(taskId, sessionId);
    const page = s.page;
    const timeout = Math.max(1000, Math.min(Number(body.timeout_ms) || 30000, 120000));
    page.setDefaultTimeout(timeout);
    let out = { ok: true, action, url: page.url() };
    switch (action) {
      case "navigate": {
        if (!/^https?:\/\//i.test(String(body.url || ""))) throw new Error("navigate requires an http(s) url");
        const resp = await page.goto(String(body.url), { waitUntil: "domcontentloaded", timeout });
        out.status = resp ? resp.status() : 0;
        break;
      }
      case "click":
        await page.locator(String(body.selector || "")).first().click({ timeout });
        break;
      case "fill":
        await page.locator(String(body.selector || "")).first().fill(String(body.value ?? ""), { timeout });
        break;
      case "wait_for": {
        const selector = String(body.selector || "");
        const text = String(body.text || "");
        if (selector) await page.locator(selector).first().waitFor({ state: "visible", timeout });
        else if (text) await page.getByText(text, { exact: false }).first().waitFor({ state: "visible", timeout });
        else throw new Error("wait_for requires selector or text");
        break;
      }
      case "get_dom_text": {
        const selector = String(body.selector || "");
        out.text = selector
          ? await page.locator(selector).first().innerText({ timeout })
          : await page.locator("body").innerText({ timeout });
        out.text = String(out.text).slice(0, 200000);
        break;
      }
      case "screenshot": {
        const selector = String(body.selector || "");
        const buf = selector
          ? await page.locator(selector).first().screenshot({ timeout })
          : await page.screenshot({ fullPage: !!body.full_page, timeout });
        out.screenshot_b64 = buf.toString("base64");
        out.mime = "image/png";
        break;
      }
      case "get_console_logs":
        out.console = s.console.slice(-200);
        break;
      case "get_network_requests":
        out.network = s.network.slice(-200);
        break;
      case "close":
        await s.context.close();
        sessions.delete(taskId + ":" + sessionId);
        break;
      default:
        throw new Error("unsupported action " + action);
    }
    out.url = page.url();
    out.title = await page.title().catch(() => "");
    return json(res, 200, out);
  } catch (e) {
    return json(res, 200, { ok: false, error: String(e && e.message ? e.message : e) });
  }
}).listen(PORT, "0.0.0.0", () => {
  console.log(`hackbot browser bridge listening on 0.0.0.0:${PORT} (chromium ${CHROME})`);
});

// UI smoke for Hackbot. Logs in through the real login form, visits the main
// pages, and fails on an error overlay, a bounced login, or a console error.
//
//   BASE_URL=http://127.0.0.1:8080 SMOKE_USER=admin SMOKE_PASSWORD=... \
//   CHROME_PATH=/usr/bin/chromium node ui_smoke.mjs
//
// In CI, omit CHROME_PATH to use the preinstalled Google Chrome (channel).

import { chromium } from "playwright-core";

const BASE = (process.env.BASE_URL || "http://127.0.0.1:8080").replace(/\/+$/, "");
const USER = process.env.SMOKE_USER || "admin";
const PASS = process.env.SMOKE_PASSWORD || "";
const TASK_ID = process.env.SMOKE_TASK_ID || "";
if (!PASS) {
  console.error("SMOKE_PASSWORD is required");
  process.exit(2);
}

const PAGES = [
  "/engagements", "/tasks", "/findings", "/traffic", "/approvals",
  "/skills", "/principals", "/agents", "/toolset", "/llm-profiles",
  "/mcp-servers", "/coverage-matrix", "/campaigns", "/red-team", "/red-team/arsenal", "/red-team/ops", "/health", "/audit", "/users",
];

const launchOpts = { headless: true, args: ["--no-sandbox"] };
if (process.env.CHROME_PATH) launchOpts.executablePath = process.env.CHROME_PATH;
else launchOpts.channel = "chrome";

const browser = await chromium.launch(launchOpts);
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
const consoleErrors = [];
page.on("console", (m) => { if (m.type() === "error") consoleErrors.push(m.text()); });
page.on("pageerror", (e) => consoleErrors.push(String(e)));

const failures = [];
try {
  await page.goto(BASE + "/", { waitUntil: "domcontentloaded" });
  await page.waitForSelector("input[type=password]", { timeout: 30000 });
  await page.fill("input[autocomplete=username]", USER);
  await page.fill("input[type=password]", PASS);
  await page.click("button[type=submit]");
  await page.waitForURL(/\/engagements/, { timeout: 30000 });
  console.log("  login ok");

  for (const path of PAGES) {
    const resp = await page.goto(BASE + path, { waitUntil: "networkidle" });
    const body = await page.innerText("body");
    if (!resp || resp.status() !== 200) failures.push(`${path}: status ${resp ? resp.status() : "?"}`);
    if (body.includes("Sign in") && body.includes("Authorized security orchestration console")) failures.push(`${path}: bounced to login`);
    if (/Application error|Unhandled Runtime Error|missing required error components/i.test(body)) failures.push(`${path}: Next error overlay`);
    console.log(`  ${path} ok (${body.length} chars)`);
  }

  if (TASK_ID) {
    const resp = await page.goto(BASE + "/tasks/detail?id=" + encodeURIComponent(TASK_ID), { waitUntil: "networkidle" });
    const body = await page.innerText("body");
    if (!resp || resp.status() !== 200) failures.push(`/tasks/detail: status ${resp ? resp.status() : "?"}`);
    if (!body.includes("Task detail")) failures.push("/tasks/detail: marker missing");
    console.log(`  /tasks/detail ok`);
  }
} catch (e) {
  failures.push(String(e && e.message ? e.message : e));
  try { await page.screenshot({ path: "/tmp/hackbot-ui-smoke-failure.png", fullPage: true }); } catch {}
} finally {
  await browser.close();
}

if (consoleErrors.length) {
  // Browser extensions and favicon 404s are noisy; keep only app errors.
  const real = consoleErrors.filter((e) => !/favicon|net::ERR_/i.test(e));
  if (real.length) failures.push("console errors: " + real.slice(0, 5).join(" | "));
}

if (failures.length) {
  console.error("UI SMOKE FAIL");
  for (const f of failures) console.error("  ✗ " + f);
  process.exit(1);
}
console.log("UI SMOKE PASS (" + (PAGES.length + 1) + " checks)");

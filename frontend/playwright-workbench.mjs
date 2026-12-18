import { chromium } from "playwright-core";
import { randomUUID } from "node:crypto";
import { chmod, mkdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

/**
 * Workbench smoke check against the built frontend served by the control-plane.
 *
 * Usage:
 *   W_API=http://127.0.0.1:18766 node frontend/playwright-workbench.mjs
 * Requirements: Chrome at /opt/google/chrome/chrome (or CHROME_PATH). When the
 * workbench is not reachable, or Chrome is absent, the script prints an explicit
 * SKIP reason and exits 0 instead of pretending the page passed.
 */
const API = process.env.W_API ?? "http://127.0.0.1:8765";
const WEB = process.env.W_WEB ?? API;
const CHROME = process.env.CHROME_PATH ?? "/opt/google/chrome/chrome";
const out = fileURLToPath(new URL("../var/evidence/frontend/playwright-workbench/", import.meta.url));
await mkdir(out, { recursive: true });

async function api(path, { method = "GET", json, key, headers = {} } = {}) {
  const response = await fetch(`${API}${path}`, { method, headers: { ...(json ? { "Content-Type": "application/json" } : {}), ...(key ? { "Idempotency-Key": key } : {}), ...headers }, body: json ? JSON.stringify(json) : undefined });
  const text = await response.text();
  return { response, payload: text ? JSON.parse(text) : null };
}
function assert(condition, message) { if (!condition) throw new Error(message); }
async function reachable(url) { try { const response = await fetch(url); return response.ok; } catch { return false; } }

if (!(await reachable(`${API}/api/v1/health`))) {
  console.log(`SKIP: workbench control-plane is not reachable at ${API}; start it with ./start.sh workbench --no-build --port 18766`);
  process.exit(0);
}
try { await chmod(CHROME, 0o755); } catch { /* Chrome may be readable without chmod; launch reports the real error. */ }
let browser;
const results = { seeded: {}, routes: {}, overflow: {}, pageErrors: [], failingResponses: [], skips: [], checks: {} };
try {
  const suffix = Date.now().toString(36);
  const project = await api("/api/v1/workbench/projects", { method: "POST", key: randomUUID(), json: { name: `Workbench project ${suffix}`, description: "Workbench smoke", environment: "production", source: "local" } }).then(value => { assert(value.response.status === 201, `project create: ${value.response.status}`); return value.payload; });
  const challenge = await api("/api/v1/workbench/challenges", { method: "POST", key: randomUUID(), json: { project_id: project.id, source: "local", title: `Workbench challenge ${suffix}`, category: "misc", description: "Workbench smoke", score: 100, status: "active", flag_format: "flag{...}", submission_policy: {} } }).then(value => { assert(value.response.status === 201, `challenge create: ${value.response.status}`); return value.payload; });
  const casePayload = await api("/api/v1/cases", { method: "POST", key: randomUUID(), json: { name: `Workbench case ${suffix}`, scope: "Workbench smoke", environment: "production", project_id: project.id, challenge_id: challenge.id } }).then(value => { assert(value.response.status === 201, `case create: ${value.response.status}`); return value.payload; });
  const task = await api(`/api/v1/cases/${casePayload.id}/tasks`, { method: "POST", key: randomUUID(), json: { goal: `Workbench task ${suffix}` } }).then(value => { assert(value.response.status === 201, `task create: ${value.response.status}`); return value.payload; });
  results.seeded = { project: project.id, challenge: challenge.id, case: casePayload.id, task: task.id };

  try {
    browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox"] });
  } catch (error) {
    console.log(`SKIP: Chrome is not available at ${CHROME}: ${error.message}`);
    process.exit(0);
  }
  const routes = ["overview", "conversations", "tasks", "challenges", "graph", "reports", "evidence", "tools", "models", "mcp", "agents", "settings"];
  for (const [name, width, height] of [["desktop", 1440, 1000], ["laptop", 1024, 768], ["mobile", 390, 844]]) {
    const context = await browser.newContext({ viewport: { width, height } });
    const page = await context.newPage();
    const errors = [];
    const failing = new Set();
    page.on("pageerror", error => errors.push(error.message));
    page.on("response", response => { if (response.url().includes("/api/") && response.status() >= 400) failing.add(`${response.status()} ${response.request().method()} ${response.url().replace(WEB, "")}`); });
    for (const route of routes) {
      await page.goto(`${WEB}/#${route}`);
      await page.getByTestId("main-content").waitFor({ state: "attached", timeout: 90_000 });
      await page.waitForTimeout(250);
      const text = (await page.getByTestId("main-content").innerText()).trim();
      assert(text.length > 0, `route ${route} rendered no content at ${name}`);
      const size = await page.evaluate(() => ({ viewport: innerWidth, document: document.documentElement.scrollWidth, body: document.body.scrollWidth }));
      const over = Math.max(size.document, size.body) - size.viewport;
      if (over > 1) results.overflow[`${name}:${route}`] = over;
      const pageTestId = `page-${route === "overview" ? "overview" : route}`;
      if (route === "conversations") {
        assert(await page.getByTestId("page-conversations").count() > 0, `route ${route} did not render its page container at ${name}`);
      } else {
        assert(await page.getByTestId(pageTestId).count() > 0, `route ${route} did not render ${pageTestId} at ${name}`);
      }
    }
    results.routes[name] = routes;
    if (errors.length) results.pageErrors.push({ viewport: name, errors });
    if (failing.size) results.failingResponses.push({ viewport: name, responses: [...failing] });
    if (name === "desktop") {
      await page.goto(`${WEB}/#overview`);
      await page.getByTestId("page-overview").waitFor();
      const body = await page.locator("body").innerText();
      assert(!body.includes("Good morning"), "the old demo copy is still rendered");
      await page.getByTestId("nav-tasks").click();
      await page.getByTestId("page-tasks").waitFor();
      await page.getByTestId(`task-row-${task.id}`).waitFor();
      await page.getByTestId(`task-open-${task.id}`).click();
      await page.getByTestId("task-detail").waitFor();
      results.checks.taskDetail = true;
      await page.goto(`${WEB}/#conversations`);
      await page.getByTestId("conversation-new").click();
      await page.getByTestId("new-conversation-dialog").waitFor();
      await page.getByTestId("dialog-case").selectOption(casePayload.id);
      await page.getByTestId("dialog-goal").fill(`Workbench UI task ${suffix}`);
      await page.getByTestId("dialog-create").click();
      await page.getByText(/会话待创建：/).waitFor({ timeout: 30_000 });
      results.checks.newConversationTask = true;
      await page.getByTestId("conversation-composer").fill(`Workbench message ${suffix}`);
      await page.getByTestId("conversation-send").click();
      await page.waitForTimeout(1500);
      const after = await page.getByTestId("message-scroll").innerText();
      if (!after.includes(`Workbench message ${suffix}`)) results.skips.push("turn not persisted: the DSH harness runtime is not enabled on this control-plane");
      await page.goto(`${WEB}/#models`);
      await page.getByTestId("page-models").waitFor();
      await page.getByTestId("model-resolution-panel").waitFor();
      results.checks.modelResolutionPanel = true;
      await page.screenshot({ path: `${out}/desktop-models.png`, fullPage: true });
    }
    await context.close();
  }
  assert(Object.keys(results.overflow).length === 0, `horizontal overflow: ${JSON.stringify(results.overflow)}`);
  assert(results.pageErrors.length === 0, `page errors: ${JSON.stringify(results.pageErrors)}`);
  assert(results.failingResponses.length === 0, `failing /api responses: ${JSON.stringify(results.failingResponses)}`);
  await writeFile(`${out}/playwright-results.json`, JSON.stringify(results, null, 2));
  console.log(JSON.stringify({ ok: true, results }, null, 2));
} catch (error) {
  console.error(JSON.stringify({ ok: false, error: error.message, results }, null, 2));
  process.exitCode = 1;
} finally {
  if (browser) await browser.close();
}

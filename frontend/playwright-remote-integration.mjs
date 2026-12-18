import { chromium } from "playwright-core";
import { randomUUID } from "node:crypto";
import { chmod, mkdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

/**
 * Remote-API integration regression with error-envelope folding.
 *
 * Usage: R_API=http://127.0.0.1:5174 node frontend/playwright-remote-integration.mjs
 * Requirements: a control-plane serving the built frontend on R_API and Chrome
 * at /opt/google/chrome/chrome (CHROME_PATH overrides). Missing prerequisites
 * print an explicit SKIP reason and exit 0.
 */
const API = process.env.R_API ?? "http://127.0.0.1:5174";
const WEB = process.env.R_WEB ?? API;
const CHROME = process.env.CHROME_PATH ?? "/opt/google/chrome/chrome";
const out = fileURLToPath(new URL("../var/evidence/frontend/playwright/", import.meta.url));
await mkdir(out, { recursive: true });

async function reachable(url) { try { const response = await fetch(url); return response.ok; } catch { return false; } }
async function api(path, { method = "GET", json, key, headers = {} } = {}) {
  const response = await fetch(`${API}${path}`, { method, headers: { ...(json ? { "Content-Type": "application/json" } : {}), ...(key ? { "Idempotency-Key": key } : {}), ...headers }, body: json ? JSON.stringify(json) : undefined });
  const text = await response.text();
  return { response, payload: text ? JSON.parse(text) : null };
}
function assert(condition, message) { if (!condition) throw new Error(message); }

if (!(await reachable(`${API}/api/v1/health`))) {
  console.log(`SKIP: remote control-plane is not reachable at ${API}`);
  process.exit(0);
}
try { await chmod(CHROME, 0o755); } catch { /* launch reports the real error */ }
const results = { overflow: {}, errors: [], failed: [], statuses: [], checks: {} };
let browser;
try {
  const suffix = Date.now().toString(36);
  const model = await api("/api/v1/workbench/model-profiles", { method: "POST", key: randomUUID(), json: { name: `Remote model ${suffix}`, provider: "openai-compatible", format: "openai", base_url: "https://example.invalid/v1", model: "remote-model", max_tokens: 1024, is_default: true, environment: "production" } }).then(value => { assert(value.response.status === 201, `model seed: ${value.response.status} ${JSON.stringify(value.payload)}`); return value.payload; });
  results.checks.seededModel = model.id;
  try { browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox"] }); }
  catch (error) { console.log(`SKIP: Chrome is not available at ${CHROME}: ${error.message}`); process.exit(0); }
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
  const page = await context.newPage();
  const pageErrors = [];
  const failed = [];
  page.on("pageerror", error => results.errors.push(error.message));
  page.on("requestfailed", request => failed.push({ url: request.url(), error: request.failure()?.errorText }));
  page.on("response", response => { if (response.url().includes("/api/")) results.statuses.push(response.status()); });
  await page.goto(`${WEB}/#overview`);
  await page.getByTestId("page-overview").waitFor();
  results.checks.overview = true;

  // 401 envelope: product copy from code, technical details in the fold.
  const authPattern = "**/api/v1/workbench/projects?*";
  await page.route(authPattern, route => route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ error: { code: "auth.required", message: "Authentication required", request_id: "req_browser_401" } }) }));
  await page.reload();
  await page.getByTestId("error-message").waitFor({ timeout: 30_000 });
  assert((await page.getByTestId("error-message").innerText()).includes("需要登录认证。"), "auth.required did not map to the Chinese product message");
  await page.getByTestId("error-details").locator("summary").click();
  assert(await page.getByTestId("error-code").isVisible(), "error code was not visible after opening technical details");
  assert((await page.getByTestId("error-request-id").innerText()).includes("req_browser_401"), "request_id was not kept in technical details");
  assert((await page.getByTestId("error-raw-message").innerText()).includes("Authentication required"), "raw message was not kept in technical details");
  results.checks.authErrorFold = true;
  await page.unroute(authPattern);
  await page.reload();
  await page.getByTestId("page-overview").waitFor({ timeout: 30_000 });

  // Revision conflict on model save: same unified presentation.
  await page.goto(`${WEB}/#models`);
  await page.getByTestId(`model-row-${model.id}`).click();
  const patchPattern = "**/api/v1/workbench/model-profiles/*";
  await page.route(patchPattern, route => route.request().method() === "PATCH"
    ? route.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ error: { code: "resource.revision_conflict", message: "Configuration resource revision does not match If-Match", request_id: "req_browser_revision_409" } }) })
    : route.continue());
  await page.getByTestId("model-max-tokens").fill("3001");
  await page.getByTestId("model-save").click();
  await page.getByTestId("error-message").waitFor({ timeout: 30_000 });
  assert((await page.getByTestId("error-message").innerText()).includes("资源已被其他操作修改"), "revision conflict did not map to Chinese");
  await page.getByTestId("error-details").last().locator("summary").click();
  assert((await page.getByTestId("error-request-id").last().innerText()).includes("req_browser_revision_409"), "revision conflict request_id missing");
  await page.screenshot({ path: `${out}/desktop-revision-conflict.png`, fullPage: true });
  results.checks.revisionConflict = true;
  await page.unroute(patchPattern);

  for (const [name, width, height] of [["desktop", 1440, 1000], ["laptop", 1024, 768], ["mobile", 390, 844]]) {
    await page.setViewportSize({ width, height });
    for (const route of ["overview", "conversations", "tasks", "challenges", "graph", "reports", "evidence", "tools", "models", "mcp", "agents", "settings"]) {
      await page.goto(`${WEB}/#${route}`);
      await page.getByTestId("main-content").waitFor({ state: "attached", timeout: 60_000 });
      await page.waitForTimeout(150);
      const size = await page.evaluate(() => ({ viewport: innerWidth, document: document.documentElement.scrollWidth, body: document.body.scrollWidth }));
      const over = Math.max(size.document, size.body) - size.viewport;
      if (over > 1) results.overflow[`${name}:${route}`] = over;
    }
  }
  assert(Object.keys(results.overflow).length === 0, `horizontal overflow: ${JSON.stringify(results.overflow)}`);
  assert(results.errors.length === 0, `page errors: ${JSON.stringify(results.errors)}`);
  const unexpected = failed.filter(item => item.error !== "net::ERR_ABORTED");
  assert(unexpected.length === 0, `failed requests: ${JSON.stringify(unexpected)}`);
  results.checks.routeSweep = true;
  await writeFile(`${out}/results.json`, JSON.stringify({ ...results, pageErrors, failed }, null, 2));
  console.log(JSON.stringify({ ok: true, results }, null, 2));
} catch (error) {
  console.error(JSON.stringify({ ok: false, error: error.message, results }, null, 2));
  process.exitCode = 1;
} finally {
  if (browser) await browser.close();
}

import { chromium } from "playwright-core";
import { existsSync } from "node:fs";
import { mkdir } from "node:fs/promises";
import { fileURLToPath } from "node:url";

/**
 * Phase 5 UI checks: core Agent model management page, prompt variable
 * insertion/preview, session pin/delete, approval side-question (/btw) panel,
 * and the cleaned tools page, removed deep-link aliases and removed legacy
 * models partition / legacy-agents route.
 *
 * Start a fresh workbench (auth enabled) and run:
 *   W_API=http://127.0.0.1:18771 node frontend/playwright-agent-phase5.mjs
 */
const API = process.env.W_API ?? "http://127.0.0.1:8765";
const WEB = process.env.W_WEB ?? API;
const CHROME_CANDIDATES = [process.env.CHROME_PATH, "/usr/bin/google-chrome", "/usr/bin/chromium", "/opt/google/chrome/chrome"].filter(Boolean);
const CHROME = CHROME_CANDIDATES.find(path => existsSync(path));
const out = fileURLToPath(new URL("../var/evidence/frontend/playwright-agent-phase5/", import.meta.url));
const PASSWORD = process.env.PHASE5_PASSWORD ?? "Cobble-Phase5-92x";
const USERNAME = process.env.PHASE5_USERNAME ?? "admin";

function assert(condition, message) { if (!condition) throw new Error(message); }
async function waitFor(predicate, timeoutMs, label) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await new Promise(resolve => setTimeout(resolve, 150));
  }
  throw new Error(`timed out waiting for ${label}`);
}
const statusResponse = await fetch(`${API}/api/v1/auth/status`);
if (!statusResponse.ok) {
  console.log(`SKIP: workbench is not reachable at ${API} (status ${statusResponse.status})`);
  process.exit(0);
}
const authStatus = await statusResponse.json();
if (authStatus.auth_disabled) { console.log("SKIP: phase-5 e2e requires real authentication"); process.exit(0); }
if (!CHROME) { console.log("SKIP: no Chrome/Chromium binary found"); process.exit(0); }
await mkdir(out, { recursive: true });

const results = { checks: {}, pageErrors: [], failingResponses: [], legacyRequests: [], screenshots: [] };
let browser;
try {
  browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: "light" });
  const page = await context.newPage();
  page.on("pageerror", error => results.pageErrors.push(error.message));
  page.on("dialog", dialog => void dialog.accept());
  page.on("response", response => {
    if (response.url().includes("/api/") && response.status() >= 400 && !response.url().includes("/auth/")) {
      results.failingResponses.push(`${response.status()} ${response.request().method()} ${response.url().replace(WEB, "")}`);
    }
    const pathname = new URL(response.url()).pathname;
    if (
      pathname.startsWith("/api/v1/sessions/") ||
      pathname.startsWith("/api/v1/turns") ||
      pathname.startsWith("/api/v1/harness") ||
      pathname.startsWith("/api/v1/models/") ||
      pathname.startsWith("/api/v1/workbench/model-profiles") ||
      /^\/api\/v1\/tasks\/[^/]+\/(turns|checkpoints|recover|wrap-up)/.test(pathname)
    ) {
      results.legacyRequests.push(`${response.request().method()} ${pathname}`);
    }
  });
  const shot = async name => { await page.screenshot({ path: `${out}/${name}.png`, fullPage: false }); results.screenshots.push(name); };
  const waitSplashGone = async () => { await page.getByTestId("boot-splash").waitFor({ state: "detached", timeout: 8000 }).catch(() => undefined); };

  // ---- Auth setup/login + terms.
  await page.goto(`${WEB}/#login`);
  await page.getByTestId("page-auth").waitFor({ timeout: 30000 });
  await page.getByTestId("auth-terms-dialog").waitFor({ timeout: 15000 });
  await page.getByTestId("auth-terms-accept").click();
  if (!authStatus.initialized) {
    await page.getByTestId("auth-username").fill(USERNAME);
    await page.getByTestId("auth-password").fill(PASSWORD);
    await page.getByTestId("auth-confirm").fill(PASSWORD);
    await page.getByTestId("auth-submit").click();
  } else {
    await page.getByTestId("auth-username").fill(USERNAME);
    await page.getByTestId("auth-password").fill(PASSWORD);
    await page.getByTestId("auth-submit").click();
  }
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30000 });
  await waitSplashGone();
  results.checks.login = true;

  // ---- 1. Core models page and legacy read-only partition.
  await page.getByTestId("nav-models").click();
  await page.getByTestId("page-models").waitFor({ timeout: 15000 });
  await waitFor(async () => (await page.getByTestId("model-profile-row-fake").count()) === 1, 15000, "core fake profile row");
  assert((await page.getByTestId("models-legacy-bff").count()) === 0, "legacy BFF models partition should be removed");
  const modelsText = await page.getByTestId("models-core-authority").innerText();
  assert(modelsText.includes("core") || modelsText.includes("Agent"), "core model authority notice missing");
  await shot("models-core");
  results.checks.coreModels = true;

  // ---- 2. Prompt variables: one-click insert + deterministic preview samples.
  await page.getByTestId("nav-agents").click();
  await page.getByTestId("page-agents").waitFor({ timeout: 15000 });
  await page.getByTestId("role-edit-solver").click();
  await page.getByTestId("roles-sheet").waitFor();
  await page.getByTestId("role-variable-AgentKey").click();
  const promptValue = await page.getByTestId("role-prompt").inputValue();
  assert(promptValue.includes("{{.AgentKey}}"), "variable insert did not update prompt");
  await page.getByTestId("role-preview").click();
  await waitFor(async () => (await page.getByTestId("role-preview-sample-values").count()) === 1, 15000, "preview sample values");
  const sampleText = await page.getByTestId("role-preview-sample-values").innerText();
  assert(sampleText.includes("AgentKey=solver"), `preview sample values missing solver: ${sampleText}`);
  const previewText = await page.getByTestId("role-preview-output").textContent() ?? "";
  assert(previewText.includes("solver") && !previewText.includes("{{.AgentKey}}"), "preview did not render variables");
  await page.getByTestId("roles-sheet-close").click();
  await page.getByTestId("roles-sheet").waitFor({ state: "detached" });
  results.checks.promptVariables = true;

  // ---- 3. Session create/pin/delete + /btw panel.
  await page.getByTestId("nav-conversations").click();
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached" });
  await page.getByTestId("agent-session-new").click();
  await waitFor(async () => (await page.locator('[data-testid="agent-model-select"] option[value="fake"]').count()) > 0, 15000, "fake model option");
  await page.getByTestId("agent-model-select").selectOption("fake");
  await page.getByTestId("agent-composer-input").fill("NO_TOOLS phase-5 btw main session");
  await page.getByTestId("agent-composer-send").click();
  await waitFor(async () => (await page.getByTestId("agent-assistant-text").count()) > 0, 30000, "main assistant answer");
  for (let attempt = 0; attempt < 40; attempt += 1) {
    if (page.url().includes("#conversations/")) break;
    await new Promise(resolve => setTimeout(resolve, 200));
  }
  const sessionId = await page.evaluate(() => decodeURIComponent(window.location.hash.split("/")[1] ?? ""));
  assert(sessionId.length > 0, "session id missing");
  await page.getByTestId(`agent-session-pin-button-${sessionId}`).click();
  await waitFor(async () => (await page.getByTestId(`agent-session-pinned-${sessionId}`).count()) === 1, 15000, "pinned badge");
  results.checks.sessionPin = true;

  await page.getByTestId("agent-open-btw").click();
  await page.getByTestId("agent-btw-panel").waitFor();
  await page.getByTestId("agent-btw-input").fill("NO_TOOLS 请解释当前会话目的");
  await page.getByTestId("agent-btw-ask").click();
  await waitFor(async () => {
    const item = page.locator('[data-testid^="agent-btw-item-"]').first();
    if ((await item.count()) === 0) return false;
    const text = (await item.innerText()).toLowerCase();
    return text.includes("completed") && text.includes("伪模型");
  }, 30000, "/btw completed answer");
  await shot("btw-panel");
  await page.getByTestId("agent-btw-clear").click();
  await waitFor(async () => (await page.locator('[data-testid^="agent-btw-item-"]').count()) === 0, 15000, "/btw history cleared");
  await page.getByTestId("agent-btw-close").click();
  results.checks.btwPanel = true;

  // Create a second session and delete it; pin badge / selection stays intact.
  await page.getByTestId("agent-session-new").click();
  await waitFor(async () => (await page.locator('[data-testid="agent-model-select"] option[value="fake"]').count()) > 0, 15000, "fake model option for second draft");
  await page.getByTestId("agent-model-select").selectOption("fake");
  await page.getByTestId("agent-composer-input").fill("NO_TOOLS second session to delete");
  await page.getByTestId("agent-composer-send").click();
  await waitFor(async () => (await page.getByTestId("agent-assistant-text").count()) > 0, 30000, "second assistant answer");
  await waitFor(async () => (await page.locator('[data-testid^="agent-session-s-"]').count()) >= 2, 15000, "two sessions");
  for (let attempt = 0; attempt < 40; attempt += 1) {
    if (page.url().includes("#conversations/")) break;
    await new Promise(resolve => setTimeout(resolve, 200));
  }
  const secondId = await page.evaluate(() => decodeURIComponent(window.location.hash.split("/")[1] ?? ""));
  assert(secondId.length > 0 && secondId !== sessionId, "second session id missing");
  await page.getByTestId(`agent-session-delete-button-${secondId}`).click();
  await waitFor(async () => (await page.getByTestId(`agent-session-${secondId}`).count()) === 0, 15000, "session deleted from list");
  results.checks.sessionDelete = true;

  // ---- 4. Tools page cleaned: only core agent tools section; removed aliases
  // and legacy routes fall back to the native conversation workspace.
  await page.getByTestId("nav-tools").click();
  await page.getByTestId("page-tools").waitFor();
  await page.getByTestId("tools-agent-section").waitFor();
  assert((await page.getByTestId("tools-tab-legacy").count()) === 0, "legacy tools tab should be removed");
  for (const hash of ["agent-tools", "agent-settings", "legacy-agents"]) {
    await page.goto(`${WEB}/#${hash}`);
    await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 15000 });
    assert((await page.getByTestId("page-agent-tools").count()) === 0, `${hash} deep-link alias should be removed`);
    assert((await page.getByTestId("page-legacy-agents").count()) === 0, "legacy agents page should be removed");
  }
  results.checks.toolsAndLegacyCleanup = true;

  results.ok = results.pageErrors.length === 0 && results.failingResponses.length === 0 && results.legacyRequests.length === 0;
  console.log(JSON.stringify(results, null, 2));
  await context.close();
  if (!results.ok) process.exitCode = 1;
} catch (error) {
  results.ok = false;
  results.error = error instanceof Error ? error.message : String(error);
  console.log(JSON.stringify(results, null, 2));
  process.exitCode = 1;
} finally {
  if (browser) await browser.close();
}

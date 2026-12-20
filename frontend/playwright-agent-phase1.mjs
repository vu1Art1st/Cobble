import { chromium } from "playwright-core";
import { mkdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

/**
 * Phase 1 native agent chat workspace end-to-end check (deterministic fake provider).
 *
 * Usage:
 *   COBBLE_AGENT_ENABLE_FAKE=1 ./start.sh workbench --no-build --port 18766
 *   W_API=http://127.0.0.1:18766 node frontend/playwright-agent-phase1.mjs
 *
 * Requires Chrome at /opt/google/chrome/chrome (or CHROME_PATH). Prints an
 * explicit SKIP reason when the workbench or Chrome is unavailable and exits 0.
 */
const API = process.env.W_API ?? "http://127.0.0.1:8765";
const WEB = process.env.W_WEB ?? API;
const CHROME = process.env.CHROME_PATH ?? "/opt/google/chrome/chrome";
const out = fileURLToPath(new URL("../var/evidence/frontend/playwright-agent-phase1/", import.meta.url));

function assert(condition, message) {
  if (!condition) throw new Error(message);
}
async function reachable(url) {
  try {
    const response = await fetch(url);
    return response.ok;
  } catch {
    return false;
  }
}
async function waitFor(predicate, timeoutMs, label) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await new Promise(resolve => setTimeout(resolve, 150));
  }
  throw new Error(`timed out waiting for ${label}`);
}

if (!(await reachable(`${API}/api/v1/agent/health`))) {
  console.log(`SKIP: core agent API is not reachable at ${API}; start it with COBBLE_AGENT_ENABLE_FAKE=1 ./start.sh workbench --no-build --port 18766`);
  process.exit(0);
}
await mkdir(out, { recursive: true });
const uploadPath = `${out}sample.txt`;
await writeFile(uploadPath, "phase1 attachment content\n");

let browser;
const results = { checks: {}, pageErrors: [], failingResponses: [] };
try {
  try {
    browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox"] });
  } catch (error) {
    console.log(`SKIP: Chrome is not available at ${CHROME}: ${error.message}`);
    process.exit(0);
  }
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
  const page = await context.newPage();
  page.on("pageerror", error => results.pageErrors.push(error.message));
  page.on("response", response => {
    if (response.url().includes("/api/") && response.status() >= 400) {
      results.failingResponses.push(`${response.status()} ${response.request().method()} ${response.url().replace(WEB, "")}`);
    }
  });

  await page.goto(`${WEB}/#conversations`);
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30_000 });
  results.checks.shellRendered = true;

  // New conversation (draft), choose the deterministic fake model.
  await page.getByTestId("agent-session-new").click();
  await page.getByTestId("agent-composer-input").waitFor();
  await waitFor(async () => (await page.locator('[data-testid="agent-model-select"] option[value="fake"]').count()) > 0, 15_000, "fake model option");
  await page.getByTestId("agent-model-select").selectOption("fake");

  // Upload an attachment, write a prompt, send.
  await page.getByTestId("agent-file-input").setInputFiles(uploadPath);
  await page.getByTestId("agent-file-chip-0").waitFor();
  await page.getByTestId("agent-composer-input").fill("Please solve the phase 1 end-to-end sample");
  await page.getByTestId("agent-composer-send").click();
  results.checks.messageSent = true;

  // Write + Shell tool calls; Shell requires approval.
  await page.getByTestId("agent-approval-allow").waitFor({ timeout: 30_000 });
  results.checks.approvalCardRendered = true;
  await page.getByTestId("agent-approval-allow").click();
  await waitFor(async () => (await page.getByTestId("agent-assistant-text").count()) > 0, 30_000, "assistant final answer");
  const finalText = await page.getByTestId("agent-assistant-text").first().innerText();
  assert(finalText.includes("已完成阶段 1 伪模型演练"), "assistant final answer missing");
  results.checks.toolLoopCompleted = true;

  await waitFor(async () => (await page.locator('[data-testid^="agent-tool-card-"]').count()) >= 2, 15_000, "two tool cards");
  const toolCardCount = await page.locator('[data-testid^="agent-tool-card-"]').count();
  assert(toolCardCount >= 2, `expected >=2 tool cards, got ${toolCardCount}`);
  results.checks.toolCards = toolCardCount;
  const denyButtons = await page.getByTestId("agent-approval-reject").count();
  results.checks.approvalHistoryRendered = denyButtons === 0;
  const toolCard = page.locator('[data-testid^="agent-tool-card-"]').first();
  await toolCard.locator("button").first().click();
  await page.locator('[data-testid^="agent-tool-detail-"]').first().waitFor();
  results.checks.toolDetailLazyLoaded = true;

  const overviewTokens = await page.getByTestId("agent-overview-tokens").innerText();
  assert(overviewTokens.trim().length > 0, "overview tokens missing");
  results.checks.overviewTokens = overviewTokens;

  // Session files modal: list, preview, download link, close.
  await page.getByTestId("agent-open-files").click();
  await page.getByTestId("agent-files-dialog").waitFor();
  await page.getByTestId("agent-file-workspace/fake_notes.txt").waitFor();
  await page.getByTestId("agent-file-workspace/fake_notes.txt").locator("button").click();
  await page.locator(".agent-preview-content").waitFor();
  const previewText = await page.locator(".agent-preview-content").innerText();
  assert(previewText.includes("phase 1 fake provider note"), "file preview missing workspace content");
  results.checks.filesModal = true;
  await page.getByTestId("agent-files-close").click();

  await page.screenshot({ path: `${out}/desktop-chat.png`, fullPage: true });

  // Reload restores the session from the URL hash and core transcript/events.
  await page.reload();
  await page.getByTestId("agent-assistant-text").first().waitFor({ timeout: 30_000 });
  assert((await page.getByTestId("agent-assistant-text").first().innerText()).includes("已完成阶段 1 伪模型演练"), "history not restored after reload");
  results.checks.reloadRestored = true;

  // Continue: a second user turn goes through the same governed tool loop.
  await page.getByTestId("agent-composer-input").fill("Continue the analysis");
  await page.getByTestId("agent-composer-send").click();
  await page.getByTestId("agent-approval-allow").waitFor({ timeout: 30_000 });
  await page.getByTestId("agent-approval-allow").click();
  await waitFor(async () => (await page.getByTestId("agent-assistant-text").count()) >= 2, 30_000, "second assistant answer");
  results.checks.continuedConversation = true;

  // Stop: a long Shell command is approved, then the operator stops the run.
  await page.getByTestId("agent-composer-input").fill('TOOL_CALL: {"name":"Shell","input":{"command":"sleep 30"}}');
  await page.getByTestId("agent-composer-send").click();
  await page.getByTestId("agent-approval-allow").waitFor({ timeout: 30_000 });
  await page.getByTestId("agent-approval-allow").click();
  await page.getByTestId("agent-composer-stop").waitFor({ timeout: 15_000 });
  await waitFor(async () => (await page.locator('[data-testid^="agent-tool-card-"]').count()) >= 5, 15_000, "sleep tool card");
  await page.getByTestId("agent-composer-stop").click();
  await page.getByTestId("agent-run-notice").first().waitFor({ timeout: 15_000 });
  await waitFor(async () => (await page.getByTestId("agent-composer-stop").count()) === 0, 15_000, "stop button hidden");
  results.checks.stopCancelled = true;

  assert(results.pageErrors.length === 0, `page errors: ${JSON.stringify(results.pageErrors)}`);
  const ignored = new Set(["/api/v1/agent/sessions", "/api/v1/agent/sessions/"]);
  const unexpected = results.failingResponses.filter(item => !ignored.has(item));
  assert(unexpected.length === 0, `failing responses: ${JSON.stringify(results.failingResponses)}`);
  await writeFile(`${out}/playwright-results.json`, JSON.stringify({ ok: true, results }, null, 2));
  console.log(JSON.stringify({ ok: true, results }, null, 2));
  await context.close();
} catch (error) {
  console.error(JSON.stringify({ ok: false, error: error.message, results }, null, 2));
  process.exitCode = 1;
} finally {
  if (browser) await browser.close();
}

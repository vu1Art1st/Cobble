import { chromium } from "playwright-core";
import { mkdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

/**
 * Phase 2 native agent workspace end-to-end check (deterministic fake provider).
 *
 * Covers: role selection (command), research record/status/experiment cards,
 * command -> 2 async solver children through the rail, child approvals in the
 * child session, wait_agents collection, writeup child producing WRITEUP.md +
 * exp.py, parent outcome referencing fresh evidence, aggregated files,
 * child cancel + parent stop, and reload restoration.
 *
 * Usage:
 *   COBBLE_AGENT_ENABLE_FAKE=1 ./start.sh workbench --no-build --port 18766
 *   W_API=http://127.0.0.1:18766 node frontend/playwright-agent-phase2.mjs
 */
const API = process.env.W_API ?? "http://127.0.0.1:8765";
const WEB = process.env.W_WEB ?? API;
const CHROME = process.env.CHROME_PATH ?? "/opt/google/chrome/chrome";
const out = fileURLToPath(new URL("../var/evidence/frontend/playwright-agent-phase2/", import.meta.url));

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
const tool = (name, input) => ({ tool_call: { name, input } });
const textStep = text => ({ text });
const plan = steps => `FAKE_PLAN: ${JSON.stringify({ steps })}`;

if (!(await reachable(`${API}/api/v1/agent/health`))) {
  console.log(`SKIP: core agent API is not reachable at ${API}; start it with COBBLE_AGENT_ENABLE_FAKE=1 ./start.sh workbench --no-build --port 18766`);
  process.exit(0);
}
await mkdir(out, { recursive: true });

const solverPlan = label => plan([
  tool("Shell", { command: `echo ${label}-shell` }),
  tool("Write", { file_path: `workspace/${label}.txt`, content: `${label} evidence` }),
  tool("research_status", { status: "completed", summary: `${label} solved`, evidence_ids: ["__LAST_EVIDENCE_ID__"] }),
]);
const writeupPlan = plan([
  tool("Write", { file_path: "workspace/WRITEUP.md", content: "# Writeup\n\nEvidence-backed draft; flag not yet verified.\n" }),
  tool("Write", { file_path: "workspace/exp.py", content: "#!/usr/bin/env python3\nprint('exp placeholder')\n" }),
  tool("report_outcome", {
    state: "partial", summary: "writeup drafted from real evidence", criterion: "WRITEUP.md and exp.py exist",
    artifacts: ["workspace/WRITEUP.md", "workspace/exp.py"],
  }),
  textStep("writeup complete"),
]);
const blockingPlan = plan([
  tool("Shell", { command: "sleep 30" }),
  textStep("never reached"),
]);
const mainPlan = plan([
  tool("Write", { file_path: "workspace/parent.txt", content: "parent evidence" }),
  tool("delegate_agents", {
    tasks: [
      { agent_key: "solver", task: `solve branch A\n${solverPlan("solver-a")}` },
      { agent_key: "solver", task: `solve branch B\n${solverPlan("solver-b")}` },
    ],
  }),
  // wait_agents returns when ANY result is ready; collect twice for two solvers.
  tool("wait_agents", { timeout_seconds: 20 }),
  tool("wait_agents", { timeout_seconds: 20 }),
  tool("delegate_agent", { agent_key: "writeup", task: `prepare final writeup\n${writeupPlan}` }),
  tool("Write", { file_path: "workspace/parent2.txt", content: "parent verification evidence" }),
  tool("research_experiment", { hypothesis: "parent checker accepts candidate", changed_variable: "input", prediction: "checker returns accepted" }),
  tool("research_record", { entry: { kind: "fact", summary: "parent evidence captured", evidence_ids: ["__LAST_EVIDENCE_ID__"] }, next_steps: ["hand off to writeup"] }),
  tool("report_outcome", {
    state: "verified", verification_level: "observed", summary: "parent verified with observed tool evidence",
    criterion: "flag observed in tool output", verification: "parent2.txt written by a governed Write tool",
    evidence: [{ id: "__LAST_EVIDENCE_ID__" }], artifacts: ["workspace/parent2.txt"],
  }),
  tool("research_status", { status: "completed", summary: "goal met with fresh evidence", evidence_ids: ["__LAST_EVIDENCE_ID__"] }),
]);

let browser;
const results = { checks: {}, pageErrors: [], failingResponses: [] };
try {
  try {
    browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox"] });
  } catch (error) {
    console.log(`SKIP: Chrome is not available at ${CHROME}: ${error.message}`);
    process.exit(0);
  }
  const context = await browser.newContext({ viewport: { width: 1560, height: 1000 } });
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

  // Draft: role picker has 4 roles, defaults to triage; choose command.
  await page.getByTestId("agent-session-new").click();
  await waitFor(async () => (await page.locator('[data-testid="agent-role-select"] option').count()) === 4, 15_000, "four roles");
  assert((await page.getByTestId("agent-role-select").inputValue()) === "triage", "default role is not triage");
  await page.getByTestId("agent-role-select").selectOption("command");
  results.checks.roleSelected = "command";
  await waitFor(async () => (await page.locator('[data-testid="agent-model-select"] option[value="fake"]').count()) > 0, 15_000, "fake model option");
  await page.getByTestId("agent-model-select").selectOption("fake");
  await page.getByTestId("agent-role-hint").waitFor();
  results.checks.roleHintRendered = true;

  await page.getByTestId("agent-composer-input").fill(mainPlan);
  await page.getByTestId("agent-composer-send").click();
  results.checks.messageSent = true;

  // Rail shows two solver children and pending approval hints.
  await waitFor(async () => (await page.locator('[data-testid^="agent-rail-child-"]').count()) >= 2, 30_000, "two solver rail cards");
  results.checks.railCards = await page.locator('[data-testid^="agent-rail-child-"]').count();
  await waitFor(async () => (await page.locator('[data-testid^="agent-rail-approval-"]').count()) >= 1, 30_000, "child pending approval hint");
  results.checks.railApprovalHint = true;

  const childIds = [];
  for (let i = 0; i < 2; i += 1) {
    const card = page.locator('[data-testid^="agent-rail-child-"]').nth(i);
    const cardId = await card.getAttribute("data-testid");
    const childId = cardId.replace(/^agent-rail-child-/, "");
    childIds.push(childId);
    await page.getByTestId(`agent-rail-open-${childId}`).click();
    await page.waitForFunction(hash => window.location.hash.includes(hash), childId);
    // Child approval is shown and decided inside the child session.
    await page.getByTestId("agent-approval-allow").waitFor({ timeout: 30_000 });
    await page.getByTestId("agent-approval-allow").click();
    await waitFor(async () => (await page.getByTestId("agent-assistant-text").count()) >= 1, 30_000, `child ${i + 1} final answer`);
    results.checks[`child${i + 1}ApprovedAndCompleted`] = true;
    await page.getByTestId("agent-back-parent").click();
    await waitFor(async () => (await page.locator('[data-testid="agent-subagent-rail"]').count()) === 1, 15_000, "back at parent rail");
  }
  results.checks.childSessionsOpened = childIds.join(",");

  // Parent completes only through research_status(completed); outcome + research panels.
  await page.getByTestId("agent-outcome-panel").waitFor({ timeout: 45_000 });
  await waitFor(async () => ((await page.getByTestId("agent-research-status").textContent()) ?? "").trim().toLowerCase() === "completed", 30_000, "research status completed");
  const outcomeState = ((await page.getByTestId("agent-outcome-state").textContent()) ?? "").trim().toLowerCase();
  assert(outcomeState === "verified", `outcome state ${outcomeState}`);
  results.checks.outcomePanel = outcomeState;
  results.checks.researchPanel = "completed";
  await waitFor(async () => (await page.locator('[data-testid^="agent-research-card-"]').count()) >= 1, 15_000, "research transcript card");
  await waitFor(async () => (await page.locator('[data-testid^="agent-outcome-card-"]').count()) >= 1, 15_000, "outcome transcript card");
  await waitFor(async () => (await page.locator('[data-testid^="agent-experiment-"]').count()) >= 1, 15_000, "experiment card");
  await waitFor(async () => (await page.locator('[data-testid^="agent-research-entry-"]').count()) >= 1, 15_000, "research record entry");
  results.checks.transcriptCards = true;
  await waitFor(async () => (await page.locator('[data-testid^="agent-rail-child-"]').count()) >= 3, 30_000, "writeup child in rail");
  results.checks.writeupChild = true;

  // Child writeup artifacts are aggregated in the parent's file modal.
  await page.getByTestId("agent-open-files").click();
  await page.getByTestId("agent-files-dialog").waitFor();
  const writeupRow = page.locator('[data-testid$="-workspace/WRITEUP.md"]').first();
  await writeupRow.waitFor({ timeout: 15_000 });
  await writeupRow.locator("button").first().click();
  await page.locator(".agent-preview-content").waitFor();
  const preview = await page.locator(".agent-preview-content").innerText();
  assert(preview.includes("# Writeup"), "writeup preview missing content");
  results.checks.aggregatedWriteup = true;
  await page.getByTestId("agent-files-close").click();

  await page.screenshot({ path: `${out}/desktop-chat.png`, fullPage: true });

  // Reload restores session, outcome panel and rail from core facts.
  await page.reload();
  await page.getByTestId("agent-outcome-panel").waitFor({ timeout: 30_000 });
  assert(((await page.getByTestId("agent-outcome-state").textContent()) ?? "").trim().toLowerCase() === "verified", "outcome panel not restored after reload");
  await waitFor(async () => (await page.locator('[data-testid^="agent-rail-child-"]').count()) >= 3, 15_000, "rail restored after reload");
  results.checks.reloadRestored = true;

  // Cancel a blocking child from the parent rail, then stop the parent run.
  await page.getByTestId("agent-composer-input").fill(plan([
    tool("delegate_agents", { tasks: [{ agent_key: "solver", task: `blocking branch\n${blockingPlan}` }] }),
    tool("wait_agents", { timeout_seconds: 30 }),
    // Keep the parent busy (pending approval) so the operator stop path is exercised.
    tool("Shell", { command: "sleep 30" }),
  ]));
  await page.getByTestId("agent-composer-send").click();
  await waitFor(async () => (await page.locator('[data-testid^="agent-rail-child-"]').count()) >= 4, 30_000, "blocking child rail card");
  const lastCard = page.locator('[data-testid^="agent-rail-child-"]').last();
  const lastCardId = (await lastCard.getAttribute("data-testid")).replace(/^agent-rail-child-/, "");
  await page.getByTestId(`agent-rail-cancel-${lastCardId}`).waitFor({ timeout: 30_000 });
  await page.getByTestId(`agent-rail-cancel-${lastCardId}`).click();
  await waitFor(async () => ((await page.getByTestId(`agent-rail-state-${lastCardId}`).textContent()) ?? "").trim().toLowerCase() === "cancelled", 30_000, "child cancelled in rail");
  results.checks.childCancelled = true;
  const stopButton = page.getByTestId("agent-composer-stop");
  await stopButton.waitFor({ timeout: 15_000 });
  await stopButton.click();
  await waitFor(async () => (await page.locator('[data-testid="agent-composer-stop"]').count()) === 0, 30_000, "parent run stopped");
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

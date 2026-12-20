import { chromium } from "playwright-core";
import { existsSync } from "node:fs";
import { mkdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

/**
 * Phase 3 native agent workspace end-to-end check (deterministic fake provider).
 *
 * Covers the Tier 1.5 admin surfaces (custom tools/worker catalog, SKILL.md
 * skills, core MCP management, system settings/rules/secrets, read-only audit/
 * usage/traffic) and a multi-tool solver flow with approval + rejection:
 * custom command tool -> traffic_search -> Skill -> shell_open (rejected) ->
 * research_status(completed).
 *
 * Usage:
 *   COBBLE_AGENT_ENABLE_FAKE=1 ./start.sh workbench --no-build --port 18766
 *   W_API=http://127.0.0.1:18766 node frontend/playwright-agent-phase3.mjs
 */
const API = process.env.W_API ?? "http://127.0.0.1:8765";
const WEB = process.env.W_WEB ?? API;
const CHROME_CANDIDATES = [process.env.CHROME_PATH, "/usr/bin/google-chrome", "/usr/bin/chromium", "/opt/google/chrome/chrome"].filter(Boolean);
const CHROME = CHROME_CANDIDATES.find(path => existsSync(path));
const out = fileURLToPath(new URL("../var/evidence/frontend/playwright-agent-phase3/", import.meta.url));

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
if (!CHROME) {
  console.log("SKIP: no Chrome/Chromium binary found for Playwright");
  process.exit(0);
}
await mkdir(out, { recursive: true });

// Make repeated runs idempotent: remove previous fixtures through the core API.
async function coreApi(method, path) {
  try {
    return await fetch(`${API}/api/v1/agent${path}`, { method });
  } catch {
    return undefined;
  }
}
try {
  const custom = await (await fetch(`${API}/api/v1/agent/tools/custom`)).json();
  for (const item of custom.tools ?? []) if (item.key === "ui_echo") await coreApi("DELETE", "/tools/custom/ui_echo");
  const skills = await (await fetch(`${API}/api/v1/agent/skills`)).json();
  for (const item of skills.skills ?? []) if (item.name === "ui-skill") await coreApi("DELETE", "/skills/ui-skill");
  const servers = await (await fetch(`${API}/api/v1/agent/mcp/servers`)).json();
  for (const item of servers.servers ?? []) if (item.name === "ui-mcp") await coreApi("DELETE", "/mcp/servers/ui-mcp");
  const secrets = await (await fetch(`${API}/api/v1/agent/secrets`)).json();
  for (const item of secrets.secrets ?? []) if (item.name === "ui-secret") await coreApi("DELETE", "/secrets/ui-secret");
  const rules = await (await fetch(`${API}/api/v1/agent/policy/rules`)).json();
  for (const item of rules.rules ?? []) if (item.name === "ui-deny-probe") await coreApi("DELETE", `/policy/rules/${item.id}`);
} catch {
  // Fresh core DB: nothing to clean.
}

const toolPlan = plan([
  tool("custom__ui_echo", { x: "chat-flow" }),
  tool("traffic_search", { query: "anything" }),
  tool("Skill", { name: "ui-skill" }),
  tool("shell_open", { command: "cat" }),
  tool("research_status", { status: "completed", summary: "phase 3 multi-tool flow complete", evidence_ids: ["__LAST_EVIDENCE_ID__"] }),
  textStep("phase-3 flow complete"),
]);

let browser;
const results = { checks: {}, pageErrors: [], failingResponses: [] };
try {
  browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
  const context = await browser.newContext({ viewport: { width: 1560, height: 1000 } });
  const page = await context.newPage();
  page.on("pageerror", error => results.pageErrors.push(error.message));
  page.on("response", response => {
    if (response.url().includes("/api/") && response.status() >= 400) {
      results.failingResponses.push(`${response.status()} ${response.request().method()} ${response.url().replace(WEB, "")}`);
    }
  });

  // ---- Agent tools: create a custom command tool, test it, verify catalog.
  await page.goto(`${WEB}/#tools`);
  await page.getByTestId("page-tools").waitFor({ timeout: 30_000 });
  await page.getByTestId("tools-agent-section").waitFor({ timeout: 30_000 });
  await page.getByTestId("custom-tool-new").click();
  await page.getByTestId("custom-tool-key").fill("ui_echo");
  await page.getByTestId("custom-tool-name").fill("UI Echo");
  await page.getByTestId("custom-tool-kind").selectOption("command");
  await page.getByTestId("custom-tool-template").fill("echo {x}");
  await page.getByTestId("custom-tool-schema").fill(JSON.stringify({ type: "object", properties: { x: { type: "string" } }, required: ["x"] }));
  await page.getByTestId("custom-tool-save").click();
  await page.getByTestId("custom-tool-row-ui_echo").waitFor({ timeout: 15_000 });
  results.checks.customToolCreated = true;
  await page.getByTestId("custom-tool-edit-ui_echo").click();
  await page.getByTestId("custom-tool-test-input").fill(JSON.stringify({ x: "from-ui-test" }));
  await page.getByTestId("custom-tool-test").click();
  await waitFor(async () => ((await page.getByTestId("custom-tool-test-output").textContent()) ?? "").includes("from-ui-test"), 20_000, "custom tool test output");
  results.checks.customToolTested = true;
  await waitFor(async () => (await page.locator('[data-testid^="agent-tool-"]').count()) > 10, 15_000, "agent tool catalog rows");
  results.checks.toolCatalogRendered = (await page.locator('[data-testid^="agent-tool-"]').count());

  // ---- Skills: create/edit SKILL.md, visibility metadata.
  await page.getByTestId("nav-skills").click();
  await page.getByTestId("page-skills").waitFor({ timeout: 20_000 });
  await page.getByTestId("skill-new-name").fill("ui-skill");
  await page.getByTestId("skill-create").click();
  await page.getByTestId("skill-row-ui-skill").waitFor({ timeout: 15_000 });
  await page.getByTestId("skill-editor").waitFor({ timeout: 15_000 });
  const skillContent = "---\nname: ui-skill\ndescription: UI skill fixture\n---\n\n# UI Skill\nUse traffic_search and research_record.\n";
  await page.getByTestId("skill-file-content").fill(skillContent);
  await page.getByTestId("skill-file-save").click();
  await waitFor(async () => (await page.getByTestId("admin-message").count()) > 0, 15_000, "skill saved message");
  results.checks.skillEdited = true;

  // ---- MCP: create -> failed test message (explicit, 200) -> delete.
  await page.getByTestId("nav-mcp").click();
  await page.getByTestId("page-agent-mcp").waitFor({ timeout: 20_000 });
  await page.getByTestId("mcp-legacy-note").waitFor();
  await page.getByTestId("mcp-server-new").click();
  await page.getByTestId("mcp-name").fill("ui-mcp");
  await page.getByTestId("mcp-transport").selectOption("stdio");
  await page.getByTestId("mcp-command").fill("/bin/echo");
  await page.getByTestId("mcp-args").fill("not-an-mcp-server");
  await page.getByTestId("mcp-save").click();
  await page.getByTestId("mcp-server-row-ui-mcp").waitFor({ timeout: 15_000 });
  results.checks.mcpCreated = true;
  await page.getByTestId("mcp-test-ui-mcp").click();
  await waitFor(async () => (await page.getByTestId("mcp-message").count()) > 0, 20_000, "mcp test message");
  results.checks.mcpExplicitFailure = ((await page.getByTestId("mcp-message").textContent()) ?? "").length > 0;
  await page.getByTestId("mcp-delete-ui-mcp").click();
  await page.getByTestId("mcp-delete-confirm-ui-mcp").click();
  await waitFor(async () => (await page.getByTestId("mcp-server-row-ui-mcp").count()) === 0, 15_000, "mcp deleted");
  results.checks.mcpDeleted = true;

  // ---- Agent settings: save approval timeout, create a write-only secret, rule CRUD.
  await page.getByTestId("nav-settings").click();
  await page.getByTestId("page-settings").waitFor({ timeout: 20_000 });
  await page.getByTestId("settings-tab-agent").click();
  await page.getByTestId("settings-network").waitFor();
  await page.getByTestId("settings-approval-timeout").fill("600");
  await page.getByTestId("settings-approval-save").click();
  await waitFor(async () => (await page.getByTestId("admin-message").count()) > 0, 15_000, "settings saved");
  results.checks.settingsSaved = true;
  await page.getByTestId("secret-name").fill("ui-secret");
  await page.getByTestId("secret-value").fill("ui-plaintext-must-not-leak");
  await page.getByTestId("secret-save").click();
  await page.getByTestId("secret-row-ui-secret").waitFor({ timeout: 15_000 });
  const settingsText = await page.locator('[data-testid="page-settings"]').innerText();
  assert(!settingsText.includes("ui-plaintext-must-not-leak"), "secret plaintext rendered in settings page");
  results.checks.secretWriteOnly = true;
  await page.getByTestId("policy-rule-name").fill("ui-deny-probe");
  await page.getByTestId("policy-rule-tool").fill("nonexistent_tool");
  await page.getByTestId("policy-rule-action").selectOption("deny");
  await page.getByTestId("policy-rule-save").click();
  const ruleRow = page.locator('[data-testid^="policy-rule-"]').filter({ hasText: "ui-deny-probe" }).first();
  await ruleRow.waitFor({ timeout: 15_000 });
  const ruleRowId = (await ruleRow.getAttribute("data-testid")).replace("policy-rule-", "");
  await page.getByTestId(`policy-rule-delete-${ruleRowId}`).click();
  await page.getByTestId(`policy-rule-delete-confirm-${ruleRowId}`).click();
  await waitFor(async () => (await page.locator('[data-testid^="policy-rule-"]').filter({ hasText: "ui-deny-probe" }).count()) === 0, 15_000, "policy rule deleted");
  results.checks.policyRuleCrud = true;
  await page.screenshot({ path: `${out}/agent-settings.png`, fullPage: true });

  // ---- Chat: solver multi-tool flow with approval then rejection.
  await page.getByTestId("nav-conversations").click();
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30_000 });
  await page.getByTestId("agent-session-new").click();
  await waitFor(async () => (await page.locator('[data-testid="agent-role-select"] option').count()) === 4, 15_000, "four roles");
  await page.getByTestId("agent-role-select").selectOption("solver");
  await waitFor(async () => (await page.locator('[data-testid="agent-model-select"] option[value="fake"]').count()) > 0, 15_000, "fake model option");
  await page.getByTestId("agent-model-select").selectOption("fake");
  await page.getByTestId("agent-composer-input").fill(toolPlan);
  await page.getByTestId("agent-composer-send").click();
  results.checks.flowSent = true;

  // First approval (custom command tool): risk/rule/snapshot visible, allow.
  await page.getByTestId("agent-approval-allow").first().waitFor({ timeout: 30_000 });
  const firstApproval = page.locator(".agent-approval-card").first();
  await firstApproval.getByTestId("agent-approval-risk").waitFor({ timeout: 10_000 });
  assert(((await firstApproval.getByTestId("agent-approval-risk").textContent()) ?? "").includes("high"), "approval risk not shown");
  await firstApproval.getByTestId("agent-approval-script").waitFor({ timeout: 10_000 });
  results.checks.approvalDetails = true;
  await firstApproval.getByTestId("agent-approval-allow").click();

  // Wait for the earlier allowed tool cards, then reject the PTY open approval.
  await waitFor(async () => (await page.locator(".agent-tool-card").filter({ hasText: "custom__ui_echo" }).count()) >= 1, 30_000, "custom tool card");
  await waitFor(async () => (await page.locator(".agent-tool-card").filter({ hasText: "Skill" }).count()) >= 1, 30_000, "Skill tool card");
  const shellApproval = page.locator(".agent-approval-card").filter({ hasText: "shell_open" }).first();
  await shellApproval.waitFor({ timeout: 30_000 });
  await shellApproval.getByTestId("agent-approval-reject").click();
  const shellStatus = page.locator(".agent-approval-card").filter({ hasText: "shell_open" }).locator('[data-testid^="agent-approval-status-"]').first();
  await waitFor(async () => ((await shellStatus.textContent()) ?? "").includes("拒绝"), 15_000, "rejection rendered");
  results.checks.approvalRejected = true;

  // The run finishes through research_status(completed) after the rejected tool.
  await waitFor(async () => (await page.getByTestId("agent-assistant-text").count()) >= 1, 40_000, "solver final answer");
  results.checks.finalAnswer = true;
  await waitFor(async () => (await page.locator(".agent-tool-card").filter({ hasText: "traffic_search" }).count()) >= 1, 15_000, "traffic_search card");
  await waitFor(async () => (await page.locator(".agent-tool-card").filter({ hasText: "shell_open" }).count()) >= 1, 15_000, "shell_open card");
  results.checks.multiToolCards = await page.locator(".agent-tool-card").count();
  const transcriptText = await page.getByTestId("agent-transcript").innerText();
  assert(transcriptText.includes("chat-flow"), "custom tool output not shown in transcript");
  results.checks.transcriptHasToolOutput = true;
  await page.screenshot({ path: `${out}/chat-flow.png`, fullPage: true });

  // ---- Read-only audit / usage / traffic page.
  await page.getByTestId("nav-audit").click();
  await page.getByTestId("page-audit").waitFor({ timeout: 20_000 });
  await waitFor(async () => (await page.locator('[data-testid^="audit-row-"]').count()) > 0, 15_000, "audit rows");
  await page.getByTestId("audit-verify").click();
  await page.getByTestId("audit-verify-result").waitFor({ timeout: 15_000 });
  assert(((await page.getByTestId("audit-verify-result").textContent()) ?? "").includes("完整"), "audit chain verify failed in UI");
  await page.getByTestId("usage-totals").waitFor({ timeout: 15_000 });
  results.checks.auditPage = true;
  await page.screenshot({ path: `${out}/audit.png`, fullPage: true });

  assert(results.pageErrors.length === 0, `page errors: ${JSON.stringify(results.pageErrors)}`);
  const unexpected = results.failingResponses.filter(item => !item.startsWith("404 "));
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

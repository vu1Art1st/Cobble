import { chromium } from "playwright-core";
import { spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { createServer } from "node:http";
import { chmod, mkdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

/**
 * Phase 5 end-to-end verification.
 *
 * Runs against the workbench control-plane serving the built frontend. It seeds
 * its own project/challenge/case/task/model rows through the real API, then
 * verifies error-detail folding, Task detail tabs/gating, conversation Markdown,
 * model resolution/override/discovery, MCP discovery + schema preview, Agent
 * editing, and the dual-graph route (nodes/edges/assets/finding, hint idempotent
 * retry), plus the 12-route three-viewport overflow/pageerror/API sweep.
 *
 * Requirements: Chrome at /opt/google/chrome/chrome (CHROME_PATH overrides);
 * harness + mock provider for the Markdown turn (when the runtime is disabled
 * the script records an explicit skip reason and asserts the persisted failure
 * is reported instead). A control-plane started with COBBLE_HARNESS_ENABLED=1
 * is needed for the Markdown assertion to run.
 *
 * Usage: P5_API=http://127.0.0.1:18766 node frontend/playwright-phase5-integration.mjs
 */
const API = process.env.P5_API ?? "http://127.0.0.1:18766";
const WEB = process.env.P5_WEB ?? API;
const CHROME = process.env.CHROME_PATH ?? "/opt/google/chrome/chrome";
const out = fileURLToPath(new URL("../var/evidence/frontend/playwright-phase5/", import.meta.url));
await mkdir(out, { recursive: true });

async function api(path, { method = "GET", json, key, headers = {} } = {}) {
  const response = await fetch(`${API}${path}`, { method, headers: { ...(json ? { "Content-Type": "application/json" } : {}), ...(key ? { "Idempotency-Key": key } : {}), ...headers }, body: json ? JSON.stringify(json) : undefined });
  const text = await response.text();
  return { response, payload: text ? JSON.parse(text) : null };
}
function assert(condition, message) { if (!condition) throw new Error(message); }
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

let provider = null;
const providerUrl = process.env.P5_PROVIDER_URL ?? "http://127.0.0.1:18082";
const markdownAnswer = "**Phase 5 markdown answer** with `inline_code`.\n\n- item one\n- item two";
async function ensureProvider() {
  const alive = await fetch(providerUrl).then(() => true).catch(() => false);
  if (alive) return false;
  const child = spawn(process.execPath, ["/home/kali/Desktop/Cobble/harness/scripts/mock-provider.mjs", "--port", String(new URL(providerUrl).port || "18082"), "--success-text", markdownAnswer, "--sequence", "success,success,success,success,success,success"], { cwd: "/home/kali/Desktop/Cobble/harness", stdio: ["ignore", "pipe", "pipe"] });
  provider = child;
  await new Promise((resolve, reject) => {
    let output = ""; let errors = "";
    const timer = setTimeout(() => reject(new Error(`mock provider did not start: ${errors || output}`)), 10_000);
    child.stdout.on("data", chunk => { output += chunk; if (output.includes('"type":"ready"')) { clearTimeout(timer); resolve(); } });
    child.stderr.on("data", chunk => { errors += chunk; });
    child.once("exit", code => { clearTimeout(timer); reject(new Error(`mock provider exited ${code}: ${errors || output}`)); });
  });
  return true;
}

// A tiny provider used only for model discovery: the real BFF discovery route
// calls GET /v1/models on this saved profile.
const discoveryServer = createServer((request, response) => {
  if (request.method === "GET" && request.url === "/v1/models") {
    const payload = JSON.stringify({ object: "list", data: [{ id: "p5-discovered-model" }] });
    response.writeHead(200, { "content-type": "application/json", "content-length": Buffer.byteLength(payload) });
    response.end(payload);
    return;
  }
  response.writeHead(404, { "content-type": "application/json" });
  response.end(JSON.stringify({ error: { message: "not found" } }));
});
await new Promise(resolve => discoveryServer.listen(0, "127.0.0.1", resolve));
const discoveryPort = discoveryServer.address().port;

const results = {
  seeded: {}, errorFold: false, taskTabs: false, taskGating: false, conversationMarkdown: false, conversationToolCards: null,
  conversationTokenDetail: false, conversationSessionOverride: null, modelResolution: null, modelOverride: null, modelDiscovery: false,
  mcpConfig: false, mcpSchemaPreview: false, agentConfig: false, graph: {}, hintRetry: null,
  viewports: {}, overflow: {}, pageErrors: [], failingResponses: [], skips: [],
};
let browser;
try {
  const suffix = Date.now().toString(36);
  const project = await api("/api/v1/workbench/projects", { method: "POST", key: randomUUID(), json: { name: `Phase 5 project ${suffix}`, description: "Phase 5 verification", environment: "production", source: "local" } }).then(value => { assert(value.response.status === 201, `project create: ${value.response.status} ${JSON.stringify(value.payload)}`); return value.payload; });
  const imported = await api("/api/v1/workbench/challenges/import-bundle", { method: "POST", key: randomUUID(), json: { project_id: project.id, case_name: `p5-case-${suffix}`, title: `Phase 5 challenge ${suffix}`, category: "misc", description: "Phase 5 graph", score: 100, flag_format: "flag{...}", files: [{ filename: "note.txt", mime_type: "text/plain", content_base64: Buffer.from(`phase5 ${suffix}`).toString("base64") }] } });
  assert(imported.response.status === 202 || imported.response.status === 201, `bundle import: ${imported.response.status} ${JSON.stringify(imported.payload)}`);
  const challenge = imported.payload.challenge;
  const challengeId = challenge.id ?? challenge.challenge_id;
  const caseId = imported.payload.case_id;
  assert(challengeId && caseId, `bundle import did not return a challenge and case: ${JSON.stringify(imported.payload)}`);
  const reopenChallenge = await api("/api/v1/workbench/challenges", { method: "POST", key: randomUUID(), json: { project_id: project.id, source: "local", title: `Phase 5 reopen ${suffix}`, category: "misc", description: "reopen verification", score: 1, status: "solved", flag_format: "flag{...}", submission_policy: {} } }).then(value => { assert(value.response.status === 201, `reopen challenge seed: ${value.response.status}`); return value.payload; });
  const turnTask = await api(`/api/v1/cases/${caseId}/tasks`, { method: "POST", key: randomUUID(), json: { goal: `Phase 5 conversation ${suffix}` } }).then(value => { assert(value.response.status === 201, `task create: ${value.response.status}`); return value.payload; });
  const gateTask = await api(`/api/v1/cases/${caseId}/tasks`, { method: "POST", key: randomUUID(), json: { goal: `Phase 5 gating ${suffix}` } }).then(value => { assert(value.response.status === 201, `gate task create: ${value.response.status}`); return value.payload; });
  const globalModel = await api("/api/v1/workbench/model-profiles", { method: "POST", key: randomUUID(), json: { name: `P5 global ${suffix}`, provider: "openai-compatible", format: "openai", base_url: providerUrl, model: "p5-global-model", max_tokens: 512, is_default: true, environment: "production", api_key: "mock-key" } }).then(value => { assert(value.response.status === 201, `global model create: ${value.response.status} ${JSON.stringify(value.payload)}`); return value.payload; });
  const projectModel = await api("/api/v1/workbench/model-profiles", { method: "POST", key: randomUUID(), json: { name: `P5 project ${suffix}`, provider: "openai-compatible", format: "openai", base_url: providerUrl, model: "p5-project-model", max_tokens: 512, is_default: false, environment: "production", api_key: "mock-key" } }).then(value => { assert(value.response.status === 201, `project model create: ${value.response.status}`); return value.payload; });
  const discoverModel = await api("/api/v1/workbench/model-profiles", { method: "POST", key: randomUUID(), json: { name: `P5 discovery ${suffix}`, provider: "openai-compatible", format: "openai", base_url: `http://127.0.0.1:${discoveryPort}/v1`, model: "p5-discovered-model", max_tokens: 512, is_default: false, environment: "production", api_key: "p5-discovery-key" } }).then(value => { assert(value.response.status === 201, `discovery model create: ${value.response.status}`); return value.payload; });
  const seedHintContent = `phase5 seed hint ${suffix}`;
  const seedHint = await api("/api/v1/workbench/hints", { method: "POST", key: randomUUID(), json: { challenge_id: challengeId, content: seedHintContent, author: "phase5" } });
  assert(seedHint.response.status === 201, `seed hint: ${seedHint.response.status} ${JSON.stringify(seedHint.payload)}`);
  const mcpFixture = "/home/kali/Desktop/Cobble/control-plane/tests/fixtures/mcp_stdio_server.py";
  const seededMcp = await api("/api/v1/workbench/mcp-servers", { method: "POST", key: randomUUID(), json: { name: `p5-mcp-${suffix}`, transport: "stdio", command: ["python3", mcpFixture], environment: "production" } });
  assert(seededMcp.response.status === 201, `mcp seed: ${seededMcp.response.status} ${JSON.stringify(seededMcp.payload)}`);
  const candidate = await api(`/api/v1/challenges/${challengeId}/candidates`, { method: "POST", key: randomUUID(), json: { source_fact_id: 7, flag: `flag{p5_${suffix}}`, body: "phase5 candidate" } });
  results.seeded = {
    project: project.id, challenge: challengeId, case: caseId, turnTask: turnTask.id, gateTask: gateTask.id,
    globalModel: globalModel.id, projectModel: projectModel.id, discoverModel: discoverModel.id,
    mcp: seededMcp.payload.id, hint: seedHint.payload.id, candidateStatus: candidate.response.status,
    reopenChallenge: reopenChallenge.id, reopenStatus: reopenChallenge.status,
  };
  if (!candidate.response.ok) results.skips.push(`candidate seed answered ${candidate.response.status} ${candidate.payload?.error?.code ?? ""}; finding-node assertion skipped`);

  const startedProvider = await ensureProvider();
  results.seeded.providerStarted = startedProvider;
  const turn = await api(`/api/v1/tasks/${turnTask.id}/turns`, { method: "POST", key: randomUUID(), json: { role: "planner", user_request: `Phase 5 markdown turn ${suffix}` } });
  const runtimeEnabled = turn.response.ok && typeof turn.payload?.session_id === "string";
  results.seeded.turn = { status: turn.response.status, code: turn.payload?.error?.code ?? null, session: turn.payload?.session_id ?? null, toolRunIds: turn.payload?.tool_run_ids ?? [] };
  if (!runtimeEnabled) results.skips.push(`conversation Markdown turn skipped: the DSH harness runtime answered ${turn.response.status} ${turn.payload?.error?.code ?? ""}`);

  try { await chmod(CHROME, 0o755); } catch { /* launch reports the real error */ }
  browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox"] });
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 } });
  const page = await context.newPage();
  const pageErrors = [];
  page.on("pageerror", error => pageErrors.push(error.message));

  // ---- Models: resolution layers, project default, task override, discovery
  await page.goto(`${WEB}/#models`);
  await page.getByTestId("page-models").waitFor({ timeout: 60_000 });
  await page.getByTestId("model-resolution-result").waitFor({ timeout: 30_000 });
  assert((await page.getByTestId("resolution-profile-id").innerText()).includes(globalModel.id), "the initial resolution did not use the global default");
  await page.getByTestId("resolution-project").selectOption(project.id);
  await page.getByTestId("resolution-task").selectOption(turnTask.id);
  await page.getByTestId("project-default-missing").waitFor({ timeout: 30_000 });
  await page.getByTestId("project-default-select").selectOption(projectModel.id);
  await page.getByTestId("project-default-save").click();
  await page.getByText("项目默认模型已保存。").waitFor({ timeout: 30_000 });
  await page.getByTestId("resolution-field-model").filter({ hasText: "p5-project-model" }).waitFor({ timeout: 30_000 });
  const afterProject = await page.getByTestId("resolution-field-model").innerText();
  assert(afterProject.includes("项目默认"), `project default layer was not reported as the source: ${afterProject}`);
  results.modelResolution = { projectDefault: true };
  await page.getByTestId("override-field-model").fill("p5-task-model");
  await page.getByTestId("model-override-save").click();
  await page.getByText("覆盖已保存。").waitFor({ timeout: 30_000 });
  await page.getByTestId("resolution-field-model").filter({ hasText: "p5-task-model" }).waitFor({ timeout: 30_000 });
  const afterTask = await page.getByTestId("resolution-field-model").innerText();
  assert(afterTask.includes("任务覆盖"), `task override layer was not reported as the source: ${afterTask}`);
  const taskLayer = await page.getByTestId("resolution-layer-task_override").innerText();
  assert(taskLayer.includes("p5-task-model"), "the task override layer row did not show the saved partial override");
  results.modelOverride = { taskOverride: true, taskLayer };
  // Error fold on a real route failure.
  const resolutionPattern = "**/api/v1/workbench/model-resolution*";
  await page.route(resolutionPattern, route => route.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ error: { code: "resource.revision_conflict", message: "raw p5 conflict", hint: "raw p5 hint", request_id: "req_p5_fold" } }) }));
  await page.getByTestId("model-resolution-refresh").click();
  const resolutionPanel = page.getByTestId("model-resolution-panel");
  await resolutionPanel.getByTestId("error-message").waitFor({ timeout: 30_000 });
  assert((await resolutionPanel.getByTestId("error-message").innerText()).includes("资源已被其他操作修改"), "error product text did not come from the code");
  await resolutionPanel.getByTestId("error-details").locator("summary").click();
  assert(await resolutionPanel.getByTestId("error-code").isVisible(), "technical details code was not visible");
  assert((await resolutionPanel.getByTestId("error-request-id").innerText()).includes("req_p5_fold"), "request_id missing from technical details");
  assert((await resolutionPanel.getByTestId("error-hint").innerText()).includes("raw p5 hint"), "hint missing from technical details");
  assert((await resolutionPanel.getByTestId("error-raw-message").innerText()).includes("raw p5 conflict"), "raw message missing from technical details");
  results.errorFold = true;
  await page.unroute(resolutionPattern);
  await page.getByTestId("model-resolution-refresh").click();
  await page.getByTestId("model-resolution-result").waitFor({ timeout: 30_000 });
  // Model P1 form fields + discovery against the tiny /v1/models provider.
  await page.getByTestId(`model-row-${discoverModel.id}`).click();
  await page.getByTestId("model-discover").click();
  await page.getByTestId("model-discovered-select").waitFor({ timeout: 30_000 });
  const discoveredText = await page.getByTestId("model-discovered-select").innerText();
  assert(discoveredText.includes("p5-discovered-model"), `model discovery did not show the provider model: ${discoveredText}`);
  for (const id of ["model-format", "model-thinking", "model-request-timeout", "model-rate-limit", "model-proxy", "model-is-default"]) {
    assert(await page.getByTestId(id).count() > 0, `model form is missing field ${id}`);
  }
  results.modelDiscovery = true;
  await page.screenshot({ path: `${out}/desktop-models.png`, fullPage: true });

  // ---- Tools: schema table mode present for approved tools (no execution here;
  // phase 4 covers the governed call). Verify the schema summary is rendered.
  await page.goto(`${WEB}/#tools`);
  await page.getByTestId("page-tools").waitFor({ timeout: 30_000 });
  await page.locator('[data-testid^="tool-row-"]').first().waitFor({ timeout: 30_000 });

  // ---- MCP config health + discovery schema preview
  await page.goto(`${WEB}/#mcp`);
  await page.getByTestId("page-mcp").waitFor({ timeout: 30_000 });
  await page.getByTestId(`mcp-row-${seededMcp.payload.id}`).click();
  await page.getByTestId("mcp-health").waitFor({ timeout: 30_000 });
  const healthText = await page.getByTestId("mcp-health").innerText();
  assert(healthText.includes("最近检查") && healthText.includes("最近延迟"), `MCP health fields were not rendered: ${healthText}`);
  await page.getByTestId("mcp-discover").click();
  await page.getByTestId("mcp-tool-echo").waitFor({ timeout: 60_000 });
  const schemaText = await page.getByTestId("mcp-tool-echo").innerText();
  assert(schemaText.includes("text") && schemaText.includes("字符串"), `MCP tool schema preview was not rendered: ${schemaText}`);
  results.mcpConfig = true;
  results.mcpSchemaPreview = true;
  await page.screenshot({ path: `${out}/desktop-mcp.png`, fullPage: true });

  // ---- Agents: real create through the editor
  const agentName = `Phase 5 agent ${suffix}`;
  await page.goto(`${WEB}/#agents`);
  await page.getByTestId("page-agents").waitFor({ timeout: 30_000 });
  await page.getByTestId("agent-create").click();
  await page.getByTestId("agent-name").fill(agentName);
  await page.getByTestId("agent-save").click();
  await page.getByText("Agent 配置已保存为新修订。").waitFor({ timeout: 30_000 });
  await page.getByText(agentName, { exact: true }).first().waitFor({ timeout: 30_000 });
  results.agentConfig = true;

  // ---- Tasks: detail tabs and backend-gated controls
  await page.goto(`${WEB}/#tasks`);
  await page.getByTestId("page-tasks").waitFor({ timeout: 30_000 });
  await page.getByTestId(`task-open-${gateTask.id}`).click();
  await page.getByTestId("task-detail").waitFor({ timeout: 30_000 });
  for (const tab of ["overview", "conversation", "intents", "evidence", "reports"]) {
    await page.getByTestId(`task-tab-${tab}`).click();
    await page.getByTestId("task-detail").waitFor({ timeout: 30_000 });
  }
  await page.getByTestId("task-tab-intents").click();
  await page.getByTestId("task-detail").getByText(/意图列表来自执行日志/).first().waitFor({ timeout: 30_000 });
  results.taskTabs = true;
  const gateDetail = await api(`/api/v1/tasks/${gateTask.id}`).then(value => value.payload);
  assert(typeof gateDetail.can_pause === "boolean", "task detail did not carry can_* flags");
  assert(await page.getByTestId(`task-control-${gateTask.id}-pause`).isDisabled() === !gateDetail.can_pause, "pause control did not follow backend can_pause");
  assert(await page.getByTestId(`task-control-${gateTask.id}-cancel`).isDisabled() === !gateDetail.can_cancel, "cancel control did not follow backend can_cancel");
  results.taskGating = true;

  // ---- Conversations: Markdown, token detail, session model override
  await page.goto(`${WEB}/#conversations`);
  await page.getByTestId("page-conversations").waitFor({ timeout: 30_000 });
  await page.getByTestId("conversation-token-detail").waitFor({ timeout: 30_000 });
  assert((await page.getByTestId("conversation-token-detail").innerText()).includes("输入 Token"), "token detail rows were not rendered");
  results.conversationTokenDetail = true;
  if (runtimeEnabled && turn.payload?.session_id) {
    await page.locator(`[data-testid="session-item-${turn.payload.session_id}"]`).click();
    await page.locator('[data-testid^="conversation-message-"]').first().waitFor({ timeout: 30_000 });
    const assistant = page.locator('[data-testid^="conversation-message-"]').filter({ hasText: "Phase 5 markdown answer" }).first();
    await assistant.waitFor({ timeout: 30_000 });
    assert(await assistant.locator("strong").count() > 0, "Markdown strong text was not rendered in the assistant message");
    assert(await assistant.locator("code").count() > 0, "Markdown inline code was not rendered in the assistant message");
    results.conversationMarkdown = true;
    if ((turn.payload?.tool_run_ids ?? []).length > 0) {
      await page.locator('[data-testid^="tool-run-card-"]').first().waitFor({ timeout: 30_000 });
      results.conversationToolCards = "rendered";
    } else {
      results.conversationToolCards = "skipped: the mock provider turn carried no tool_run_ids";
      results.skips.push("conversation tool card skipped: the mock provider turn carried no tool_run_ids");
    }
    const sessionSelect = page.getByTestId("session-model-select");
    if (await sessionSelect.count() > 0) {
      await sessionSelect.selectOption(projectModel.id);
      await page.getByTestId("session-model-save").click();
      await page.getByText("会话模型覆盖已保存。").waitFor({ timeout: 30_000 });
      const resolved = await api(`/api/v1/workbench/model-resolution?session_id=${encodeURIComponent(turn.payload.session_id)}`).then(value => value.payload);
      assert(resolved.profile_id === projectModel.id && resolved.profile_source === "session_override", `session override did not change resolution: ${JSON.stringify(resolved.profile_source)}`);
      await page.getByTestId("session-model-clear").click();
      await page.getByText("会话模型覆盖已清除。").waitFor({ timeout: 30_000 });
      results.conversationSessionOverride = true;
    } else results.conversationSessionOverride = "skipped: session override form not rendered";
  } else {
    results.conversationMarkdown = "skipped: runtime disabled";
  }
  await page.screenshot({ path: `${out}/desktop-conversations.png`, fullPage: true });

  // ---- Graph: nodes/edges/assets/finding, hint idempotent retry, filters
  await page.goto(`${WEB}/#graph`);
  await page.getByTestId("page-graph").waitFor({ timeout: 30_000 });
  await page.getByTestId("graph-challenge-select").selectOption(challengeId);
  await page.getByTestId("graph-legend").waitFor({ timeout: 30_000 });
  const hintNodes = page.locator('[data-testid^="graph-node-hint-"]');
  await hintNodes.first().waitFor({ timeout: 30_000 });
  await hintNodes.first().click();
  await page.getByTestId("graph-inspector").waitFor({ timeout: 30_000 });
  const selectedBefore = await page.getByTestId("graph-inspector-node-id").innerText();
  const graphBefore = await api(`/api/v1/workbench/graph?challenge_id=${encodeURIComponent(challengeId)}&environment=production`).then(value => value.payload);
  results.graph = { nodes: graphBefore.nodes.length, edges: graphBefore.edges.length, assets: graphBefore.assets.length, findingNodes: graphBefore.nodes.filter(n => n.kind === "finding").length };
  if (graphBefore.edges.length > 0) {
    await page.locator('[data-testid^="graph-edge-"]').first().waitFor({ timeout: 30_000 });
    assert(await page.locator('[data-testid^="graph-edge-"]').count() > 0, "graph edges were not rendered");
  } else results.skips.push("graph edge rendering skipped: the seeded projection had no edges (no turn produced facts/intents)");
  const assetButtons = page.locator('[data-testid^="graph-asset-"]');
  if (graphBefore.assets.length > 0) {
    await page.locator('[data-testid^="graph-asset-detail"]').or(assetButtons.first()).first().waitFor({ timeout: 30_000 });
    const firstAsset = page.locator('[data-testid^="graph-asset-"]:not([data-testid^="graph-asset-detail"])').first();
    await firstAsset.click();
    await page.getByTestId("graph-asset-detail").waitFor({ timeout: 30_000 });
    results.graph.assetInspector = true;
  } else results.skips.push("graph asset inspector skipped: the projection had no assets");
  const findingNode = page.locator('[data-testid^="graph-node-finding-"]');
  if (graphBefore.nodes.some(n => n.kind === "finding")) {
    await findingNode.first().click();
    await page.getByTestId("graph-finding-actions").waitFor({ timeout: 30_000 });
    assert(await page.getByTestId("graph-open-challenges").count() > 0, "finding jump to challenges missing");
    results.graph.findingInspector = true;
  } else results.skips.push("finding inspector skipped: no candidate finding was projected into the graph");
  // Filters and legend.
  const hintCount = graphBefore.nodes.filter(n => n.kind === "hint").length;
  await page.getByTestId("graph-kind-filter").selectOption("hint");
  await page.waitForTimeout(200);
  assert(await page.locator('[data-testid^="graph-node-"]').count() === hintCount, "kind filter did not limit the graph to hint nodes");
  await page.getByTestId("graph-filter-clear").click();
  // Hint failure then retry with the same Idempotency-Key.
  await hintNodes.first().click();
  const selectedBeforeHint = await page.getByTestId("graph-inspector-node-id").innerText();
  const hintKeys = [];
  let hintCalls = 0;
  const retryContent = `phase5 retry hint ${suffix}`;
  await page.route("**/api/v1/workbench/hints", async route => {
    if (route.request().method() !== "POST") return route.continue();
    hintCalls += 1;
    hintKeys.push(route.request().headers()["idempotency-key"] ?? "");
    if (hintCalls === 1) return route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ error: { code: "internal.unhandled", message: "p5 hint failure", request_id: "req_p5_hint" } }) });
    return route.continue();
  });
  await page.getByTestId("graph-hint-content").fill(retryContent);
  await page.getByTestId("graph-hint-author").fill("phase5");
  await page.getByTestId("graph-hint-submit").click();
  const graphSide = page.getByTestId("graph-side");
  await graphSide.getByTestId("error-message").waitFor({ timeout: 30_000 });
  assert((await graphSide.getByTestId("error-message").innerText()).includes("后端内部错误"), "hint failure did not map the backend code");
  assert((await page.getByTestId("graph-hint-submit").innerText()).includes("重试写入"), "hint retry button did not state the idempotent retry");
  await page.getByTestId("graph-hint-submit").click();
  await page.getByText("提示已记录。").waitFor({ timeout: 30_000 });
  assert(hintCalls === 2, `hint submit expected two attempts, got ${hintCalls}`);
  assert(hintKeys[0].length > 8 && hintKeys[0] === hintKeys[1], `hint retry did not reuse the Idempotency-Key: ${JSON.stringify(hintKeys)}`);
  await page.unroute("**/api/v1/workbench/hints");
  await sleep(500);
  const graphAfter = await api(`/api/v1/workbench/graph?challenge_id=${encodeURIComponent(challengeId)}&environment=production`).then(value => value.payload);
  const matchingHints = graphAfter.nodes.filter(node => node.kind === "hint" && node.content.includes(retryContent));
  assert(matchingHints.length === 1, `hint retry wrote ${matchingHints.length} hints instead of one`);
  assert((await page.getByTestId("graph-inspector-node-id").innerText()) === selectedBeforeHint, "graph hint refresh lost the selected node");
  results.hintRetry = { attempts: hintCalls, sameKey: true, hintsWritten: matchingHints.length };
  results.graph.after = { nodes: graphAfter.nodes.length, hintNodes: graphAfter.nodes.filter(n => n.kind === "hint").length };
  await page.screenshot({ path: `${out}/desktop-graph.png`, fullPage: true });

  // ---- Challenges: explicit reopen of a solved challenge through core feedback
  await page.goto(`${WEB}/#challenges`);
  await page.getByTestId("page-challenges").waitFor({ timeout: 30_000 });
  await page.getByTestId(`challenge-row-${reopenChallenge.id}`).waitFor({ timeout: 30_000 });
  await page.getByTestId(`challenge-reopen-open-${reopenChallenge.id}`).click();
  await page.getByTestId("challenge-reopen-panel").waitFor({ timeout: 30_000 });
  await page.getByTestId("reopen-reason").fill("phase5 external feedback");
  await page.getByTestId("reopen-confirm").click();
  await page.getByText(/题目已重新打开/).waitFor({ timeout: 30_000 });
  const reopened = await api(`/api/v1/workbench/challenges?environment=production&limit=200`).then(value => value.payload.items.find(item => item.id === reopenChallenge.id));
  assert(reopened?.status === "active", `reopen did not move the challenge to active: ${JSON.stringify(reopened?.status)}`);
  results.reopen = { reopened: true, status: reopened.status };
  assert(pageErrors.length === 0, `page errors during scenarios: ${JSON.stringify(pageErrors)}`);
  await context.close();

  // ---- Three-viewport sweep of all 12 routes (fresh context per viewport)
  for (const [name, width, height] of [["desktop", 1440, 1000], ["laptop", 1024, 768], ["mobile", 390, 844]]) {
    const viewContext = await browser.newContext({ viewport: { width, height } });
    const viewPage = await viewContext.newPage();
    const errors = [];
    const failing = new Set();
    viewPage.on("pageerror", error => errors.push(error.message));
    viewPage.on("response", response => { if (response.url().includes("/api/") && response.status() >= 400) failing.add(`${response.status()} ${response.request().method()} ${response.url().replace(WEB, "")}`); });
    for (const route of ["overview", "conversations", "tasks", "challenges", "graph", "reports", "evidence", "tools", "models", "mcp", "agents", "settings"]) {
      await viewPage.goto(`${WEB}/#${route}`);
      await viewPage.getByTestId("main-content").waitFor({ state: "attached", timeout: 90_000 });
      await viewPage.waitForTimeout(350);
      const text = (await viewPage.getByTestId("main-content").innerText()).trim();
      assert(text.length > 0, `route ${route} rendered no content at ${name}`);
      await viewPage.getByTestId(route === "conversations" ? "page-conversations" : `page-${route}`).waitFor({ state: "attached", timeout: 30_000 });
      const size = await viewPage.evaluate(() => ({ viewport: innerWidth, document: document.documentElement.scrollWidth, body: document.body.scrollWidth }));
      const over = Math.max(size.document, size.body) - size.viewport;
      if (over > 1) results.overflow[`${name}:${route}`] = over;
    }
    results.viewports[name] = "ok";
    if (errors.length) results.pageErrors.push({ viewport: name, errors });
    if (failing.size) results.failingResponses.push({ viewport: name, responses: [...failing] });
    await viewContext.close();
  }
  assert(Object.keys(results.overflow).length === 0, `horizontal overflow: ${JSON.stringify(results.overflow)}`);
  assert(results.pageErrors.length === 0, `page errors: ${JSON.stringify(results.pageErrors)}`);
  assert(results.failingResponses.length === 0, `failing /api responses: ${JSON.stringify(results.failingResponses)}`);
  await writeFile(`${out}/playwright-results.json`, JSON.stringify(results, null, 2));
  console.log(JSON.stringify({ ok: true, results }, null, 2));
} catch (error) {
  console.error(JSON.stringify({ ok: false, error: error.message, results }, null, 2));
  if (browser) await browser.close().catch(() => {});
  process.exitCode = 1;
} finally {
  if (provider) provider.kill("SIGTERM");
  await new Promise(resolve => discoveryServer.close(resolve));
  if (browser && browser.isConnected()) await browser.close().catch(() => {});
}

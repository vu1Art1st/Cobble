import { chromium } from "playwright-core";
import { existsSync } from "node:fs";
import { mkdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";

/**
 * Phase 6 UI parity check (03a/03b): real Chromium, 1440/1024/390 viewports,
 * light/dark, computed styles, focus/keyboard/a11y, reduced motion, contrast and
 * screenshots into var/evidence/frontend/ui-parity/.
 *
 * Runs against a local workbench with authentication enabled and the fake model:
 *   COBBLE_AGENT_ENABLE_FAKE=1 ./start.sh workbench --no-build --port 18790 --foreground
 *   W_API=http://127.0.0.1:18790 node frontend/playwright-ui-parity.mjs
 * If the workbench runs with COBBLE_AUTH_DISABLED=1, the auth-page checks are
 * reported as skipped and the rest runs against the local workbench.
 */
const API = process.env.W_API ?? "http://127.0.0.1:18790";
const WEB = process.env.W_WEB ?? API;
const CHROME = [process.env.CHROME_PATH, "/usr/bin/google-chrome", "/usr/bin/chromium", "/opt/google/chrome/chrome"].filter(Boolean).find(path => existsSync(path));
const out = fileURLToPath(new URL("../var/evidence/frontend/ui-parity/", import.meta.url));
const PASSWORD = process.env.UI_PARITY_PASSWORD ?? "Cobble-Phase6-92x";
const USERNAME = process.env.UI_PARITY_USERNAME ?? "admin";

function assert(condition, message) { if (!condition) throw new Error(message); }
async function waitFor(predicate, timeoutMs, label) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await new Promise(resolve => setTimeout(resolve, 150));
  }
  throw new Error("timed out waiting for " + label);
}
const tool = (name, input) => ({ tool_call: { name, input } });
const plan = steps => "FAKE_PLAN: " + JSON.stringify({ steps });

const statusResponse = await fetch(API + "/api/v1/auth/status");
if (!statusResponse.ok) { console.log("SKIP: workbench is not reachable at " + API + " (status " + statusResponse.status + ")"); process.exit(0); }
const authStatus = await statusResponse.json();
if (!CHROME) { console.log("SKIP: no Chrome/Chromium binary found for Playwright"); process.exit(0); }
await mkdir(out, { recursive: true });

const results = { ok: false, api: API, authMode: authStatus.auth_disabled ? "auth-disabled" : "real-auth", checks: {}, visual: {}, contrast: {}, screenshots: [], pageErrors: [], failingResponses: [] };
const shots = [];
let browser;
let failurePage = null;
let loginPassword = PASSWORD;
if (!authStatus.auth_disabled && authStatus.initialized) {
  const probe = await fetch(API + "/api/v1/auth/login", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ username: USERNAME, password: PASSWORD }) });
  if (!probe.ok) { console.log("SKIP: database already initialized with an unknown password; use a fresh database"); process.exit(0); }
}

const contrastInPage = (selector) => {
  const el = document.querySelector(selector);
  if (!el) return { selector, missing: true };
  const parse = value => {
    const m = value.match(/rgba?\(([^)]+)\)/);
    if (!m) return null;
    const parts = m[1].split(",").map(part => parseFloat(part.trim()));
    return { r: parts[0], g: parts[1], b: parts[2], a: parts.length > 3 ? parts[3] : 1 };
  };
  const lum = c => {
    const f = v => { const x = v / 255; return x <= 0.03928 ? x / 12.92 : Math.pow((x + 0.055) / 1.055, 2.4); };
    return 0.2126 * f(c.r) + 0.7152 * f(c.g) + 0.0722 * f(c.b);
  };
  const fg = parse(getComputedStyle(el).color);
  let node = el;
  let bg = null;
  while (node && node !== document.documentElement) {
    const c = parse(getComputedStyle(node).backgroundColor);
    if (c && c.a > 0.05) { bg = c; break; }
    node = node.parentElement;
  }
  if (!bg) bg = { r: 255, g: 255, b: 255, a: 1 };
  const l1 = lum(fg), l2 = lum(bg);
  const ratio = (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
  return { selector, ratio: Math.round(ratio * 100) / 100, color: getComputedStyle(el).color };
};

try {
  browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: "light" });
  const page = await context.newPage();
  failurePage = page;
  page.on("pageerror", error => results.pageErrors.push(error.message));
  page.on("dialog", dialog => void dialog.accept());
  page.on("response", response => {
    if (response.url().includes("/api/") && response.status() >= 400) results.failingResponses.push(response.status() + " " + response.request().method() + " " + response.url().replace(WEB, ""));
  });
  const shot = async name => { await page.screenshot({ path: out + "/" + name + ".png", fullPage: false }); shots.push(name); results.screenshots.push(name); };
  const dismissSplash = async () => { await page.getByTestId("boot-splash").waitFor({ state: "detached", timeout: 9000 }).catch(() => undefined); };
  const content = async testId => ((await page.getByTestId(testId).first().textContent()) ?? "").trim();
  const inner = async testId => ((await page.getByTestId(testId).first().innerText()) ?? "").trim();
  const focusInside = sel => page.evaluate(s => { const root = document.querySelector(s); return !!root && root.contains(document.activeElement); }, sel);
  const overflowPx = () => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  const gotoRoute = async (route, testId) => {
    await page.evaluate(value => { window.location.hash = value; }, route);
    await page.getByTestId(testId).waitFor({ state: "attached", timeout: 30000 });
    await page.waitForTimeout(300);
  };
  const waitRunIdle = async () => {
    await waitFor(async () => (await page.getByTestId("agent-receiving").count()) === 0 && (await page.getByTestId("agent-composer-stop").count()) === 0, 60000, "run idle");
  };

  // ---- 1. Auth screen: terms focus trap, Esc, reveal label, light/dark screenshots.
  if (!authStatus.auth_disabled) {
    await page.goto(WEB + "/#login");
    await page.getByTestId("page-auth").waitFor({ timeout: 30000 });
    await dismissSplash();
    await page.getByTestId("auth-terms-dialog").waitFor({ timeout: 15000 });
    await waitFor(() => focusInside('[data-testid="auth-terms-dialog"] .dialog'), 5000, "terms initial focus");
    for (let i = 0; i < 6; i += 1) { await page.keyboard.press("Tab"); assert(await focusInside('[data-testid="auth-terms-dialog"] .dialog'), "terms focus escaped on Tab"); }
    await page.keyboard.press("Escape");
    await page.getByTestId("auth-terms-dialog").waitFor({ state: "detached", timeout: 5000 });
    results.checks.authTermsFocusTrap = true;
    await page.locator(".auth-links button").first().click();
    await page.getByTestId("auth-terms-dialog").waitFor();
    await shot("auth-terms-light-1440");
    await page.getByTestId("auth-terms-accept").click();
    await page.getByTestId("auth-terms-dialog").waitFor({ state: "detached" });
    const reveal = page.locator(".auth-reveal");
    assert((await reveal.getAttribute("aria-label")) === "显示密码", "password reveal aria-label should be 显示密码");
    await reveal.click();
    assert((await reveal.getAttribute("aria-label")) === "隐藏密码", "password reveal aria-label should switch to 隐藏密码");
    await reveal.click();
    results.checks.authRevealAria = true;
    await shot("auth-light-1440");
    // dark auth context (setup form) before initializing.
    if (!authStatus.initialized) {
      const darkCtx = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: "dark" });
      await darkCtx.addInitScript(() => { try { localStorage.setItem("cobble.theme", "dark"); } catch (e) {} });
      const darkAuth = await darkCtx.newPage();
      await darkAuth.goto(WEB + "/#login");
      await darkAuth.getByTestId("page-auth").waitFor({ timeout: 30000 });
      await darkAuth.getByTestId("boot-splash").waitFor({ state: "detached", timeout: 9000 }).catch(() => undefined);
      if (await darkAuth.getByTestId("auth-terms-dialog").count()) await darkAuth.keyboard.press("Escape");
      await darkAuth.getByTestId("auth-terms-dialog").waitFor({ state: "detached", timeout: 4000 }).catch(() => undefined);
      await darkAuth.waitForTimeout(300);
      await darkAuth.screenshot({ path: out + "/auth-setup-dark-1440.png" });
      shots.push("auth-setup-dark-1440"); results.screenshots.push("auth-setup-dark-1440");
      await darkCtx.close();
    }
    if (!authStatus.initialized) {
      await page.getByTestId("auth-username").fill(USERNAME);
      await page.getByTestId("auth-password").fill(PASSWORD);
      await page.getByTestId("auth-confirm").fill(PASSWORD);
      await shot("auth-setup-light-1440");
      await page.getByTestId("auth-submit").click();
    } else {
      await page.getByTestId("auth-username").fill(USERNAME);
      await page.getByTestId("auth-password").fill(PASSWORD);
      await page.getByTestId("auth-submit").click();
    }
    await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30000 });
    await dismissSplash();
    results.checks.authSetupLogin = true;
  } else {
    results.checks.authSkipped = "COBBLE_AUTH_DISABLED=1 on the workbench";
    await page.goto(WEB + "/#conversations");
    await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30000 });
    await dismissSplash();
  }

  // ---- 2. Turn 1: text-only answer, status dictionary, overview order, step fold, timestamps.
  await page.getByTestId("agent-session-new").click();
  await waitFor(async () => (await page.locator('[data-testid="agent-role-select"] option').count()) === 4, 15000, "four roles");
  // writeup has no research gate, so a text-only reply ends as a clean completed run.
  await page.getByTestId("agent-role-select").selectOption("writeup");
  await waitFor(async () => (await page.locator('[data-testid="agent-model-select"] option[value="fake"]').count()) > 0, 15000, "fake model option");
  await page.getByTestId("agent-model-select").selectOption("fake");
  await page.getByTestId("agent-composer-input").fill(plan([{ text: "第一轮：仅文字回答完成。" }]));
  await page.getByTestId("agent-composer-send").click();
  await page.getByTestId("agent-assistant-text").first().waitFor({ timeout: 30000 });
  await waitRunIdle();
  await page.getByTestId("agent-session-open-s-").first().waitFor({ state: "attached", timeout: 15000 }).catch(() => undefined);
  await waitFor(async () => (await page.locator('[data-testid^="agent-session-s-"]').count()) >= 1, 15000, "session row");
  const session1 = decodeURIComponent((await page.evaluate(() => window.location.hash)).replace("#conversations/", ""));
  assert(session1.length > 0, "session id missing in hash");
  results.session1 = session1;
  const missionLabel = await inner("agent-mission-label");
  assert(missionLabel.includes("CTF CONTROL") && missionLabel.includes("SESSION #"), "missionBar should show CTF CONTROL / SESSION #id, got " + missionLabel);
  const cells = await page.evaluate(() => Array.from(document.querySelectorAll(".agent-overview-cell .agent-mono-label")).map(el => (el.textContent ?? "").trim()));
  results.visual.overviewCells = cells;
  assert(cells[0] === "执行" && cells[1] === "目标" && cells[2] === "本轮耗时" && cells[3] === "累计 Token", "overview order mismatch: " + JSON.stringify(cells));
  assert(cells.includes("结束原因") && cells.includes("调用"), "overview should show end reason and calls: " + JSON.stringify(cells));
  assert(!cells.includes("缓存读取"), "zero cache reads must not render the cache cell");
  assert((await inner("agent-overview-status")) === "运行结束", "execution label should be 运行结束");
  assert((await inner("agent-overview-outcome")) === "目标待验证", "default outcome label should be 目标待验证");
  assert((await inner("agent-overview-terminal")) === "正常结束", "end reason label should be 正常结束");
  assert(/^\d+\/\d+$/.test(await inner("agent-overview-budget")), "calls cell should be x/limit");
  assert((await inner("agent-latest-activity")).length > 0, "latest activity line missing");
  const timeText = await page.locator(".agent-msg-role time").first().innerText();
  assert(/^\d{2}\/\d{2} \d{2}:\d{2}$/.test(timeText.trim()), "transcript timestamp should be MM/DD HH:mm, got " + timeText);
  const sessionTime = await page.locator('[data-testid="agent-session-' + session1 + '"] time').first().innerText();
  assert(/^\d{2}\/\d{2} \d{2}:\d{2}$/.test(sessionTime.trim()), "session updated time missing, got " + sessionTime);
  assert((await page.getByTestId("agent-step-reasoning").count()) >= 1, "step row should show 含推理");
  const stepSummary = await page.locator("details.agent-step summary").first().innerText();
  assert(stepSummary.includes("含推理"), "collapsed step should contain 含推理");
  await page.locator("details.agent-step summary").first().click();
  await page.waitForTimeout(150);
  const stepBody = await page.locator("details.agent-step").first().innerText();
  assert(stepBody.includes("【推理】"), "expanded step should show 【推理】 (the 说明 branch is covered by the buildRenderUnits unit test)");
  assert((await page.getByTestId("agent-assistant-text").first().innerText()).includes("第一轮：仅文字回答完成"), "answer text missing");
  const lightContrast = [];
  for (const sel of [".agent-msg-body", ".agent-session-title", ".agent-mission-label", ".agent-role-mini", ".agent-overview-cell strong", ".agent-activity-text", ".agent-msg-role time", ".agent-step-summary", ".agent-step-reasoning", ".agent-msg-assistant .agent-markdown p", ".agent-role-chip", ".agent-composer-hint"]) {
    lightContrast.push(await page.evaluate(contrastInPage, sel));
  }
  results.contrast.light = lightContrast;
  for (const item of lightContrast) { assert(!item.missing && item.ratio >= 4.5, "light contrast below 4.5 for " + item.selector + ": " + JSON.stringify(item)); }
  await shot("chat-conversation-light-1440");
  results.checks.turn1TextAndDictionary = true;

  // ---- 3. Turn 2: Write + Shell approval; approval detail, allow, tool blocks, round divider.
  await page.getByTestId("agent-composer-input").fill(plan([
    tool("Write", { file_path: "workspace/parity-note.txt", content: "parity evidence" }),
    tool("Shell", { command: "echo parity-shell-ok" }),
    { text: "第二轮完成：工具与审批已记录。" },
  ]));
  await page.getByTestId("agent-composer-send").click();
  await page.getByTestId("agent-approval-allow").waitFor({ timeout: 30000 });
  await page.waitForTimeout(350);
  await page.locator(".agent-approval-card").first().scrollIntoViewIfNeeded();
  const approvalStyle = await page.evaluate(() => { const el = document.querySelector(".agent-approval-card"); const s = el ? getComputedStyle(el) : null; return s ? { borderLeftWidth: s.borderLeftWidth, borderLeftColor: s.borderLeftColor } : null; });
  results.visual.approval = approvalStyle;
  assert(approvalStyle && approvalStyle.borderLeftWidth === "2px" && approvalStyle.borderLeftColor === "rgb(216, 155, 39)", "approval card should have 2px amber left border on light: " + JSON.stringify(approvalStyle));
  const riskText = await content("agent-approval-risk");
  assert(riskText.includes("high") && riskText.includes("高"), "approval risk should show 高（high）: " + riskText);
  assert((await inner("agent-approval-risk")).toLowerCase().includes("high"), "approval risk visible label should include HIGH");
  const approvalId = (await page.locator('[data-testid^="agent-approval-status-"]').first().getAttribute("data-testid")).replace("agent-approval-status-", "");
  assert((await inner("agent-approval-status-" + approvalId)).includes("待审批"), "pending approval status should be 待审批");
  await shot("chat-approval-light-1440");
  await page.locator('[data-testid="agent-approval-details-' + approvalId + '"] > summary').click();
  await page.waitForTimeout(200);
  for (const tid of ["agent-approval-context", "agent-approval-review", "agent-approval-execution", "agent-approval-audit", "agent-approval-fingerprint"]) {
    assert((await page.getByTestId(tid).count()) === 1, "approval detail section missing: " + tid);
  }
  assert((await inner("agent-approval-audit-missing")).includes("未保存审计片段"), "audit missing notice should be explicit");
  assert((await inner("agent-approval-model-input-missing")).includes("未保存模型审查输入快照"), "model input missing notice should be explicit");
  await page.locator('[data-testid="agent-approval-script"] > summary').click();
  await page.waitForTimeout(150);
  assert((await page.locator('[data-testid="agent-approval-script"]').innerText()).includes("echo parity-shell-ok"), "script snapshot should include the command");
  await shot("chat-approval-detail-light-1440");
  await page.getByTestId("agent-approval-allow").click();
  await waitFor(async () => (await page.getByTestId("agent-assistant-text").count()) >= 2, 45000, "second answer");
  await waitRunIdle();
  assert((await inner("agent-approval-status-" + approvalId)).includes("已允许"), "approval should become 已允许");
  assert((await page.getByTestId("agent-approval-readonly-" + approvalId).count()) === 1, "decided approval should be marked 历史记录 · 只读");
  assert((await page.getByTestId("agent-approval-allow").count()) === 0 && (await page.getByTestId("agent-approval-reject").count()) === 0, "decided approval must not show allow/reject again");
  assert((await page.locator("details.agent-step").count()) >= 1, "thinking steps still folded");
  assert((await page.getByTestId("agent-round-divider").count()) === 1 && (await inner("agent-round-divider")).includes("第 2 轮"), "round 2 divider expected");
  assert((await page.locator('[data-testid^="agent-tool-card-"]').count()) >= 2, "two tool cards expected");
  const shellCard = page.locator(".agent-tool-card").filter({ hasText: "parity-shell-ok" }).first();
  await shellCard.locator(".agent-tool-head").click();
  await page.getByTestId("agent-tool-detail-" + ((await shellCard.getAttribute("data-testid")) ?? "").replace("agent-tool-card-", "")).waitFor({ timeout: 15000 });
  await page.waitForTimeout(250);
  const shellDetail = await shellCard.innerText();
  assert(shellDetail.includes("【命令】") && shellDetail.includes("【输出】"), "tool detail should show 【命令】/【输出】");
  assert(shellDetail.includes("parity-shell-ok") && shellDetail.includes("完成"), "shell tool output/status missing: " + shellDetail.slice(0, 300));
  const codeMax = await page.evaluate(() => { const el = document.querySelector(".agent-tool-detail .agent-code-block"); return el ? parseFloat(getComputedStyle(el).maxHeight) : 0; });
  results.visual.toolCodeMaxHeight = codeMax;
  assert(codeMax >= 300, "tool detail code block should be capped at 40dvh, got " + codeMax);
  assert((await shellCard.locator(".agent-tool-glyph").count()) === 1, "completed tool should show check glyph");
  await shot("chat-tools-light-1440");
  results.checks.turn2ApprovalAndTools = true;

  // ---- 4. Turn 3: bulk writes -> paging ("加载更早记录") with scroll anchor.
  const bulkSteps = [];
  for (let i = 0; i < 45; i += 1) bulkSteps.push(tool("Write", { file_path: "workspace/parity-bulk-" + i + ".txt", content: "bulk " + i }));
  bulkSteps.push({ text: "第三轮批量写入完成。" });
  await page.getByTestId("agent-composer-input").fill(plan(bulkSteps));
  await page.getByTestId("agent-composer-send").click();
  await waitFor(async () => ((await page.locator(".agent-transcript").innerText()) ?? "").includes("第三轮批量写入完成"), 90000, "third answer");
  await waitRunIdle();
  await page.getByTestId("agent-load-older").waitFor({ timeout: 15000 });
  const olderHint = await page.getByTestId("agent-load-older-row").innerText();
  await page.getByTestId("agent-load-older").scrollIntoViewIfNeeded();
  await page.waitForTimeout(250);
  const before = await page.evaluate(() => {
    const t = document.querySelector(".agent-transcript");
    const nodes = Array.from(t.querySelectorAll(".agent-msg, .agent-step, .agent-tool-card, .agent-round-divider"));
    const tRect = t.getBoundingClientRect();
    const idx = Math.max(0, nodes.findIndex(node => node.getBoundingClientRect().top >= tRect.top - 2));
    return { scrollTop: t.scrollTop, users: document.querySelectorAll('[data-testid="agent-user-message"]').length, hint: document.querySelector('[data-testid="agent-load-older-row"]')?.innerText ?? "", total: nodes.length, idx, markerTop: nodes[idx] ? nodes[idx].getBoundingClientRect().top : 0 };
  });
  await shot("chat-paging-light-1440");
  await page.getByTestId("agent-load-older").click();
  await page.waitForTimeout(500);
  const after = await page.evaluate(m => { const t = document.querySelector(".agent-transcript"); const nodes = Array.from(t.querySelectorAll(".agent-msg, .agent-step, .agent-tool-card, .agent-round-divider")); const same = nodes[m.idx + (nodes.length - m.total)]; return { scrollTop: t.scrollTop, users: document.querySelectorAll('[data-testid="agent-user-message"]').length, loadedAll: !!document.querySelector('[data-testid="agent-transcript-loaded-all"]'), markerTop: same ? same.getBoundingClientRect().top : null }; }, { idx: before.idx, total: before.total });
  results.visual.paging = { olderHint: olderHint.replace(/\s+/g, " ").trim(), before: { scrollTop: before.scrollTop, users: before.users, markerTop: before.markerTop }, after: { scrollTop: after.scrollTop, users: after.users, loadedAll: after.loadedAll, markerTop: after.markerTop } };
  assert(after.users > before.users, "loading older records should reveal more user messages (" + before.users + " -> " + after.users + ")");
  assert(after.scrollTop > before.scrollTop, "loading older records should move scrollTop down by the prepended height (" + before.scrollTop + " -> " + after.scrollTop + ")");
  assert(after.markerTop !== null && Math.abs(after.markerTop - before.markerTop) <= 3, "the previously visible message should stay anchored (top " + before.markerTop + " -> " + after.markerTop + ")");
  for (let i = 0; i < 6 && (await page.getByTestId("agent-load-older").count()) > 0; i += 1) { await page.getByTestId("agent-load-older").click(); await page.waitForTimeout(350); }
  await page.getByTestId("agent-transcript-loaded-all").waitFor({ timeout: 10000 });
  const loadedAllText = await inner("agent-transcript-loaded-all");
  assert(loadedAllText.includes("已加载全部"), "all-loaded footer expected, got " + loadedAllText);
  const rounds = await page.locator('[data-testid="agent-round-divider"]').allInnerTexts();
  assert(rounds.some(text => text.includes("第 2 轮")) && rounds.some(text => text.includes("第 3 轮")), "round dividers should be numbered after full load: " + JSON.stringify(rounds));
  await shot("chat-paging-all-light-1440");
  results.checks.turn3Paging = true;

  // ---- 5. Command session: delegation rail, outcome details, archive notice, files dialog, /btw.
  await page.getByTestId("agent-session-new").click();
  await waitFor(async () => (await page.locator('[data-testid="agent-role-select"] option').count()) === 4, 15000, "four roles");
  await page.getByTestId("agent-role-select").selectOption("command");
  await waitFor(async () => (await page.locator('[data-testid="agent-model-select"] option[value="fake"]').count()) > 0, 15000, "fake model option 2");
  await page.getByTestId("agent-model-select").selectOption("fake");
  const childPlan = plan([
    tool("Write", { file_path: "workspace/parity-child.txt", content: "child evidence" }),
    tool("report_outcome", { state: "partial", verification_level: "observed", summary: "child parity done", criterion: "child file exists", verification: "Write succeeded", evidence: [{ id: "__LAST_EVIDENCE_ID__" }], artifacts: ["workspace/parity-child.txt"] }),
    tool("research_status", { status: "completed", summary: "child parity complete", evidence_ids: ["__LAST_EVIDENCE_ID__"] }),
  ]);
  await page.getByTestId("agent-composer-input").fill(plan([
    tool("Write", { file_path: "workspace/parity-parent.txt", content: "parent evidence" }),
    tool("delegate_agents", { tasks: [{ agent_key: "solver", task: "solve parity child\n" + childPlan }] }),
    tool("wait_agents", { timeout_seconds: 20 }),
    tool("report_outcome", { state: "verified", verification_level: "observed", summary: "parity verified", criterion: "parity parent file written", verification: "Write tool succeeded", evidence: [{ id: "__LAST_EVIDENCE_ID__" }], artifacts: ["workspace/parity-parent.txt"] }),
    tool("research_status", { status: "completed", summary: "parity goal met with fresh evidence", evidence_ids: ["__LAST_EVIDENCE_ID__"] }),
    { text: "委派、目标报告与归档通知已完成。" },
  ]));
  await page.getByTestId("agent-composer-send").click();
  await page.getByTestId("agent-subagent-rail").waitFor({ timeout: 30000 });
  await waitFor(async () => (await page.locator('[data-testid^="agent-rail-child-"]').count()) >= 1, 45000, "rail child card");
  await waitFor(async () => (await page.getByTestId("agent-assistant-text").count()) >= 1, 60000, "parent final answer");
  await waitRunIdle();
  await page.getByTestId("agent-rail-recorded-count").waitFor({ timeout: 12000 });
  await page.waitForTimeout(400);
  const parentId = decodeURIComponent((await page.evaluate(() => window.location.hash)).replace("#conversations/", ""));
  results.parentId = parentId;
  const railCard = page.locator('[data-testid^="agent-rail-child-"]').first();
  const childId = ((await railCard.getAttribute("data-testid")) ?? "").replace("agent-rail-child-", "");
  const railText = await page.getByTestId("agent-subagent-rail").innerText();
  assert(railText.includes("1 已记录"), "rail should show recorded count, got: " + railText.slice(0, 120));
  const toggle = page.getByTestId("agent-rail-toggle-" + childId);
  const collapsedExpanded = await toggle.getAttribute("aria-expanded");
  assert(collapsedExpanded === "false", "finished rail card should default collapsed, aria-expanded=" + collapsedExpanded);
  assert((await page.getByTestId("agent-rail-activity-" + childId).count()) === 0, "collapsed rail card should not render its body");
  await toggle.click();
  await page.waitForTimeout(200);
  assert((await toggle.getAttribute("aria-expanded")) === "true", "rail card should expand on click");
  assert((await content("agent-rail-state-" + childId)) === "completed", "legacy raw state mirror expected completed");
  assert((await inner("agent-rail-state-label-" + childId)) === "运行结束", "rail state label should be 运行结束");
  const railActivity = await inner("agent-rail-activity-" + childId);
  assert(railActivity.includes("最近动态") && railActivity.length > 6, "rail recent activity should be visible");
  const newTab = page.getByTestId("agent-rail-open-newtab-" + childId);
  assert((await newTab.getAttribute("target")) === "_blank", "child rail link should open in a new tab");
  assert(((await newTab.getAttribute("href")) ?? "").includes("#conversations/" + childId), "child rail link should target the child session hash");
  assert((await inner("agent-rail-outcome-" + childId)).includes("部分进展"), "child rail outcome should be translated");
  // outcome details
  await page.getByTestId("agent-outcome-panel").waitFor({ timeout: 30000 });
  assert((await content("agent-outcome-state")) === "verified", "legacy outcome mirror expected verified");
  assert((await inner("agent-outcome-state-label")) === "已验证 · Agent 报告", "outcome state label");
  assert((await inner("agent-outcome-level-label")) === "实际观察", "verification level label");
  await page.locator('[data-testid="agent-outcome-panel"] > summary').click();
  await page.waitForTimeout(250);
  const outcomeText = await page.getByTestId("agent-outcome-panel").innerText();
  for (const label of ["验收条件", "验证等级", "验证记录", "证据", "产物"]) assert(outcomeText.includes(label), "outcome details missing " + label);
  assert((await page.locator('[data-testid^="agent-outcome-card-"]').count()) >= 1, "outcome transcript card missing");
  assert((await content("agent-research-status")) === "completed", "legacy research status mirror expected completed");
  assert((await inner("agent-research-state-label")) === "研究完成", "research status label should be 研究完成");
  await shot("chat-rail-outcome-light-1440");
  // archive notice (button emits archive.created -> transcript notice)
  await page.getByTestId("agent-create-archive").click();
  await waitFor(async () => ((await page.locator(".agent-transcript").innerText()) ?? "").includes("本轮已留档："), 15000, "archive created notice in transcript");
  results.checks.railOutcomeArchive = true;
  // files dialog: list, preview, focus trap, Esc close+focus restore, preview cleared, open workspace
  await page.getByTestId("agent-open-files").click();
  await page.getByTestId("agent-files-dialog").waitFor();
  await page.getByTestId("agent-file-workspace/parity-parent.txt").waitFor({ timeout: 15000 });
  assert((await page.locator('[data-testid^="agent-archive-"]').count()) >= 1, "archives block should list the created archive");
  await page.getByTestId("agent-file-workspace/parity-parent.txt").locator("button").first().click();
  await page.locator(".agent-preview-content").waitFor({ timeout: 15000 });
  assert((await page.locator(".agent-preview-content").innerText()).includes("parent evidence"), "file preview should show parent evidence");
  await waitFor(() => focusInside('[data-testid="agent-files-dialog"] .agent-modal'), 5000, "files dialog initial focus");
  for (let i = 0; i < 8; i += 1) { await page.keyboard.press("Tab"); assert(await focusInside('[data-testid="agent-files-dialog"] .agent-modal'), "files dialog focus escaped"); }
  await page.keyboard.press("Escape");
  await page.getByTestId("agent-files-dialog").waitFor({ state: "detached", timeout: 5000 });
  await page.waitForTimeout(200);
  const restored = await page.evaluate(() => (document.activeElement && document.activeElement.getAttribute("data-testid")) ?? "");
  results.visual.focusRestore = restored;
  assert(restored === "agent-open-files", "focus should return to the files trigger, got " + restored);
  await page.getByTestId("agent-open-files").click();
  await page.getByTestId("agent-files-dialog").waitFor();
  await page.waitForTimeout(200);
  assert((await page.locator(".agent-preview-content").count()) === 0, "closing files dialog must clear the preview");
  await page.getByTestId("agent-open-workspace").click();
  await page.getByTestId("page-workspace").waitFor({ timeout: 15000 });
  results.checks.filesDialog = true;
  // /btw panel on the parent session
  await page.evaluate(id => { window.location.hash = "conversations/" + encodeURIComponent(id); }, parentId);
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached" });
  await page.waitForTimeout(500);
  await page.getByTestId("agent-open-btw").click();
  await page.getByTestId("agent-btw-panel").waitFor();
  const btwInput = page.getByTestId("agent-btw-input");
  assert((await btwInput.getAttribute("maxlength")) === "4000", "btw input maxLength should be 4000");
  assert((await inner("agent-btw-snapshot")).length > 0, "btw snapshot bar missing");
  await btwInput.fill("NO_TOOLS 请简述当前目标");
  await page.getByTestId("agent-btw-ask").click();
  await waitFor(async () => { const item = page.locator('[data-testid^="agent-btw-item-"]').first(); if ((await item.count()) === 0) return false; const text = (await item.innerText()).toLowerCase(); return text.includes("伪模型") && text.includes("completed"); }, 30000, "btw answer with raw mirror");
  const btwItem = page.locator('[data-testid^="agent-btw-item-"]').first();
  assert((await btwItem.locator(".agent-btw-answer").count()) === 1, "btw answer should render markdown body");
  await shot("chat-btw-light-1440");
  await page.keyboard.press("Escape");
  await page.getByTestId("agent-btw-panel").waitFor({ state: "detached", timeout: 5000 });
  assert((await page.locator('[role="dialog"][aria-modal="true"]').count()) === 0, "no modal should remain open");
  results.checks.btwPanel = true;

  // ---- 6. Workspace dialogs: focus trap/Esc, focus restore, delete dialog Esc.
  await gotoRoute("workspace", "page-workspace");
  await waitFor(async () => (await page.getByTestId("workspace-session-select").inputValue()) === parentId, 15000, "workspace preferred session");
  await page.getByTestId("workspace-open-parity-parent.txt").waitFor({ timeout: 15000 });
  await page.getByTestId("workspace-open-parity-parent.txt").click();
  await page.getByTestId("workspace-editor").waitFor();
  await waitFor(() => focusInside('[data-testid="workspace-editor"] .dialog'), 5000, "editor focus");
  for (let i = 0; i < 6; i += 1) { await page.keyboard.press("Tab"); assert(await focusInside('[data-testid="workspace-editor"] .dialog'), "editor focus escaped"); }
  await page.keyboard.press("Escape");
  await page.getByTestId("workspace-editor").waitFor({ state: "detached", timeout: 5000 });
  await page.waitForTimeout(200);
  const wsRestored = await page.evaluate(() => (document.activeElement && document.activeElement.getAttribute("data-testid")) ?? "");
  results.visual.workspaceFocusRestore = wsRestored;
  assert(wsRestored === "workspace-open-parity-parent.txt", "focus should return to the workspace file button, got " + wsRestored);
  await page.getByTestId("workspace-delete-parity-parent.txt").click();
  await page.getByTestId("workspace-delete-dialog").waitFor();
  await page.keyboard.press("Escape");
  await page.getByTestId("workspace-delete-dialog").waitFor({ state: "detached", timeout: 5000 });
  results.checks.workspaceDialogs = true;

  // ---- 7. Legal dialog focus trap / Esc + settings page.
  await gotoRoute("settings", "page-settings");
  await page.getByTestId("settings-tab-about").click();
  await page.getByTestId("settings-open-legal").click();
  await page.getByTestId("legal-dialog").waitFor();
  await page.getByTestId("legal-dialog").locator(".legal-tabs").waitFor({ timeout: 15000 });
  await waitFor(() => focusInside('[data-testid="legal-dialog"] .dialog'), 5000, "legal focus");
  for (let i = 0; i < 6; i += 1) { await page.keyboard.press("Tab"); assert(await focusInside('[data-testid="legal-dialog"] .dialog'), "legal focus escaped"); }
  await page.keyboard.press("Escape");
  await page.getByTestId("legal-dialog").waitFor({ state: "detached", timeout: 5000 });
  await page.waitForTimeout(200);
  const legalRestored = await page.evaluate(() => (document.activeElement && document.activeElement.getAttribute("data-testid")) ?? "");
  results.visual.legalFocusRestore = legalRestored;
  assert(legalRestored === "settings-open-legal", "focus should return to settings-open-legal, got " + legalRestored);
  results.checks.legalDialog = true;

  // ---- 8. Page screenshots light 1440 + overflow checks.
  const coreRoutes = [
    ["overview", "page-overview"], ["conversations", "page-agent-chat"], ["workspace", "page-workspace"], ["agents", "page-agents"],
    ["contest-import", "page-contest-import"], ["settings", "page-settings"], ["tools", "page-tools"], ["skills", "page-skills"],
    ["mcp", "page-agent-mcp"], ["audit", "page-audit"], ["models", "page-models"],
  ];
  const lightShots = new Set(["overview", "workspace", "agents", "contest-import", "settings", "audit"]);
  for (const [route, testId] of coreRoutes) {
    await gotoRoute(route, testId);
    const overflow = await overflowPx();
    assert(overflow <= 1, "horizontal overflow at 1440 on " + route + ": " + overflow + "px");
    if (lightShots.has(route)) await shot("page-" + route + "-light-1440");
  }
  results.checks.pagesLight1440 = true;

  // dark theme: chat + pages, chat surface consistency, dark contrast
  await gotoRoute("settings", "page-settings");
  await page.getByTestId("settings-tab-appearance").click();
  await page.getByTestId("theme-option-dark").click();
  assert(((await page.locator("html").getAttribute("class")) ?? "").includes("dark"), "dark theme should add html.dark");
  await gotoRoute("conversations", "page-agent-chat");
  await page.evaluate(id => { window.location.hash = "conversations/" + encodeURIComponent(id); }, parentId);
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached" });
  await page.waitForTimeout(600);
  const darkSurfaces = await page.evaluate(() => { const color = sel => { const el = document.querySelector(sel); return el ? getComputedStyle(el).backgroundColor : null; }; return { session: color(".agent-session-column"), main: color(".agent-main-column"), transcript: color(".agent-transcript"), composer: color(".agent-composer"), textarea: color(".agent-composer textarea") }; });
  results.visual.chatDark = darkSurfaces;
  assert(new Set(Object.values(darkSurfaces).filter(Boolean)).size === 1 && Object.values(darkSurfaces).every(value => value === "rgb(20, 29, 32)"), "dark chat surfaces must share #141d20: " + JSON.stringify(darkSurfaces));
  const darkContrast = [];
  for (const sel of [".agent-msg-body", ".agent-session-title", ".agent-mission-label", ".agent-role-mini", ".agent-overview-cell strong", ".agent-activity-text", ".agent-msg-role time", ".agent-step-summary", ".agent-step-reasoning", ".agent-rail-card-toggle strong", ".agent-outcome-summary"]) {
    darkContrast.push(await page.evaluate(contrastInPage, sel));
  }
  results.contrast.dark = darkContrast;
  for (const item of darkContrast) { assert(!item.missing && item.ratio >= 4.5, "dark contrast below 4.5 for " + item.selector + ": " + JSON.stringify(item)); }
  await shot("chat-dark-1440");
  for (const [route, testId] of [["overview", "page-overview"], ["workspace", "page-workspace"], ["agents", "page-agents"], ["contest-import", "page-contest-import"], ["settings", "page-settings"], ["audit", "page-audit"]]) {
    await gotoRoute(route, testId);
    await shot("page-" + route + "-dark-1440");
  }
  results.checks.darkTheme = true;

  // back to light for responsive checks
  await gotoRoute("settings", "page-settings");
  await page.getByTestId("settings-tab-appearance").click();
  await page.getByTestId("theme-option-light").click();
  assert(!((await page.locator("html").getAttribute("class")) ?? "").includes("dark"), "light theme should remove html.dark");

  // ---- 9. Responsive 1024 + 390: no overflow on all core routes, mobile chat mutual exclusion, touch targets.
  for (const vp of [{ width: 1024, height: 768, name: "1024" }, { width: 390, height: 844, name: "390" }]) {
    await page.setViewportSize({ width: vp.width, height: vp.height });
    for (const [route, testId] of coreRoutes) {
      await gotoRoute(route, testId);
      const overflow = await overflowPx();
      assert(overflow <= 1, "horizontal overflow at " + vp.name + " on " + route + ": " + overflow + "px");
    }
    results.checks["noOverflow" + vp.name] = true;
  }
  await gotoRoute("conversations", "page-agent-chat");
  await page.evaluate(id => { window.location.hash = "conversations/" + encodeURIComponent(id); }, parentId);
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached" });
  await page.waitForTimeout(500);
  const mobileBefore = await page.evaluate(() => ({ sessionDisplay: getComputedStyle(document.querySelector(".agent-session-column")).display, mainDisplay: getComputedStyle(document.querySelector(".agent-main-column")).display, fontSize: parseFloat(getComputedStyle(document.querySelector('[data-testid="agent-composer-input"]')).fontSize), sendHeight: document.querySelector('[data-testid="agent-composer-send"]').getBoundingClientRect().height, navHeight: document.querySelector('[data-testid="agent-mobile-sessions"]').getBoundingClientRect().height }));
  results.visual.mobile = mobileBefore;
  assert(mobileBefore.sessionDisplay === "none" && mobileBefore.mainDisplay !== "none", "mobile should show chat only by default: " + JSON.stringify(mobileBefore));
  assert(mobileBefore.fontSize >= 16, "mobile composer font-size should be >=16px, got " + mobileBefore.fontSize);
  assert(mobileBefore.sendHeight >= 43.5, "mobile send button should be >=44px, got " + mobileBefore.sendHeight);
  assert(mobileBefore.navHeight >= 43.5, "mobile sessions button should be >=44px, got " + mobileBefore.navHeight);
  await page.getByTestId("agent-mobile-sessions").click();
  await page.waitForTimeout(250);
  const mobileList = await page.evaluate(() => ({ sessionDisplay: getComputedStyle(document.querySelector(".agent-session-column")).display, mainDisplay: getComputedStyle(document.querySelector(".agent-main-column")).display }));
  assert(mobileList.sessionDisplay !== "none" && mobileList.mainDisplay === "none", "mobile sessions view should replace the chat: " + JSON.stringify(mobileList));
  await page.getByTestId("agent-mobile-back").click();
  await page.waitForTimeout(250);
  const mobileBack = await page.evaluate(() => ({ sessionDisplay: getComputedStyle(document.querySelector(".agent-session-column")).display, mainDisplay: getComputedStyle(document.querySelector(".agent-main-column")).display }));
  assert(mobileBack.sessionDisplay === "none" && mobileBack.mainDisplay !== "none", "mobile back should restore chat: " + JSON.stringify(mobileBack));
  results.checks.mobileChatToggle = true;
  await shot("chat-mobile-390");
  await gotoRoute("settings", "page-settings");
  await shot("settings-mobile-390");
  await gotoRoute("agents", "page-agents");
  await shot("agents-mobile-390");
  await gotoRoute("workspace", "page-workspace");
  await shot("workspace-mobile-390");
  await gotoRoute("overview", "page-overview");
  await shot("overview-mobile-390");
  // mobile /btw drawer 85svh
  await page.setViewportSize({ width: 390, height: 844 });
  await gotoRoute("conversations", "page-agent-chat");
  await page.evaluate(id => { window.location.hash = "conversations/" + encodeURIComponent(id); }, parentId);
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached" });
  await page.waitForTimeout(500);
  await page.getByTestId("agent-open-btw").click();
  await page.getByTestId("agent-btw-panel").waitFor();
  const btwMobile = await page.evaluate(() => { const el = document.querySelector('[data-testid="agent-btw-panel"]'); const s = getComputedStyle(el); return { maxHeight: s.maxHeight, borderRadius: s.borderRadius, width: el.getBoundingClientRect().width }; });
  results.visual.btwMobile = btwMobile;
  assert(parseFloat(btwMobile.maxHeight) <= 844 * 0.86 && parseFloat(btwMobile.maxHeight) >= 844 * 0.84, "mobile /btw drawer max-height should be 85svh, got " + btwMobile.maxHeight);
  assert(btwMobile.borderRadius.startsWith("2px"), "mobile /btw drawer should keep 2px hard edges, got " + btwMobile.borderRadius);
  await shot("chat-btw-mobile-390");
  await page.keyboard.press("Escape");
  await page.getByTestId("agent-btw-panel").waitFor({ state: "detached", timeout: 5000 });
  await page.setViewportSize({ width: 1440, height: 900 });
  results.checks.mobileBtwDrawer = true;

  // ---- 10. Keyboard: skip link, focus ring, Ctrl/Cmd+B collapse, no trap.
  await page.evaluate(() => { window.location.hash = "conversations"; });
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached" });
  await page.waitForTimeout(500);
  await page.evaluate(() => { const body = document.body; body.setAttribute("tabindex", "-1"); body.focus(); window.scrollTo(0, 0); });
  await page.keyboard.press("Tab");
  const firstFocus = await page.evaluate(() => (document.activeElement && document.activeElement.getAttribute("data-testid")) ?? "");
  assert(firstFocus === "skip-link", "first Tab should focus the skip link, got " + firstFocus);
  const skipTop = await page.evaluate(() => document.querySelector('[data-testid="skip-link"]').getBoundingClientRect().top);
  assert(skipTop >= 0, "skip link should be visible on focus, top=" + skipTop);
  await page.keyboard.press("Enter");
  const afterSkip = await page.evaluate(() => (document.activeElement && document.activeElement.getAttribute("data-testid")) ?? "");
  assert(afterSkip === "main-content", "skip link should focus main content, got " + afterSkip);
  assert(!(await page.evaluate(() => window.location.hash)).includes("main-content"), "skip link must not change the hash route");
  await page.keyboard.press("Tab");
  const focusRing = await page.evaluate(() => { const el = document.activeElement; if (!el) return null; const s = getComputedStyle(el); return { tag: el.tagName, testid: el.getAttribute("data-testid"), outlineStyle: s.outlineStyle, outlineWidth: s.outlineWidth, outlineColor: s.outlineColor }; });
  results.visual.focusRing = focusRing;
  assert(focusRing && focusRing.outlineStyle === "solid" && parseFloat(focusRing.outlineWidth) >= 2, "Tab focus should show a visible outline: " + JSON.stringify(focusRing));
  results.checks.skipLinkAndFocusRing = true;
  await page.evaluate(() => { if (document.activeElement instanceof HTMLElement) document.activeElement.blur(); });
  await page.keyboard.press("Control+b");
  await page.waitForTimeout(250);
  const collapsed = await page.evaluate(() => ({ bodyClass: document.body.classList.contains("sidebar-collapsed"), width: document.querySelector(".sidebar").getBoundingClientRect().width, announcer: document.querySelector('[data-testid="a11y-announcer"]').textContent }));
  results.visual.sidebarCollapsed = collapsed;
  assert(collapsed.bodyClass && Math.abs(collapsed.width - 56) <= 1, "Ctrl+B should collapse sidebar to 56px: " + JSON.stringify(collapsed));
  assert(collapsed.announcer.includes("侧边栏已折叠"), "sidebar state should be announced");
  // nav labels stay available to assistive tech even when visually hidden
  const navName = await page.evaluate(() => { const el = document.querySelector('[data-testid="nav-overview"]'); return el ? (el.textContent ?? "").trim() : ""; });
  assert(navName.includes("概览"), "collapsed nav must keep its accessible text, got " + navName);
  await page.keyboard.press("Control+b");
  await page.waitForTimeout(250);
  const expanded = await page.evaluate(() => document.querySelector(".sidebar").getBoundingClientRect().width);
  assert(Math.abs(expanded - 264) <= 1, "Ctrl+B again should restore 264px sidebar, got " + expanded);
  // shortcut must not hijack typing in the composer
  await page.getByTestId("agent-composer-input").focus();
  await page.keyboard.press("Control+b");
  await page.waitForTimeout(200);
  assert(!(await page.evaluate(() => document.body.classList.contains("sidebar-collapsed"))), "Ctrl+B inside the composer must not collapse the sidebar");
  await page.evaluate(() => { if (document.activeElement instanceof HTMLElement) document.activeElement.blur(); });
  results.checks.sidebarShortcut = true;

  // ---- 11. Reduced motion: boot splash duration, live pulse disabled, transitions neutralized.
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.reload({ waitUntil: "domcontentloaded" });
  const splash = page.getByTestId("boot-splash");
  await splash.waitFor({ state: "attached", timeout: 2500 }).catch(() => undefined);
  if ((await splash.count()) > 0) {
    const splashAnim = await page.evaluate(() => ({ mark: getComputedStyle(document.querySelector(".boot-mark span")).animationName, progress: getComputedStyle(document.querySelector(".boot-progress span")).animationName }));
    results.visual.reducedBootAnimations = splashAnim;
    assert(splashAnim.mark === "none" && splashAnim.progress === "none", "reduced motion must disable boot animations: " + JSON.stringify(splashAnim));
  }
  const splashStart = Date.now();
  await splash.waitFor({ state: "detached", timeout: 4000 });
  results.visual.reducedSplashRemainingMs = Date.now() - splashStart;
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 15000 });
  await page.getByTestId("agent-session-new").click();
  await waitFor(async () => (await page.locator('[data-testid="agent-model-select"] option[value="fake"]').count()) > 0, 15000, "fake model option reduce");
  await page.getByTestId("agent-model-select").selectOption("fake");
  await page.getByTestId("agent-composer-input").fill(plan([tool("Shell", { command: "sleep 5" })]));
  await page.getByTestId("agent-composer-send").click();
  await page.getByTestId("agent-receiving").waitFor({ timeout: 20000 });
  const motion = await page.evaluate(() => { const dot = document.querySelector(".agent-receiving .agent-status-dot"); const chev = document.querySelector(".agent-summary-chevron"); return { dotAnimation: dot ? getComputedStyle(dot).animationName : null, chevronTransition: chev ? getComputedStyle(chev).transitionDuration : null }; });
  results.visual.reducedMotion = motion;
  assert(motion.dotAnimation === "none", "reduced motion must disable the RECEIVING pulse, got " + motion.dotAnimation);
  await page.getByTestId("agent-composer-stop").click();
  await waitRunIdle();
  await page.emulateMedia({ reducedMotion: "no-preference" });
  results.checks.reducedMotion = true;

  results.ok = results.pageErrors.length === 0 && results.failingResponses.length === 0;
  if (!results.ok) results.error = "pageErrors=" + JSON.stringify(results.pageErrors) + " failingResponses=" + JSON.stringify(results.failingResponses);
  await writeFile(out + "/results.json", JSON.stringify(results, null, 2));
  console.log(JSON.stringify({ ok: results.ok, checks: results.checks, screenshots: shots.length, pageErrors: results.pageErrors, failingResponses: results.failingResponses }, null, 2));
  await context.close();
  if (!results.ok) process.exitCode = 1;
} catch (error) {
  results.ok = false;
  results.error = error instanceof Error ? error.message : String(error);
  if (failurePage) { try { results.errorUrl = failurePage.url(); await failurePage.screenshot({ path: out + "/error.png" }); } catch (e) {} }
  await writeFile(out + "/results.json", JSON.stringify(results, null, 2));
  console.error(JSON.stringify({ ok: false, error: results.error, url: results.errorUrl, checks: results.checks, pageErrors: results.pageErrors, failingResponses: results.failingResponses, screenshots: shots }, null, 2));
  process.exitCode = 1;
} finally {
  if (browser) await browser.close();
}

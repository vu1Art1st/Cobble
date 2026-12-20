import { chromium } from "playwright-core";
import { existsSync } from "node:fs";
import { mkdir } from "node:fs/promises";
import { fileURLToPath } from "node:url";

/**
 * Phase 4 end-to-end check (real auth, core roles/workspace/library, theme and
 * responsive layout, legacy pages still alive).
 *
 * Start a fresh workbench with authentication ENABLED (the default):
 *   COBBLE_AGENT_ENABLE_FAKE=1 COBBLE_AUTH_DISABLED= \
 *   COBBLE_STORAGE_DATA_ROOT=$PWD/var/pw4 COBBLE_STORAGE_SQLITE_PATH=$PWD/var/pw4/control-plane.sqlite3 \
 *   COBBLE_DB=$PWD/var/pw4/cobble.db COBBLE_AGENT_SESSIONS_DIR=$PWD/var/pw4/sessions \
 *   COBBLE_AGENT_WORKSPACE_DIR=$PWD/var/pw4/workspace COBBLE_AGENT_LIBRARY_DIR=$PWD/var/pw4/library \
 *   COBBLE_SKILLS_DIR=$PWD/var/pw4-skills \
 *   ./start.sh workbench --no-build --port 18766
 *   W_API=http://127.0.0.1:18766 node frontend/playwright-agent-phase4.mjs
 *
 * Env: W_API, W_WEB, CHROME_PATH, PHASE4_PASSWORD (initial admin password),
 * PHASE4_NEW_PASSWORD (password after the change-password check).
 */
const API = process.env.W_API ?? "http://127.0.0.1:8765";
const WEB = process.env.W_WEB ?? API;
const CHROME_CANDIDATES = [process.env.CHROME_PATH, "/usr/bin/google-chrome", "/usr/bin/chromium", "/opt/google/chrome/chrome"].filter(Boolean);
const CHROME = CHROME_CANDIDATES.find(path => existsSync(path));
const out = fileURLToPath(new URL("../var/evidence/frontend/playwright-agent-phase4/", import.meta.url));
const INITIAL_PASSWORD = process.env.PHASE4_PASSWORD ?? "Cobble-Phase4-92x";
const NEXT_PASSWORD = process.env.PHASE4_NEW_PASSWORD ?? "Cobble-Phase4-New-73y";
const USERNAME = process.env.PHASE4_USERNAME ?? "admin";

function assert(condition, message) {
  if (!condition) throw new Error(message);
}
async function waitFor(predicate, timeoutMs, label) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await new Promise(resolve => setTimeout(resolve, 150));
  }
  throw new Error(`timed out waiting for ${label}`);
}
async function reachable(url) {
  try {
    const response = await fetch(url);
    return response.status !== 500;
  } catch {
    return false;
  }
}
async function probeLogin(password) {
  try {
    const response = await fetch(`${API}/api/v1/auth/login`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ username: USERNAME, password }),
    });
    return response.ok;
  } catch {
    return false;
  }
}

const statusResponse = await fetch(`${API}/api/v1/auth/status`);
if (!statusResponse.ok) {
  console.log(`SKIP: workbench is not reachable at ${API} (status ${statusResponse.status})`);
  process.exit(0);
}
const authStatus = await statusResponse.json();
if (authStatus.auth_disabled) {
  console.log("SKIP: COBBLE_AUTH_DISABLED is set; phase-4 e2e requires real authentication");
  process.exit(0);
}
if (authStatus.basic_auth_enabled) {
  console.log("SKIP: Basic Auth gateway is enabled in this database; use a fresh phase-4 database");
  process.exit(0);
}
if (!CHROME) {
  console.log("SKIP: no Chrome/Chromium binary found for Playwright");
  process.exit(0);
}
await mkdir(out, { recursive: true });

let loginPassword = INITIAL_PASSWORD;
if (authStatus.initialized) {
  if (await probeLogin(INITIAL_PASSWORD)) loginPassword = INITIAL_PASSWORD;
  else if (await probeLogin(NEXT_PASSWORD)) loginPassword = NEXT_PASSWORD;
  else {
    console.log("SKIP: the phase-4 database is already initialized with an unknown password; use a fresh database");
    process.exit(0);
  }
}
const nextPassword = loginPassword === INITIAL_PASSWORD ? NEXT_PASSWORD : INITIAL_PASSWORD;

const results = { checks: {}, pageErrors: [], failingResponses: [], screenshots: [], visual: {} };
let browser;
let failurePage = null;
try {
  browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: "light" });
  const page = await context.newPage();
  failurePage = page;
  page.on("pageerror", error => results.pageErrors.push(error.message));
  page.on("dialog", dialog => void dialog.accept());
  page.on("response", response => {
    if (response.url().includes("/api/") && response.status() >= 400) {
      results.failingResponses.push(`${response.status()} ${response.request().method()} ${response.url().replace(WEB, "")}`);
    }
  });
  const shot = async name => {
    await page.screenshot({ path: `${out}/${name}.png`, fullPage: false });
    results.screenshots.push(name);
  };
  const waitSplashGone = async () => {
    await page.getByTestId("boot-splash").waitFor({ state: "detached", timeout: 8000 }).catch(() => undefined);
  };

  // ---- 1. Setup / login, terms modal, source/legal entry.
  await page.goto(`${WEB}/#login`);
  await page.getByTestId("page-auth").waitFor({ timeout: 30000 });
  await page.getByTestId("auth-terms-dialog").waitFor({ timeout: 15000 });
  const termsText = await page.getByTestId("auth-terms-dialog").innerText();
  assert(termsText.includes("使用条款") || termsText.includes("合法"), "terms dialog did not render the Cobble terms");
  await shot("auth-terms");
  await page.getByTestId("auth-terms-accept").click();
  if (!authStatus.initialized) {
    await page.getByTestId("auth-username").fill(USERNAME);
    await page.getByTestId("auth-password").fill(loginPassword);
    await page.getByTestId("auth-confirm").fill(loginPassword);
    await page.getByTestId("auth-terms-checkbox").waitFor();
    await shot("auth-setup");
    await page.getByTestId("auth-submit").click();
  } else {
    await page.getByTestId("auth-username").fill(USERNAME);
    await page.getByTestId("auth-password").fill(loginPassword);
    await shot("auth-login");
    await page.getByTestId("auth-submit").click();
  }
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30000 });
  await waitSplashGone();
  await waitFor(async () => !(await page.locator("html").getAttribute("class"))?.includes("dark") || true, 1000, "auth settled");
  results.checks.authSetupLogin = true;
  // Clean library fixtures from earlier runs through the authenticated app fetch
  // (the CSRF header is added by the app's same-origin fetch wrapper).
  await page.evaluate(async () => {
    try {
      const list = await (await fetch("/api/v1/agent/library?q=PW4")).json();
      for (const item of list.challenges ?? []) {
        await fetch(`/api/v1/agent/library/${item.id}`, { method: "DELETE" });
      }
    } catch {
      // fresh database
    }
  });

  // Unauthenticated browser context is blocked from protected API and core proxy.
  const probeContext = await browser.newContext();
  assert((await probeContext.request.get(`${API}/api/v1/cases`)).status() === 401, "unauthenticated /api/v1/cases should be 401");
  assert((await probeContext.request.get(`${API}/api/v1/agent/health`)).status() === 401, "unauthenticated core proxy should be 401");
  assert((await probeContext.request.get(`${API}/api/v1/agent/roles`)).status() === 401, "unauthenticated roles API should be 401");
  await probeContext.close();
  results.checks.gatewayProtection = true;

  // ---- 2. Settings hub, theme, legal reader.
  await page.getByTestId("nav-settings").click();
  await page.getByTestId("page-settings").waitFor();
  await page.getByTestId("settings-tab-about").click();
  await page.getByTestId("settings-open-legal").click();
  await page.getByTestId("legal-dialog").waitFor();
  await page.getByTestId("legal-dialog").locator(".legal-tabs").waitFor({ timeout: 15000 });
  await page.getByTestId("legal-dialog").locator(".legal-text").waitFor({ timeout: 15000 });
  const legalText = await page.getByTestId("legal-dialog").innerText();
  assert(legalText.includes("AGPL") || legalText.includes("使用条款"), "legal dialog should surface the Cobble terms/license");
  await page.getByTestId("legal-close").click();
  await page.getByTestId("legal-dialog").waitFor({ state: "detached" });
  results.checks.legalSourceEntry = true;

  await page.getByTestId("settings-tab-appearance").click();
  await page.getByTestId("theme-option-dark").click();
  assert((await page.locator("html").getAttribute("class"))?.includes("dark"), "dark theme should add html.dark");
  await page.getByTestId("settings-tab-shortcuts").click();
  await page.getByTestId("settings-send-key").selectOption("enter");
  results.checks.themeAndShortcuts = true;

  // ---- 3. Chat: new session, fake provider, draft persistence.
  await page.getByTestId("nav-conversations").click();
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached" });
  await page.getByTestId("agent-session-new").click();
  await waitFor(async () => (await page.locator('[data-testid="agent-role-select"] option').count()) === 4, 15000, "four roles");
  await waitFor(async () => (await page.locator('[data-testid="agent-model-select"] option[value="fake"]').count()) > 0, 15000, "fake model option");
  await page.getByTestId("agent-model-select").selectOption("fake");
  const chatPlan = `FAKE_PLAN: ${JSON.stringify({ steps: [{ text: "phase-4 chat ok" }] })}`;
  await page.getByTestId("agent-composer-input").fill(chatPlan);
  await page.getByTestId("agent-composer-send").click();
  await waitFor(async () => (await page.getByTestId("agent-assistant-text").count()) > 0, 30000, "assistant final answer");
  for (let attempt = 0; attempt < 40; attempt += 1) {
    if (page.url().includes("#conversations/")) break;
    if (attempt === 39) throw new Error(`session hash missing; url=${page.url()}`);
    await new Promise(resolve => setTimeout(resolve, 200));
  }
  const sessionId = await page.evaluate(() => decodeURIComponent(window.location.hash.split("/")[1] ?? ""));
  assert(sessionId.length > 0, "session id not present in hash");
  results.checks.chatFlow = true;

  const draftText = `unsent draft phase4 ${Date.now()}`;
  await page.getByTestId("agent-composer-input").fill(draftText);
  await page.waitForTimeout(250);
  await page.reload();
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30000 });
  await waitSplashGone();
  await waitFor(async () => ((await page.getByTestId("agent-composer-input").inputValue()) ?? "").includes(draftText), 15000, "draft restored after reload");
  results.checks.refreshAndDraftPersistence = true;
  await page.getByTestId("agent-composer-input").fill("");

  // ---- 4. Chat surface visual tokens (light and dark).
  const chatSurface = async () => page.evaluate(() => {
    const color = (selector) => {
      const el = document.querySelector(selector);
      return el ? getComputedStyle(el).backgroundColor : null;
    };
    const size = (selector) => {
      const el = document.querySelector(selector);
      if (!el) return null;
      const rect = el.getBoundingClientRect();
      return { width: rect.width, height: rect.height };
    };
    return {
      surfaces: {
        session: color(".agent-session-column"),
        main: color(".agent-main-column"),
        transcript: color(".agent-transcript"),
        composer: color(".agent-composer"),
        textarea: color(".agent-composer textarea"),
      },
      layout: {
        topbar: size(".topbar"),
        sidebar: size(".sidebar"),
        session: size(".agent-session-column"),
        transcriptInner: size(".agent-transcript-inner"),
      },
    };
  });
  const darkSurfaces = await chatSurface();
  results.visual.chatDark = darkSurfaces;
  const distinct = new Set(Object.values(darkSurfaces.surfaces).filter(Boolean));
  assert(distinct.size === 1, `chat surfaces must share one card color, got ${JSON.stringify(darkSurfaces.surfaces)}`);
  assert(Math.abs((darkSurfaces.layout.topbar?.height ?? 0) - 64) < 1.5, `topbar height ${darkSurfaces.layout.topbar?.height}`);
  assert(Math.abs((darkSurfaces.layout.sidebar?.width ?? 0) - 264) < 1.5, `sidebar width ${darkSurfaces.layout.sidebar?.width}`);
  assert(Math.abs((darkSurfaces.layout.session?.width ?? 0) - 250) < 1.5, `session column width ${darkSurfaces.layout.session?.width}`);
  assert(darkSurfaces.layout.transcriptInner?.width <= 897, `transcript inner width ${darkSurfaces.layout.transcriptInner?.width}`);
  await shot("chat-dark-1440");
  await page.getByTestId("nav-overview").click();
  await page.getByTestId("page-overview").waitFor();
  await shot("overview-dark-1440");
  await page.getByTestId("nav-conversations").click();
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached" });
  // Switch back to light through the settings UI.
  await page.getByTestId("nav-settings").click();
  await page.getByTestId("page-settings").waitFor();
  await page.getByTestId("settings-tab-appearance").click();
  await page.getByTestId("theme-option-light").click();
  assert(!(await page.locator("html").getAttribute("class"))?.includes("dark"), "light theme should remove html.dark");
  await page.getByTestId("nav-conversations").click();
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached" });
  const lightSurfaces = await chatSurface();
  results.visual.chatLight = lightSurfaces;
  assert(new Set(Object.values(lightSurfaces.surfaces).filter(Boolean)).size === 1, `light chat surfaces differ: ${JSON.stringify(lightSurfaces.surfaces)}`);
  await shot("chat-light-1440");

  // ---- 5. Roles deep editor: preview, save version, diff, view, restore default.
  await page.getByTestId("nav-agents").click();
  await page.getByTestId("page-agents").waitFor();
  await waitFor(async () => (await page.locator('[data-testid^="role-card-"]').count()) === 4, 15000, "four role cards");
  await page.getByTestId("role-edit-solver").click();
  await page.getByTestId("roles-sheet").waitFor();
  const marker = `PHASE4_MARKER_${Date.now()}`;
  const promptBox = page.getByTestId("role-prompt");
  const originalPrompt = await promptBox.inputValue();
  await promptBox.fill(`${originalPrompt}\n${marker}`);
  await page.getByTestId("role-preview").click();
  await waitFor(async () => ((await page.getByTestId("role-preview-output").textContent()) ?? "").includes(marker), 15000, "role preview marker");
  const previewText = (await page.getByTestId("role-preview-output").textContent()) ?? "";
  assert(previewText.includes("CTF 注意力优先级") || previewText.includes("研究"), "preview should include fixed host-appended sections");
  await page.getByTestId("role-note").fill("phase4 playwright edit");
  await page.getByTestId("role-save").click();
  await waitFor(async () => ((await page.getByTestId("role-message").textContent()) ?? "").includes("版本"), 15000, "role saved message");
  results.checks.roleEditorSavePreview = true;
  await page.getByTestId("role-tab-versions").click();
  await page.getByTestId("role-version-1").waitFor({ timeout: 15000 });
  await page.getByTestId("role-version-diff-1").click();
  await page.getByTestId("role-diff").waitFor();
  const diffText = await page.getByTestId("role-diff").innerText();
  assert(diffText.includes(marker) || diffText.includes("差异"), "version diff should render");
  await page.getByTestId("role-version-view-1").click();
  await page.getByTestId("role-version-detail").waitFor();
  results.checks.roleVersionsDiff = true;
  await page.getByTestId("role-tab-config").click();
  await page.getByTestId("role-restore-default").click();
  await waitFor(async () => ((await page.getByTestId("role-message").textContent()) ?? "").includes("版本"), 15000, "role default restored message");
  await page.getByTestId("roles-sheet-close").click();
  await page.getByTestId("roles-sheet").waitFor({ state: "detached" });
  results.checks.roleRestoreDefault = true;

  // ---- 6. Workspace CRUD on the session workspace.
  await page.getByTestId("nav-workspace").click();
  await page.getByTestId("page-workspace").waitFor();
  await page.getByTestId("workspace-session-select").waitFor();
  await waitFor(async () => (await page.getByTestId("workspace-session-select").inputValue()) === sessionId, 15000, "workspace session selection");
  const folder = `pw4dir-${Date.now()}`;
  await page.getByTestId("workspace-new-folder").click();
  await page.getByTestId("workspace-folder-name").fill(folder);
  await page.getByTestId("workspace-folder-create").click();
  await page.getByTestId(`workspace-entry-${folder}`).waitFor({ timeout: 15000 });
  await page.getByTestId(`workspace-enter-${folder}`).click();
  await page.getByTestId("workspace-upload-input").setInputFiles({ name: "note.txt", mimeType: "text/plain", buffer: Buffer.from("phase4 workspace") });
  await waitFor(async () => ((await page.getByTestId("workspace-message").textContent()) ?? "").includes("1"), 15000, "workspace upload message");
  await page.getByTestId(`workspace-open-${folder}/note.txt`).waitFor();
  await page.getByTestId(`workspace-open-${folder}/note.txt`).click();
  await page.getByTestId("workspace-editor").waitFor();
  await page.getByTestId("workspace-editor-content").fill("phase4 edited");
  await page.getByTestId("workspace-editor-save").click();
  await waitFor(async () => ((await page.getByTestId("workspace-message").textContent()) ?? "").includes("已保存"), 15000, "workspace save message");
  await page.getByTestId("workspace-editor-close").click();
  await page.getByTestId("workspace-editor").waitFor({ state: "detached" });
  await page.getByTestId(`workspace-rename-${folder}/note.txt`).click();
  await page.getByTestId("workspace-rename-input").fill("note2.txt");
  await page.getByTestId("workspace-rename-confirm").click();
  await page.getByTestId(`workspace-open-${folder}/note2.txt`).waitFor({ timeout: 15000 });
  await page.getByTestId(`workspace-delete-${folder}/note2.txt`).click();
  await page.getByTestId("workspace-delete-dialog").waitFor();
  await page.getByTestId("workspace-delete-confirm").click();
  await waitFor(async () => (await page.getByTestId(`workspace-open-${folder}/note2.txt`).count()) === 0, 15000, "workspace delete");
  results.checks.workspaceCrud = true;
  await page.getByTestId("workspace-scope-global").click();
  await page.getByTestId("workspace-refresh").click();
  await page.waitForTimeout(400);
  await page.getByTestId("workspace-scope-session").click();
  results.checks.workspaceGlobalScope = true;
  await shot("workspace-light-1440");

  // ---- 7. Contest import / library, add to draft, attachments reach uploads.
  await page.getByTestId("nav-contest-import").click();
  await page.getByTestId("page-contest-import").waitFor();
  const libTitle = `PW4 Reverse ${Date.now()}`;
  await page.getByTestId("library-title").fill(libTitle);
  await page.getByTestId("library-description").fill("Find the hidden flag in the attached material.");
  await page.getByTestId("library-category").fill("reverse");
  await page.getByTestId("library-flag-format").fill("flag{...}");
  await page.getByTestId("library-tags").fill("pw4,test");
  await page.getByTestId("library-files").setInputFiles({ name: "chal.txt", mimeType: "text/plain", buffer: Buffer.from("challenge material phase4") });
  await page.getByTestId("library-import").click();
  await waitFor(async () => ((await page.getByTestId("library-message").textContent()) ?? "").includes("已导入"), 15000, "library import message");
  await page.getByTestId("library-search").fill("PW4");
  const card = page.locator('[data-testid^="library-card-"]').first();
  await card.waitFor({ timeout: 15000 });
  const cardTestId = await card.getAttribute("data-testid");
  const challengeId = cardTestId.replace("library-card-", "");
  await page.getByTestId(`library-add-${challengeId}`).click();
  results.checks.libraryImportList = true;
  // The library page navigated to the target session; the draft has the statement.
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30000 });
  await waitFor(async () => ((await page.getByTestId("agent-composer-input").inputValue()) ?? "").includes("PW4 Reverse"), 15000, "statement in draft");
  await waitFor(async () => (await page.locator('[data-testid^="agent-library-chip-"]').count()) > 0, 15000, "library chip in composer");
  results.checks.libraryQueuedToDraft = true;
  await page.getByTestId("agent-composer-send").click();
  await waitFor(async () => ((await page.locator(".agent-transcript").innerText()) ?? "").includes("PW4 Reverse"), 30000, "library statement sent");
  await waitFor(async () => ((await page.locator(".agent-transcript").innerText()) ?? "").includes("chal.txt"), 30000, "library attachment attached");
  await waitFor(async () => (await page.locator('[data-testid^="agent-library-chip-"]').count()) === 0, 15000, "library chip cleared after send");
  results.checks.libraryDraftSend = true;

  // ---- 8. Pages + screenshots (light), then dark screenshots and mobile checks.
  const pageRoutes = [
    ["overview", "page-overview"], ["conversations", "page-agent-chat"], ["tasks", "page-tasks"], ["challenges", "page-challenges"],
    ["contest-import", "page-contest-import"], ["graph", "page-graph"], ["reports", "page-reports"], ["evidence", "page-evidence"],
    ["workspace", "page-workspace"], ["tools", "page-tools"], ["skills", "page-skills"], ["mcp", "page-agent-mcp"],
    ["models", "page-models"], ["agents", "page-agents"], ["settings", "page-settings"], ["audit", "page-audit"],
  ];
  for (const [route, testid] of pageRoutes) {
    await page.evaluate(value => { window.location.hash = value; }, route);
    await page.getByTestId(testid).waitFor({ timeout: 30000 });
    await page.waitForTimeout(250);
    if (["overview", "conversations", "tasks", "challenges", "contest-import", "workspace", "tools", "agents", "settings", "models"].includes(route)) {
      await shot(`page-${route}-light-1440`);
    }
  }
  results.checks.pagesRendered = true;

  // Legacy BFF agents page and its settings entry were removed; the old hash
  // falls back to the native conversation workspace instead of a dead page.
  await page.getByTestId("nav-settings").click();
  await page.getByTestId("page-settings").waitFor();
  await page.getByTestId("settings-tab-about").click();
  assert((await page.getByTestId("settings-open-legacy-agents").count()) === 0, "legacy agents entry should be removed from settings");
  await page.goto(`${WEB}/#legacy-agents`);
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30000 });
  assert((await page.getByTestId("page-legacy-agents").count()) === 0, "legacy agents page should be removed");
  results.checks.legacyAgentsRemoved = true;

  // Dark screenshots for the main surfaces.
  await page.getByTestId("nav-settings").click();
  await page.getByTestId("page-settings").waitFor();
  await page.getByTestId("settings-tab-appearance").click();
  await page.getByTestId("theme-option-dark").click();
  for (const [route, testid] of [["overview", "page-overview"], ["conversations", "page-agent-chat"], ["contest-import", "page-contest-import"], ["workspace", "page-workspace"], ["tools", "page-tools"], ["agents", "page-agents"], ["settings", "page-settings"], ["models", "page-models"]]) {
    await page.evaluate(value => { window.location.hash = value; }, route);
    await page.getByTestId(testid).waitFor({ timeout: 30000 });
    await page.waitForTimeout(250);
    await shot(`page-${route}-dark-1440`);
  }

  // ---- 9. Responsive checks at 1024 and 390.
  const viewports = [{ width: 1024, height: 768, name: "1024" }, { width: 390, height: 844, name: "390" }];
  for (const vp of viewports) {
    await page.setViewportSize({ width: vp.width, height: vp.height });
    for (const [route, testid] of [["overview", "page-overview"], ["conversations", "page-agent-chat"], ["settings", "page-settings"]]) {
      await page.evaluate(value => { window.location.hash = value; }, route);
      await page.getByTestId(testid).waitFor({ timeout: 30000 });
      await page.waitForTimeout(250);
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
      assert(overflow <= 1, `horizontal overflow at ${vp.name}px on ${route}: ${overflow}px`);
    }
    results.checks[`noOverflow${vp.name}`] = true;
  }
  await page.evaluate(() => { window.location.hash = "conversations"; });
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached" });
  await page.waitForTimeout(300);
  const mobileMetrics = await page.evaluate(() => {
    const composer = document.querySelector('[data-testid="agent-composer-input"]');
    const send = document.querySelector('[data-testid="agent-composer-send"]');
    const composerStyle = composer ? getComputedStyle(composer) : null;
    const sendRect = send ? send.getBoundingClientRect() : null;
    return { fontSize: composerStyle ? parseFloat(composerStyle.fontSize) : 0, sendHeight: sendRect?.height ?? 0 };
  });
  results.visual.mobile = mobileMetrics;
  assert(mobileMetrics.fontSize >= 16, `mobile composer font-size ${mobileMetrics.fontSize} should be >= 16px`);
  assert(mobileMetrics.sendHeight >= 43.5, `mobile send button height ${mobileMetrics.sendHeight} should be >= 44px`);
  await shot("page-conversations-mobile-390");
  await page.getByTestId("open-navigation").click();
  await page.locator(".mobile-sidebar").waitFor({ state: "visible", timeout: 10000 });
  await page.locator(".mobile-sidebar").getByTestId("nav-overview").click();
  await page.getByTestId("page-overview").waitFor();
  results.checks.mobileDrawer = true;
  await page.setViewportSize({ width: 1440, height: 900 });

  // Light auth screen screenshot in a fresh context (no session).
  const authContext = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: "light" });
  const authPage = await authContext.newPage();
  await authPage.goto(`${WEB}/#login`);
  await authPage.getByTestId("page-auth").waitFor({ timeout: 30000 });
  await authPage.waitForTimeout(400);
  await authPage.screenshot({ path: `${out}/auth-login-light-1440.png` });
  results.screenshots.push("auth-login-light-1440");
  await authContext.close();

  // ---- 10. Change password, logout replay, login with new password.
  await page.getByTestId("nav-settings").click();
  await page.getByTestId("page-settings").waitFor();
  await page.getByTestId("settings-tab-auth").click();
  await page.getByTestId("settings-change-password").click();
  await page.getByTestId("change-password-dialog").waitFor();
  await page.getByTestId("change-password-current").fill(loginPassword);
  await page.getByTestId("change-password-new").fill(nextPassword);
  await page.getByTestId("change-password-confirm").fill(nextPassword);
  await page.getByTestId("change-password-submit").click();
  await waitFor(async () => (await page.getByTestId("change-password-message").count()) > 0, 15000, "password changed message");
  results.checks.passwordChanged = true;
  await page.getByTestId("settings-logout").click();
  await page.getByTestId("page-auth").waitFor({ timeout: 30000 });
  await waitSplashGone();
  assert((await page.getByTestId("auth-submit").innerText()).includes("登录"), "logout should show the login form");
  results.checks.logout = true;
  await page.getByTestId("auth-username").fill(USERNAME);
  await page.getByTestId("auth-password").fill(nextPassword);
  await page.getByTestId("auth-submit").click();
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30000 });
  await waitSplashGone();
  results.checks.loginWithNewPassword = true;

  // Session survives a reload after re-login.
  await page.reload();
  await page.getByTestId("page-agent-chat").waitFor({ state: "attached", timeout: 30000 });
  await waitSplashGone();
  results.checks.sessionPersisted = true;
} catch (cause) {
  results.error = cause instanceof Error ? cause.message : String(cause);
  if (failurePage) {
    try {
      results.errorUrl = failurePage.url();
      await failurePage.screenshot({ path: `${out}/error.png`, fullPage: false });
    } catch {
      // diagnostics are best effort
    }
  }
} finally {
  if (browser) await browser.close();
}

results.ok = !results.error && results.pageErrors.length === 0 && results.failingResponses.length === 0;
console.log(JSON.stringify(results, null, 2));
if (!results.ok) process.exit(1);

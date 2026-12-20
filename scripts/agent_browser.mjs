#!/usr/bin/env node
// Cobble governed browser helper (phase 3). One process serves one agent
// session; it is spawned by the Go core and speaks line-delimited JSON over
// stdin/stdout. It uses playwright-core (already vendored in frontend) to drive
// a real Chromium browser. The core owns policy/approval/evidence; this helper
// only performs one browser action per request.

import { createRequire } from "node:module";
import path from "node:path";
import fs from "node:fs";

const root = process.env.COBBLE_ROOT || process.cwd();
const playwrightPath = process.env.COBBLE_PLAYWRIGHT_PATH || path.join(root, "frontend", "node_modules");
const require = createRequire(path.join(playwrightPath, "package.json"));

let chromium;
try {
  ({ chromium } = require("playwright-core"));
} catch (err) {
  process.stdout.write(JSON.stringify({ id: 0, ok: false, error: `browser runtime unavailable: playwright-core not found (${err.message}). Install frontend dependencies and a Chromium build.` }) + "\n");
  process.exit(0);
}

let browser = null;
let context = null;
let page = null;

function proxyConfig() {
  const raw = process.env.COBBLE_BROWSER_PROXY_URL || "";
  if (!raw) return undefined;
  try {
    const u = new URL(raw);
    const cfg = { server: `${u.protocol}//${u.host}` };
    if (u.username) cfg.username = decodeURIComponent(u.username);
    if (u.password) cfg.password = decodeURIComponent(u.password);
    return cfg;
  } catch {
    return undefined;
  }
}

async function ensureBrowser() {
  if (browser) return;
  const launch = {
    headless: process.env.COBBLE_BROWSER_HEADLESS !== "0",
    args: ["--no-sandbox", "--disable-dev-shm-usage"],
  };
  if (process.env.COBBLE_BROWSER_EXECUTABLE) launch.executablePath = process.env.COBBLE_BROWSER_EXECUTABLE;
  const proxy = proxyConfig();
  if (proxy) {
    // Playwright adds Chromium's <-loopback> bypass rule automatically when no
    // loopback host is listed in proxy.bypass, so localhost targets also go
    // through the core proxy (policy + traffic capture).
    launch.proxy = proxy;
  }
  browser = await chromium.launch(launch);
  context = await browser.newContext({
    ignoreHTTPSErrors: process.env.COBBLE_BROWSER_IGNORE_HTTPS === "1",
    viewport: { width: 1280, height: 800 },
  });
  page = await context.newPage();
}

async function ensurePage() {
  await ensureBrowser();
  if (!page || page.isClosed()) page = await context.newPage();
  return page;
}

async function snapshot(p) {
  const title = await p.title().catch(() => "");
  const text = await p.evaluate(() => (document.body ? document.body.innerText : "")).catch(() => "");
  const links = await p.$$eval("a[href]", els => els.slice(0, 100).map(e => ({ text: (e.textContent || "").trim().slice(0, 120), href: e.getAttribute("href") }))).catch(() => []);
  const forms = await p.$$eval("form", els => els.slice(0, 20).map(f => ({ action: f.getAttribute("action") || "", method: (f.getAttribute("method") || "get").toLowerCase(), inputs: [...f.querySelectorAll("input,button,select,textarea")].slice(0, 40).map(i => ({ tag: i.tagName.toLowerCase(), name: i.getAttribute("name") || "", type: i.getAttribute("type") || "" })) }))).catch(() => []);
  return { url: p.url(), title, text: String(text).slice(0, 60000), links, forms };
}

async function handle(req) {
  const action = req.action;
  if (action === "close") {
    return { closed: true, url: page ? page.url() : "" };
  }
  const p = await ensurePage();
  const timeout = Math.max(1000, Math.min(Number(req.timeout_ms) || 15000, 60000));
  switch (action) {
    case "open":
    case "navigate": {
      if (!req.url || !/^https?:\/\//i.test(req.url)) throw new Error("browser open requires an http(s) url");
      const resp = await p.goto(req.url, { waitUntil: "domcontentloaded", timeout });
      return { url: p.url(), title: await p.title().catch(() => ""), status: resp ? resp.status() : 0 };
    }
    case "snapshot":
      return snapshot(p);
    case "text": {
      const text = req.selector ? await p.locator(req.selector).first().innerText({ timeout }) : await p.evaluate(() => (document.body ? document.body.innerText : ""));
      return { url: p.url(), text: String(text).slice(0, 60000) };
    }
    case "html": {
      const html = await p.content();
      return { url: p.url(), html: String(html).slice(0, 120000), truncated: html.length > 120000 };
    }
    case "click": {
      if (!req.selector) throw new Error("browser click requires selector");
      await p.locator(req.selector).first().click({ timeout });
      if (req.wait_ms) await p.waitForTimeout(Math.min(Number(req.wait_ms), 30000));
      return { url: p.url(), title: await p.title().catch(() => "") };
    }
    case "type": {
      if (!req.selector) throw new Error("browser type requires selector");
      await p.locator(req.selector).first().fill(String(req.text ?? ""), { timeout });
      return { url: p.url(), filled: true };
    }
    case "press": {
      if (!req.selector) {
        await p.keyboard.press(String(req.key || "Enter"));
      } else {
        await p.locator(req.selector).first().press(String(req.key || "Enter"), { timeout });
      }
      return { url: p.url(), title: await p.title().catch(() => "") };
    }
    case "eval": {
      if (!req.js) throw new Error("browser eval requires js");
      const value = await p.evaluate(String(req.js));
      let text;
      try { text = JSON.stringify(value); } catch { text = String(value); }
      return { url: p.url(), result: String(text).slice(0, 60000) };
    }
    case "screenshot": {
      if (!req.screenshot_path) throw new Error("screenshot_path missing");
      fs.mkdirSync(path.dirname(req.screenshot_path), { recursive: true });
      await p.screenshot({ path: req.screenshot_path, fullPage: Boolean(req.full_page) });
      const stat = fs.statSync(req.screenshot_path);
      return { url: p.url(), path: req.screenshot_path, bytes: stat.size };
    }
    default:
      throw new Error(`unsupported browser action: ${action}`);
  }
}

let buffer = "";
process.stdin.setEncoding("utf8");
process.stdin.on("data", async chunk => {
  buffer += chunk;
  let idx;
  while ((idx = buffer.indexOf("\n")) >= 0) {
    const line = buffer.slice(0, idx).trim();
    buffer = buffer.slice(idx + 1);
    if (!line) continue;
    let req = {};
    try {
      req = JSON.parse(line);
    } catch (err) {
      process.stdout.write(JSON.stringify({ id: 0, ok: false, error: "invalid request JSON" }) + "\n");
      continue;
    }
    try {
      const result = await handle(req);
      process.stdout.write(JSON.stringify({ id: req.id, ok: true, result }) + "\n");
      if (req.action === "close") {
        try { if (browser) await browser.close(); } catch { /* ignore */ }
        process.exit(0);
      }
    } catch (err) {
      process.stdout.write(JSON.stringify({ id: req.id, ok: false, error: String(err && err.message ? err.message : err) }) + "\n");
    }
  }
});
process.stdin.on("end", async () => {
  try { if (browser) await browser.close(); } catch { /* ignore */ }
  process.exit(0);
});
process.on("SIGTERM", async () => {
  try { if (browser) await browser.close(); } catch { /* ignore */ }
  process.exit(0);
});

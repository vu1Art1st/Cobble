#!/usr/bin/env node
// Cobble governed browser helper (phase 3, CDP egress/capture added phase 6).
// One process serves one agent session; it is spawned by the Go core and
// speaks line-delimited JSON over stdin/stdout. It uses playwright-core (already
// vendored in frontend) to drive a real Chromium browser.
//
// Network governance does NOT rely on Chromium's --proxy-server flag (managed
// host policy can override it): the helper attaches a CDP session to the page,
// enables the Fetch domain at the Request stage for every URL, asks the core's
// loopback egress bridge for a policy decision (authoritative Go EgressPolicy +
// DNS/SSRF checks), aborts disallowed requests with Fetch.failRequest and lets
// allowed ones continue. Allowed exchanges are observed through the CDP Network
// domain (bounded bodies, binary-safe base64) and streamed back to the core as
// unsolicited {id:0,ok:true,event:'traffic',capture:{...}} lines; the core is the
// only writer of the traffic store and applies its existing redaction rules.
// The helper never writes cookies/authorization values to stdout logs, stderr
// logs or browser action results.

import { createRequire } from "node:module";
import path from "node:path";
import fs from "node:fs";
import http from "node:http";
import net from "node:net";
import dns from "node:dns";

const root = process.env.COBBLE_ROOT || process.cwd();
const playwrightPath = process.env.COBBLE_PLAYWRIGHT_PATH || path.join(root, "frontend", "node_modules");
const require = createRequire(path.join(playwrightPath, "package.json"));

function writeLine(obj) {
  try {
    process.stdout.write(JSON.stringify(obj) + "\n");
  } catch {
    /* core closed the pipe */
  }
}
process.stdout.on("error", () => process.exit(0));
process.on("unhandledRejection", () => {
  try { process.stderr.write("browser helper: internal rejection suppressed\n"); } catch { /* ignore */ }
});

let chromium;
try {
  ({ chromium } = require("playwright-core"));
} catch (err) {
  writeLine({ id: 0, ok: false, error: `browser runtime unavailable: playwright-core not found (${err.message}). Install frontend dependencies and a Chromium build.` });
  process.exit(0);
}

// Hard per-body cap for CDP capture. The core further bounds according to the
// traffic setting; this keeps a single stdout event line bounded in memory.
const MAX_CAPTURE_BODY = 2 * 1024 * 1024;
const MAX_HEADER_VALUE = 8192;
const MAX_HEADER_COUNT = 128;
const MAX_URL_LEN = 8192;
const MAX_ERROR_LEN = 1000;
const NETWORK_MAX_POST_DATA = 2 * 1024 * 1024;
const NETWORK_MAX_RESOURCE_BUFFER = 4 * 1024 * 1024;
const NETWORK_MAX_TOTAL_BUFFER = 32 * 1024 * 1024;
const BRIDGE_TIMEOUT_MS = 5000;

function envBool(key, def) {
  const raw = String(process.env[key] ?? "").trim().toLowerCase();
  if (["1", "true", "yes", "on"].includes(raw)) return true;
  if (["0", "false", "no", "off"].includes(raw)) return false;
  return def;
}
function envInt(key, def) {
  const n = Number(process.env[key]);
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : def;
}
function parseHosts(raw) {
  try {
    const v = JSON.parse(raw || "[]");
    if (Array.isArray(v)) return v.map(x => String(x).trim()).filter(Boolean);
  } catch { /* ignore */ }
  return [];
}

let browser = null;
let context = null;
let page = null;
let cdp = null;

// ---- policy + capture configuration (updated from env, request payload and bridge responses) ----

const localPolicy = {
  allowPrivate: envBool("COBBLE_BROWSER_ALLOW_PRIVATE", false),
  allowedHosts: parseHosts(process.env.COBBLE_BROWSER_ALLOWED_HOSTS || "[]"),
};
const bridgeConfig = {
  url: String(process.env.COBBLE_BROWSER_BRIDGE_URL || "").trim(),
  token: String(process.env.COBBLE_BROWSER_BRIDGE_TOKEN || "").trim(),
};
const captureConfig = {
  enabled: envBool("COBBLE_BROWSER_CAPTURE_ENABLED", false),
  maxBodyBytes: Math.min(envInt("COBBLE_BROWSER_CAPTURE_MAX_BODY", 262144), MAX_CAPTURE_BODY),
};

function applyConfig(req) {
  if (!req || typeof req !== "object") return;
  const eg = req.egress;
  if (eg && typeof eg === "object") {
    if (typeof eg.allow_private === "boolean") localPolicy.allowPrivate = eg.allow_private;
    if (Array.isArray(eg.allowed_hosts)) localPolicy.allowedHosts = eg.allowed_hosts.map(x => String(x).trim()).filter(Boolean);
  }
  const cap = req.capture;
  if (cap && typeof cap === "object") {
    if (typeof cap.enabled === "boolean") captureConfig.enabled = cap.enabled;
    const n = Number(cap.max_body_bytes);
    if (Number.isFinite(n) && n > 0) captureConfig.maxBodyBytes = Math.min(Math.max(1024, Math.floor(n)), MAX_CAPTURE_BODY);
  }
}
function updateCaptureFromBridge(cap) {
  if (!cap || typeof cap !== "object") return;
  if (typeof cap.enabled === "boolean") captureConfig.enabled = cap.enabled;
  const n = Number(cap.max_body_bytes);
  if (Number.isFinite(n) && n > 0) captureConfig.maxBodyBytes = Math.min(Math.max(1024, Math.floor(n)), MAX_CAPTURE_BODY);
}

// ---- local egress fallback (used only when no core bridge is configured; the
// core bridge is authoritative and always present when the core spawns us) ----

function hostListed(host) {
  const h = String(host || "").toLowerCase().replace(/\.$/, "");
  for (const raw of localPolicy.allowedHosts) {
    const pat = String(raw || "").trim().toLowerCase();
    if (!pat) continue;
    if (pat === h) return true;
    if (pat.startsWith("*.") && h.endsWith(pat.slice(1))) return true;
    if (pat.includes("*") && !pat.startsWith("*.")) {
      const re = new RegExp("^" + pat.split("*").map(s => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join(".*") + "$");
      if (re.test(h)) return true;
    }
  }
  return false;
}
function allowsLocal(host) { return localPolicy.allowPrivate || hostListed(host); }
function isMetadataHost(host) {
  return ["metadata", "metadata.google.internal", "instance-data", "metadata.azure.com", "instance-data.ec2.internal"].includes(host);
}
function isMetadataIP(ip) {
  return ["169.254.169.254", "100.100.100.200", "169.254.170.2"].includes(ip);
}
function ipv4Octets(ip) {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(ip);
  if (!m) return null;
  const nums = m.slice(1).map(Number);
  if (nums.some(n => n < 0 || n > 255)) return null;
  return nums;
}
function isPrivateIPv4(ip) {
  const o = ipv4Octets(ip);
  if (!o) return false;
  const [a, b] = o;
  if (a === 0 || a === 10 || a === 127) return true;
  if (a === 100 && b >= 64 && b <= 127) return true;
  if (a === 169 && b === 254) return true;
  if (a === 172 && b >= 16 && b <= 31) return true;
  if (a === 192 && b === 168) return true;
  if (a >= 224) return true;
  return false;
}
function isPrivateIP(ip) {
  const h = String(ip || "").toLowerCase().replace(/^\[|\]$/g, "");
  if (isMetadataIP(h)) return true;
  if (net.isIPv4(h)) return isPrivateIPv4(h);
  if (net.isIPv6(h)) {
    if (h === "::" || h === "::1") return true;
    if (h.startsWith("fc") || h.startsWith("fd")) return true;
    if (h.startsWith("fe8") || h.startsWith("fe9") || h.startsWith("fea") || h.startsWith("feb")) return true;
    if (h.startsWith("ff")) return true;
    const mapped = /^::ffff:(\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3})$/.exec(h);
    if (mapped) return isPrivateIPv4(mapped[1]);
    return false;
  }
  return false;
}
async function localEgressCheck(u) {
  if (u.protocol !== "http:" && u.protocol !== "https:") return { allowed: false, reason: `unsupported URL scheme "${u.protocol.replace(/:$/, "")}" (only http/https)` };
  if (u.username || u.password) return { allowed: false, reason: "URL credentials are not allowed" };
  const host = String(u.hostname || "").toLowerCase().replace(/\.$/, "");
  if (!host) return { allowed: false, reason: "URL has no host" };
  if (isMetadataHost(host)) return { allowed: false, reason: `blocked metadata host "${host}"` };
  const local = allowsLocal(host);
  if (net.isIP(host)) {
    if (isMetadataIP(host)) return { allowed: false, reason: `blocked metadata host/address ${host}` };
    if (isPrivateIP(host) && !local) return { allowed: false, reason: `blocked private/loopback address ${host} for ${host} (enable network.allow_private or add the host to network.allowed_hosts)` };
    return { allowed: true };
  }
  if (host === "localhost" || host.endsWith(".localhost")) {
    return local ? { allowed: true } : { allowed: false, reason: `blocked host "${host}" (enable network.allow_private or add the host to network.allowed_hosts)` };
  }
  let ips;
  try { ips = await dns.promises.lookup(host, { all: true, verbatim: true }); }
  catch (err) { return { allowed: false, reason: `cannot resolve host "${host}": ${err && err.message ? err.message : err}` }; }
  if (!ips || ips.length === 0) return { allowed: false, reason: `host ${host} resolved to no addresses` };
  for (const entry of ips) {
    const ip = entry && entry.address ? entry.address : "";
    if (isMetadataIP(ip)) return { allowed: false, reason: `blocked metadata host/address ${ip}` };
    if (isPrivateIP(ip) && !local) return { allowed: false, reason: `blocked private/loopback address ${ip} for ${host} (enable network.allow_private or add the host to network.allowed_hosts)` };
  }
  return { allowed: true };
}

// ---- core egress bridge (loopback + per-session bearer token) ----

function bridgeEgressCheck(rawUrl) {
  return new Promise(resolve => {
    let target;
    try { target = new URL(bridgeConfig.url); } catch { resolve({ allowed: false, reason: "egress bridge URL is invalid" }); return; }
    if (!bridgeConfig.token) { resolve({ allowed: false, reason: "egress bridge token is missing" }); return; }
    const payload = JSON.stringify({ url: rawUrl });
    let done = false;
    const finish = v => { if (!done) { done = true; resolve(v); } };
    const req = http.request({
      hostname: target.hostname,
      port: target.port || 80,
      path: "/egress-check",
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Content-Length": Buffer.byteLength(payload),
        "Authorization": "Bearer " + bridgeConfig.token,
      },
      timeout: BRIDGE_TIMEOUT_MS,
    }, res => {
      let data = "";
      res.setEncoding("utf8");
      res.on("data", chunk => { if (data.length < 65536) data += chunk; });
      res.on("end", () => {
        if (res.statusCode !== 200) { finish({ allowed: false, reason: `egress policy check failed (HTTP ${res.statusCode})` }); return; }
        try {
          const j = JSON.parse(data);
          if (j && typeof j.allowed === "boolean") {
            updateCaptureFromBridge(j.capture);
            finish({ allowed: j.allowed, reason: String(j.reason || "") });
          } else {
            finish({ allowed: false, reason: "invalid egress policy check response" });
          }
        } catch {
          finish({ allowed: false, reason: "invalid egress policy check response" });
        }
      });
      res.on("error", err => finish({ allowed: false, reason: "egress policy check failed: " + (err && err.message ? err.message : err) }));
    });
    req.on("timeout", () => { req.destroy(new Error("timeout")); });
    req.on("error", err => finish({ allowed: false, reason: "egress policy check failed: " + (err && err.message ? err.message : err) }));
    req.end(payload);
  });
}
async function egressCheck(rawUrl) {
  if (bridgeConfig.url) return await bridgeEgressCheck(rawUrl);
  let u;
  try { u = new URL(rawUrl); } catch { return { allowed: false, reason: "invalid URL" }; }
  return await localEgressCheck(u);
}

// ---- capture helpers ----

function truncateText(s, max) {
  const str = String(s ?? "");
  return str.length > max ? str.slice(0, max) + "…[truncated]" : str;
}
function headerObject(headers) {
  const out = {};
  if (!headers || typeof headers !== "object") return out;
  let count = 0;
  for (const [k, v] of Object.entries(headers)) {
    if (count >= MAX_HEADER_COUNT) break;
    if (k == null || k === "") continue;
    let val;
    if (Array.isArray(v)) val = v.map(x => String(x)).join(", ");
    else val = String(v ?? "");
    out[String(k).slice(0, 256)] = truncateText(val, MAX_HEADER_VALUE);
    count++;
  }
  return out;
}
function requestBodyBuffer(request) {
  if (!request || typeof request !== "object") return Buffer.alloc(0);
  if (Array.isArray(request.postDataEntries) && request.postDataEntries.length > 0) {
    try {
      const parts = request.postDataEntries.map(e => Buffer.from(String((e && e.bytes) || ""), "base64"));
      const joined = Buffer.concat(parts);
      if (joined.length > 0) return joined;
    } catch { /* fall through to postData */ }
  }
  if (typeof request.postData === "string") return Buffer.from(request.postData, "utf8");
  return Buffer.alloc(0);
}
function responseBodyBuffer(body, base64Encoded) {
  if (typeof body !== "string" || body.length === 0) return Buffer.alloc(0);
  return base64Encoded ? Buffer.from(body, "base64") : Buffer.from(body, "utf8");
}

// Per-network-request capture state. networkId is shared across redirect hops.
const requests = new Map();
const blockedEvents = [];
let lastDocBlock = null;
let capturedCount = 0;
let blockedCount = 0;

function ensureReqState(networkId, type) {
  let st = requests.get(networkId);
  if (!st) {
    st = {
      networkId, startedAt: Date.now(), method: "GET", url: "", type: type || "",
      reqHeaders: {}, reqBody: Buffer.alloc(0), reqBytes: 0,
      status: 0, respHeaders: {}, extraHeaders: {}, respReceived: false, blocked: false,
      redirectHop: false,
    };
    requests.set(networkId, st);
  }
  return st;
}
function emitCapture(c) {
  if (!captureConfig.enabled) return;
  capturedCount++;
  const maxBody = Math.min(Math.max(1024, captureConfig.maxBodyBytes || 262144), MAX_CAPTURE_BODY);
  const limit = maxBody + 1;
  let reqBody = c.reqBody && c.reqBody.length ? c.reqBody : Buffer.alloc(0);
  let respBody = c.respBody && c.respBody.length ? c.respBody : Buffer.alloc(0);
  const reqFull = Number.isFinite(c.reqBytes) ? Math.max(0, Math.floor(c.reqBytes)) : reqBody.length;
  const respFull = Number.isFinite(c.respBytes) ? Math.max(0, Math.floor(c.respBytes)) : respBody.length;
  if (reqBody.length > limit) reqBody = reqBody.subarray(0, limit);
  if (respBody.length > limit) respBody = respBody.subarray(0, limit);
  writeLine({
    id: 0, ok: true, event: "traffic",
    capture: {
      method: String(c.method || "GET").toUpperCase(),
      url: truncateText(c.url || "", MAX_URL_LEN),
      status: Number.isFinite(c.status) ? Math.floor(c.status) : 0,
      req_headers: c.reqHeaders || {},
      resp_headers: c.respHeaders || {},
      req_bytes: Math.max(reqFull, reqBody.length),
      resp_bytes: Math.max(respFull, respBody.length),
      duration_ms: Math.max(0, Math.floor(c.durationMs || 0)),
      error: truncateText(c.error || "", MAX_ERROR_LEN),
      blocked: Boolean(c.blocked),
      req_body_b64: reqBody.length ? reqBody.toString("base64") : "",
      resp_body_b64: respBody.length ? respBody.toString("base64") : "",
    },
  });
}
function recordBlocked(st, url, method, reason, resourceType) {
  if (st && st.blocked) return;
  if (st) { st.blocked = true; st.url = url || st.url; st.method = method || st.method; }
  blockedCount++;
  const entry = { url: String(url || ""), reason: String(reason || ""), at: Date.now() };
  blockedEvents.push(entry);
  if (blockedEvents.length > 64) blockedEvents.shift();
  if (resourceType === "Document") lastDocBlock = entry;
  if (!captureConfig.enabled) return;
  emitCapture({
    method, url, status: 403,
    reqHeaders: st ? st.reqHeaders : {},
    respHeaders: {},
    reqBody: Buffer.alloc(0), respBody: Buffer.alloc(0),
    reqBytes: 0, respBytes: 0,
    durationMs: st ? Date.now() - st.startedAt : 0,
    error: reason, blocked: true,
  });
}
function withTimeout(promise, ms) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("timeout")), ms);
    promise.then(v => { clearTimeout(timer); resolve(v); }, e => { clearTimeout(timer); reject(e); });
  });
}

// ---- CDP observers ----

async function handleLoadingFinished(params) {
  const st = requests.get(params.requestId);
  if (!st) return;
  requests.delete(params.requestId);
  if (st.blocked) return;
  if (!st.respReceived) return;
  let respBody = Buffer.alloc(0);
  let respBytes = 0;
  let errMsg = "";
  try {
    const res = await withTimeout(cdp.send("Network.getResponseBody", { requestId: params.requestId }), 3000);
    respBody = responseBodyBuffer(res && res.body, res && res.base64Encoded);
    respBytes = respBody.length;
  } catch (err) {
    // Body evicted from the inspector cache or unavailable (e.g. decoded image):
    // keep metadata/size but no body. Never fail the page or hang the action.
    respBytes = Number(params.encodedDataLength) || 0;
    errMsg = "";
  }
  emitCapture({
    method: st.method, url: st.url, status: st.status,
    reqHeaders: st.reqHeaders, respHeaders: st.respHeaders,
    reqBody: st.reqBody, respBody,
    reqBytes: st.reqBytes, respBytes,
    durationMs: Date.now() - st.startedAt,
    error: errMsg, blocked: false,
  });
}

async function handleRequestPaused(p) {
  const req = p.request || {};
  const rawUrl = String(req.url || "");
  const networkId = p.networkId || p.requestId;
  const st = ensureReqState(networkId, p.resourceType);
  let continued = false;
  try {
    if (!/^https?:\/\//i.test(rawUrl)) {
      await cdp.send("Fetch.continueRequest", { requestId: p.requestId });
      continued = true;
      return;
    }
    st.method = String(req.method || st.method || "GET").toUpperCase();
    st.url = rawUrl;
    st.type = p.resourceType || st.type;
    // Fetch.requestPaused carries the full request headers (including Cookie).
    st.reqHeaders = headerObject(req.headers || st.reqHeaders || {});
    const rb = requestBodyBuffer(req);
    if (rb.length > 0) { st.reqBody = rb; st.reqBytes = rb.length; }
    let decision;
    try {
      decision = await egressCheck(rawUrl);
    } catch (err) {
      decision = { allowed: false, reason: "egress policy check failed: " + (err && err.message ? err.message : err) };
    }
    if (!decision || !decision.allowed) {
      const reason = "blocked by Cobble network policy: " + String((decision && decision.reason) || "blocked");
      recordBlocked(st, rawUrl, st.method, reason, p.resourceType);
      try {
        await cdp.send("Fetch.failRequest", { requestId: p.requestId, errorReason: "BlockedByClient" });
      } catch { /* request may already be gone */ }
      return;
    }
    await cdp.send("Fetch.continueRequest", { requestId: p.requestId });
    continued = true;
  } catch (err) {
    if (continued) return;
    // Fail closed on any internal error: never let an unchecked request pass.
    const reason = "blocked by Cobble network policy: egress check internal error";
    recordBlocked(st, rawUrl, st.method, reason, p.resourceType);
    try { await cdp.send("Fetch.failRequest", { requestId: p.requestId, errorReason: "BlockedByClient" }); } catch { /* ignore */ }
  }
}

function installCDPListeners(session) {
  session.on("Network.requestWillBeSent", params => {
    try {
      const st = ensureReqState(params.requestId, params.type);
      const rq = params.request || {};
      if (params.redirectResponse) {
        const rr = params.redirectResponse || {};
        // A redirect response never fires responseReceived/loadingFinished; it
        // arrives here as redirectResponse on the next hop with the same id.
        const headers = Object.assign({}, rr.headers || {}, st.extraHeaders || {});
        emitCapture({
          method: st.method || "GET", url: rr.url || st.url, status: Number(rr.status) || 0,
          reqHeaders: st.reqHeaders || {}, respHeaders: headers,
          reqBody: st.reqBody || Buffer.alloc(0), respBody: Buffer.alloc(0),
          reqBytes: st.reqBytes || 0, respBytes: 0,
          durationMs: Date.now() - st.startedAt, error: st.error || "", blocked: false,
        });
        st.method = String(rq.method || "GET").toUpperCase();
        st.url = String(rq.url || "");
        st.reqHeaders = {};
        st.reqBody = Buffer.alloc(0);
        st.reqBytes = 0;
        st.startedAt = Date.now();
        st.status = 0;
        st.respHeaders = {};
        st.extraHeaders = {};
        st.respReceived = false;
        st.blocked = false;
        st.redirectHop = true;
        return;
      }
      if (rq) {
        st.method = String(rq.method || st.method || "GET").toUpperCase();
        st.url = String(rq.url || st.url);
        st.type = params.type || st.type;
        if (!st.reqHeaders || Object.keys(st.reqHeaders).length === 0) st.reqHeaders = headerObject(rq.headers || {});
        if (!st.reqBody || st.reqBody.length === 0) {
          const rb = requestBodyBuffer(rq);
          if (rb.length > 0) { st.reqBody = rb; st.reqBytes = rb.length; }
        }
      }
    } catch { /* never break the page */ }
  });
  session.on("Network.responseReceivedExtraInfo", params => {
    try {
      const st = requests.get(params.requestId);
      if (!st) return;
      st.extraHeaders = Object.assign({}, st.extraHeaders || {}, params.headers || {});
      if (!st.status) st.status = Number(params.statusCode) || 0;
      st.respHeaders = Object.assign({}, st.respHeaders || {}, params.headers || {});
    } catch { /* ignore */ }
  });
  session.on("Network.responseReceived", params => {
    try {
      const st = requests.get(params.requestId);
      if (!st) return;
      const r = params.response || {};
      st.status = Number(r.status) || st.status;
      st.responseUrl = r.url || st.url;
      st.respHeaders = Object.assign({}, r.headers || {}, st.extraHeaders || {});
      st.respReceived = true;
    } catch { /* ignore */ }
  });
  session.on("Network.loadingFinished", params => {
    handleLoadingFinished(params).catch(() => { /* bounded capture must never crash */ });
  });
  session.on("Network.loadingFailed", params => {
    try {
      const st = requests.get(params.requestId);
      if (!st) return;
      requests.delete(params.requestId);
      if (st.blocked) return;
      const errText = String(params.errorText || "request failed");
      emitCapture({
        method: st.method, url: st.url, status: st.status || 0,
        reqHeaders: st.reqHeaders, respHeaders: st.respHeaders || {},
        reqBody: st.reqBody || Buffer.alloc(0), respBody: Buffer.alloc(0),
        reqBytes: st.reqBytes || 0, respBytes: 0,
        durationMs: Date.now() - st.startedAt, error: errText, blocked: false,
      });
    } catch { /* ignore */ }
  });
  session.on("Fetch.requestPaused", params => {
    handleRequestPaused(params).catch(() => { /* handled inside; never unhandled */ });
  });
}

async function attachCDP(p) {
  const session = await context.newCDPSession(p);
  await session.send("Network.enable", {
    maxPostDataSize: NETWORK_MAX_POST_DATA,
    maxResourceBufferSize: NETWORK_MAX_RESOURCE_BUFFER,
    maxTotalBufferSize: NETWORK_MAX_TOTAL_BUFFER,
  });
  installCDPListeners(session);
  // Intercept every request at the Request stage. Non-http(s) URLs are
  // continued immediately; HTTP(S) requests are decided by the core bridge
  // before any connection is attempted.
  await session.send("Fetch.enable", { patterns: [{ urlPattern: "*", requestStage: "Request" }] });
  return session;
}

// ---- browser lifecycle ----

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
  // Do not expose the helper's bridge token to the Chromium child process.
  const browserEnv = { ...process.env };
  delete browserEnv.COBBLE_BROWSER_BRIDGE_TOKEN;
  delete browserEnv.COBBLE_BROWSER_BRIDGE_URL;
  const launch = {
    headless: process.env.COBBLE_BROWSER_HEADLESS !== "0",
    args: ["--no-sandbox", "--disable-dev-shm-usage"],
    env: browserEnv,
  };
  if (process.env.COBBLE_BROWSER_EXECUTABLE) launch.executablePath = process.env.COBBLE_BROWSER_EXECUTABLE;
  const proxy = proxyConfig();
  if (proxy) {
    // Legacy compatibility: Playwright adds Chromium's <-loopback> bypass rule
    // automatically when no loopback host is listed in proxy.bypass, so localhost
    // targets also go through the core proxy. CDP egress/capture no longer depends
    // on this flag; managed host proxy policy may override it.
    launch.proxy = proxy;
  }
  browser = await chromium.launch(launch);
  context = await browser.newContext({
    ignoreHTTPSErrors: process.env.COBBLE_BROWSER_IGNORE_HTTPS === "1",
    viewport: { width: 1280, height: 800 },
  });
  page = await context.newPage();
  cdp = await attachCDP(page);
}

async function ensurePage() {
  await ensureBrowser();
  if (!page || page.isClosed()) {
    page = await context.newPage();
    cdp = await attachCDP(page);
  }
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
  applyConfig(req);
  const action = req.action;
  if (action === "close") {
    return { closed: true, url: page ? page.url() : "" };
  }
  let p = await ensurePage();
  const timeout = Math.max(1000, Math.min(Number(req.timeout_ms) || 15000, 60000));
  switch (action) {
    case "open":
    case "navigate": {
      if (!req.url || !/^https?:\/\//i.test(req.url)) throw new Error("browser open requires an http(s) url");
      // A previous CDP-blocked navigation can leave the page on Chromium's
      // chrome-error page; replace it so the next navigation is not interrupted.
      if (p.url().startsWith("chrome-error://")) {
        try { await p.close(); } catch { /* ignore */ }
        requests.clear();
        page = await context.newPage();
        cdp = await attachCDP(page);
        p = page;
      }
      lastDocBlock = null;
      try {
        const resp = await p.goto(req.url, { waitUntil: "domcontentloaded", timeout });
        return { url: p.url(), title: await p.title().catch(() => ""), status: resp ? resp.status() : 0 };
      } catch (err) {
        if (lastDocBlock && Date.now() - lastDocBlock.at < 10000) {
          const reason = lastDocBlock.reason;
          // Drop the error page so later actions start from a clean page.
          try { if (!p.isClosed()) await p.close(); } catch { /* ignore */ }
          requests.clear();
          try {
            page = await context.newPage();
            cdp = await attachCDP(page);
          } catch { /* keep the old page reference if recreation fails */ }
          throw new Error(reason);
        }
        const msg = String(err && err.message ? err.message : err);
        if (/interrupted by another navigation|chrome-error/i.test(msg) && !/ERR_BLOCKED_BY_CLIENT/.test(msg)) {
          // Retry once after an error-page transition has settled.
          await new Promise(r => setTimeout(r, 250));
          try {
            const resp = await p.goto(req.url, { waitUntil: "domcontentloaded", timeout });
            return { url: p.url(), title: await p.title().catch(() => ""), status: resp ? resp.status() : 0 };
          } catch (err2) {
            if (lastDocBlock && Date.now() - lastDocBlock.at < 10000) throw new Error(lastDocBlock.reason);
            throw err2;
          }
        }
        throw err;
      }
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
      writeLine({ id: 0, ok: false, error: "invalid request JSON" });
      continue;
    }
    try {
      const result = await handle(req);
      writeLine({ id: req.id, ok: true, result });
      if (req.action === "close") {
        try { if (browser) await browser.close(); } catch { /* ignore */ }
        process.exit(0);
      }
    } catch (err) {
      writeLine({ id: req.id, ok: false, error: String(err && err.message ? err.message : err) });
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

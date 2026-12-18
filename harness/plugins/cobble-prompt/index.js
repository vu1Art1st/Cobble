import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { isAbsolute } from "node:path";

export const name = "cobble-prompt";
export const inject = ["systemPrompt"];

const SECTION_ORDER = -900;
const CONTEXT_ORDER = 1000;

export function apply(ctx, config = {}) {
  if (typeof config.statePath !== "string" || !isAbsolute(config.statePath)) {
    throw new Error("cobble-prompt: statePath must be an absolute path");
  }
  const statePath = config.statePath;
  ctx.systemPrompt.section({
    name: "cobble:stable-prefix",
    order: SECTION_ORDER,
    interpolate: false,
    text: () => requireState(statePath).stablePrefixText,
  });
  ctx.systemPrompt.context({
    name: "cobble:dynamic-context",
    order: CONTEXT_ORDER,
    interpolate: false,
    required: true,
    text: () => requireState(statePath).dynamicContext,
  });
}

function requireState(path) {
  let loaded;
  try {
    loaded = JSON.parse(readFileSync(path, "utf8"));
  } catch {
    throw new Error("cobble-prompt: prompt state could not be read");
  }
  return validateState(loaded);
}

function validateState(value) {
  if (value === null || typeof value !== "object" || Array.isArray(value)) {
    throw new Error("cobble-prompt: prompt state must be an object");
  }
  if (value.schema_version !== "1.0") {
    throw new Error("cobble-prompt: unsupported prompt state schema");
  }
  const role = requireString(value.role, "role", 64);
  const promptVersionId = requireString(value.prompt_version_id, "prompt_version_id", 160);
  const stablePrefixText = requireString(value.stable_prefix_text, "stable_prefix_text", 100000);
  const stablePrefixTextSha256 = requireHash(
    value.stable_prefix_text_sha256,
    "stable_prefix_text_sha256",
  );
  const stablePrefixSha256 = requireHash(value.stable_prefix_sha256, "stable_prefix_sha256");
  const dynamicContext = requireString(value.dynamic_context, "dynamic_context", 100000);
  const dynamicContextSha256 = requireHash(
    value.dynamic_context_sha256,
    "dynamic_context_sha256",
  );
  if (sha256(stablePrefixText) !== stablePrefixTextSha256) {
    throw new Error("cobble-prompt: stable prefix text hash mismatch");
  }
  if (sha256(canonicalJson(value.stable_prefix_material)) !== stablePrefixSha256) {
    throw new Error("cobble-prompt: stable prefix material hash mismatch");
  }
  if (sha256(dynamicContext) !== dynamicContextSha256) {
    throw new Error("cobble-prompt: dynamic context hash mismatch");
  }
  return {
    role,
    promptVersionId,
    stablePrefixText,
    stablePrefixSha256,
    dynamicContext,
    dynamicContextSha256,
  };
}

function requireString(value, field, maxLength) {
  if (typeof value !== "string" || value.length === 0 || value.length > maxLength) {
    throw new Error(`cobble-prompt: invalid ${field}`);
  }
  return value;
}

function requireHash(value, field) {
  if (typeof value !== "string" || !/^[0-9a-f]{64}$/.test(value)) {
    throw new Error(`cobble-prompt: invalid ${field}`);
  }
  return value;
}

function canonicalJson(value) {
  if (value === null || typeof value !== "object") {
    return JSON.stringify(value);
  }
  if (Array.isArray(value)) {
    return `[${value.map((item) => canonicalJson(item)).join(",")}]`;
  }
  const entries = Object.keys(value)
    .sort()
    .map((key) => `${JSON.stringify(key)}:${canonicalJson(value[key])}`);
  return `{${entries.join(",")}}`;
}

function sha256(value) {
  return createHash("sha256").update(value, "utf8").digest("hex");
}

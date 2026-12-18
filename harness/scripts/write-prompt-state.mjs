import { createHash } from "node:crypto";
import { mkdirSync, writeFileSync } from "node:fs";
import path from "node:path";

const outputPath = process.argv[2];
if (!outputPath) {
  throw new Error("usage: write-prompt-state.mjs <absolute-output-path>");
}

const stablePrefixText = [
  "<system_policy>",
  "COBBLE_STABLE_PREFIX_MARKER",
  "CairnRE local CTF policy only.",
  "</system_policy>",
].join("\n");
const dynamicContext = [
  "<dynamic_context>",
  "<untrusted_data>COBBLE_DYNAMIC_CONTEXT_MARKER</untrusted_data>",
  "</dynamic_context>",
].join("\n");
const stablePrefixMaterial = {
  role: "planner",
  schema_version: "1.0",
  system_policy: "COBBLE_STABLE_PREFIX_MARKER",
};

const state = {
  schema_version: "1.0",
  role: "planner",
  prompt_version_id: "planner@1.0.0",
  plan_id: "ctxplan_prompt_plugin_smoke",
  plan_sha256: sha256("prompt-plugin-smoke-plan"),
  stable_prefix_material: stablePrefixMaterial,
  stable_prefix_sha256: sha256(canonicalJson(stablePrefixMaterial)),
  stable_prefix_text: stablePrefixText,
  stable_prefix_text_sha256: sha256(stablePrefixText),
  dynamic_context: dynamicContext,
  dynamic_context_sha256: sha256(dynamicContext),
  estimated_tokens: 32,
  input_budget_tokens: 27648,
};

const absolutePath = path.resolve(outputPath);
mkdirSync(path.dirname(absolutePath), { recursive: true });
writeFileSync(absolutePath, JSON.stringify(state), "utf8");
process.stdout.write(`${absolutePath}\n`);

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

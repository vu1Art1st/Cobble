import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import test from "node:test";

import { apply, inject, name } from "./index.js";

test("registers one stable PromptSection and one required PromptContext", () => {
  const directory = mkdtempSync(path.join(tmpdir(), "cobble-prompt-"));
  const statePath = path.join(directory, "state.json");
  try {
    writeState(statePath);
    const registrations = { section: null, context: null };
    const ctx = {
      systemPrompt: {
        section(value) {
          registrations.section = value;
          return () => {};
        },
        context(value) {
          registrations.context = value;
          return () => {};
        },
      },
    };

    apply(ctx, { statePath });

    assert.equal(name, "cobble-prompt");
    assert.deepEqual(inject, ["systemPrompt"]);
    assert.equal(registrations.section.name, "cobble:stable-prefix");
    assert.equal(registrations.section.interpolate, false);
    assert.match(registrations.section.text(), /COBBLE_STABLE_PREFIX_MARKER/);
    assert.equal(registrations.context.name, "cobble:dynamic-context");
    assert.equal(registrations.context.required, true);
    assert.match(registrations.context.text(), /COBBLE_DYNAMIC_CONTEXT_MARKER/);
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
});

test("fails closed when dynamic context is modified after publication", () => {
  const directory = mkdtempSync(path.join(tmpdir(), "cobble-prompt-"));
  const statePath = path.join(directory, "state.json");
  try {
    writeState(statePath);
    const registrations = captureRegistrations();
    apply(registrations.ctx, { statePath });
    const loaded = JSON.parse(readFileSync(statePath, "utf8"));
    loaded.dynamic_context = "<untrusted_data>tampered</untrusted_data>";
    writeFileSync(statePath, JSON.stringify(loaded), "utf8");

    assert.throws(
      () => registrations.registrations.context.text(),
      /dynamic context hash mismatch/,
    );
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
});

function captureRegistrations() {
  const registrations = {};
  const ctx = {
    systemPrompt: {
      section(value) {
        registrations.section = value;
        return () => {};
      },
      context(value) {
        registrations.context = value;
        return () => {};
      },
    },
  };
  return {
    ctx,
    registrations,
  };
}

function writeState(statePath) {
  const stablePrefix = "<system_policy>COBBLE_STABLE_PREFIX_MARKER</system_policy>";
  const dynamicContext =
    "<dynamic_context><untrusted_data>COBBLE_DYNAMIC_CONTEXT_MARKER</untrusted_data></dynamic_context>";
  const material = { role: "planner", schema_version: "1.0" };
  const state = {
    schema_version: "1.0",
    role: "planner",
    prompt_version_id: "planner@1.0.0",
    stable_prefix_material: material,
    stable_prefix_sha256: sha256(canonicalJson(material)),
    stable_prefix_text: stablePrefix,
    stable_prefix_text_sha256: sha256(stablePrefix),
    dynamic_context: dynamicContext,
    dynamic_context_sha256: sha256(dynamicContext),
  };
  writeFileSync(statePath, JSON.stringify(state), "utf8");
}

function canonicalJson(value) {
  if (value === null || typeof value !== "object") {
    return JSON.stringify(value);
  }
  if (Array.isArray(value)) {
    return `[${value.map((item) => canonicalJson(item)).join(",")}]`;
  }
  return `{${Object.keys(value)
    .sort()
    .map((key) => `${JSON.stringify(key)}:${canonicalJson(value[key])}`)
    .join(",")}}`;
}

function sha256(value) {
  return createHash("sha256").update(value, "utf8").digest("hex");
}

import { describe, expect, it } from "vitest";
import {
  buildArgumentsFromSchema,
  initialArgumentValues,
  parseJsonSchema,
} from "./json-schema";

describe("JSON Schema to argument table", () => {
  it("parses scalars, enums, arrays and nested objects with required/default/description", () => {
    const parsed = parseJsonSchema({
      type: "object",
      required: ["target"],
      properties: {
        target: { type: "string", description: "Host to scan" },
        retries: { type: "integer", default: 3 },
        dryRun: { type: "boolean" },
        mode: { type: "string", enum: ["fast", "deep"] },
        ports: { type: "array", items: { type: "integer" } },
        options: {
          type: "object",
          required: ["threads"],
          properties: { threads: { type: "number", description: "Worker count" } },
        },
      },
    });
    expect(parsed.ok).toBe(true);
    if (!parsed.ok) return;
    expect(parsed.fields.map(field => field.path)).toEqual([
      "target",
      "retries",
      "dryRun",
      "mode",
      "ports",
      "options.threads",
    ]);
    expect(parsed.fields.find(field => field.path === "retries")).toMatchObject({ type: "integer", hasDefault: true, defaultValue: 3 });
    expect(parsed.fields.find(field => field.path === "mode")).toMatchObject({ type: "enum", enumValues: ["fast", "deep"] });
    expect(parsed.fields.find(field => field.path === "options.threads")).toMatchObject({ required: true, type: "number" });
  });

  it("converts table values back to typed JSON and fills defaults", () => {
    const parsed = parseJsonSchema({
      type: "object",
      required: ["target", "options"],
      properties: {
        target: { type: "string" },
        retries: { type: "integer", default: 3 },
        dryRun: { type: "boolean" },
        mode: { type: "string", enum: ["fast", "deep"] },
        ports: { type: "array", items: { type: "integer" } },
        options: {
          type: "object",
          properties: { threads: { type: "number" } },
        },
      },
    });
    expect(parsed.ok).toBe(true);
    if (!parsed.ok) return;
    const values = {
      ...initialArgumentValues(parsed.fields),
      target: "127.0.0.1",
      dryRun: "true",
      mode: "deep",
      ports: "[22, 80]",
      "options.threads": "4",
    };
    const built = buildArgumentsFromSchema(parsed.fields, values);
    expect(built).toEqual({
      ok: true,
      value: {
        target: "127.0.0.1",
        retries: 3,
        dryRun: true,
        mode: "deep",
        ports: [22, 80],
        options: { threads: 4 },
      },
    });
  });

  it("reports missing required values and invalid typed values instead of sending them", () => {
    const parsed = parseJsonSchema({
      type: "object",
      required: ["target", "mode"],
      properties: {
        target: { type: "string" },
        retries: { type: "integer" },
        mode: { type: "string", enum: ["fast"] },
        ports: { type: "array", items: { type: "integer" } },
      },
    });
    expect(parsed.ok).toBe(true);
    if (!parsed.ok) return;
    const built = buildArgumentsFromSchema(parsed.fields, {
      retries: "1.5",
      mode: "slow",
      ports: '[22, "bad"]',
    });
    expect(built.ok).toBe(false);
    if (built.ok) return;
    expect(built.errors).toEqual(
      expect.arrayContaining([
        { field: "target", code: "required", type: "string" },
        { field: "retries", code: "invalid", type: "integer" },
        { field: "mode", code: "invalid_enum", type: "enum" },
        { field: "ports", code: "invalid", type: "array" },
      ]),
    );
  });

  it("reports invalid or unsupported schemas without guessing", () => {
    expect(parseJsonSchema(undefined)).toEqual({ ok: false, error: { code: "missing" } });
    expect(parseJsonSchema([])).toEqual({ ok: false, error: { code: "not_object" } });
    expect(parseJsonSchema({ type: "string" })).toEqual({ ok: false, error: { code: "root_type" } });
    expect(parseJsonSchema({ type: "object", properties: [] })).toEqual({ ok: false, error: { code: "properties" } });
    expect(parseJsonSchema({ type: "object", required: [1] })).toEqual({ ok: false, error: { code: "required" } });
    expect(parseJsonSchema({ type: "object", properties: { x: { type: "null" } } })).toEqual({
      ok: false,
      error: { code: "type", name: "x" },
    });
    expect(parseJsonSchema({ type: "object", properties: { x: { type: "string", enum: [] } } })).toEqual({
      ok: false,
      error: { code: "enum", name: "x" },
    });
    expect(parseJsonSchema({ type: "object", properties: { x: { type: "array", items: { type: "object" } } } })).toEqual({
      ok: false,
      error: { code: "items", name: "x" },
    });
  });
});

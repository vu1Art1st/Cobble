/**
 * Program-internal JSON Schema -> argument table conversion.
 *
 * Only the shapes the workbench actually declares are supported: an object root
 * with scalar properties, enums, primitive arrays and nested objects flattened
 * to dot paths. Anything else is reported as unsupported rather than guessed;
 * the caller then keeps the raw JSON editor.
 */
export type SchemaScalarType = "string" | "number" | "integer" | "boolean" | "enum" | "array";
export type SchemaPrimitiveType = "string" | "number" | "integer" | "boolean";

export interface SchemaArgumentField {
  path: string;
  type: SchemaScalarType;
  required: boolean;
  description: string;
  hasDefault: boolean;
  defaultValue?: unknown;
  enumValues?: unknown[];
  itemsType?: SchemaPrimitiveType;
}

export type SchemaParseErrorCode =
  | "missing"
  | "not_object"
  | "root_type"
  | "properties"
  | "required"
  | "property"
  | "type"
  | "enum"
  | "items"
  | "nested";

export interface SchemaParseError {
  code: SchemaParseErrorCode;
  name?: string;
}

export type SchemaParseResult =
  | { ok: true; fields: SchemaArgumentField[] }
  | { ok: false; error: SchemaParseError };

export type ArgumentValue = string | number | boolean | null | undefined | unknown[];
export type ArgumentValues = Record<string, ArgumentValue>;

export type ArgumentBuildErrorCode = "required" | "invalid" | "invalid_enum" | "invalid_array";

export interface ArgumentBuildError {
  field: string;
  code: ArgumentBuildErrorCode;
  type: SchemaScalarType;
}

export type ArgumentBuildResult =
  | { ok: true; value: Record<string, unknown> }
  | { ok: false; errors: ArgumentBuildError[] };

const PRIMITIVE_TYPES = new Set<string>(["string", "number", "integer", "boolean"]);

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function parseProperties(
  properties: Record<string, unknown>,
  requiredNames: Set<string>,
  prefix: string,
  fields: SchemaArgumentField[],
): SchemaParseError | null {
  for (const [name, raw] of Object.entries(properties)) {
    const path = prefix ? `${prefix}.${name}` : name;
    if (!isObject(raw)) return { code: "property", name: path };
    const description = typeof raw.description === "string" ? raw.description : "";
    const required = requiredNames.has(name);
    const hasDefault = Object.prototype.hasOwnProperty.call(raw, "default");
    const defaultValue = hasDefault ? raw.default : undefined;
    if (Object.prototype.hasOwnProperty.call(raw, "enum")) {
      if (!Array.isArray(raw.enum) || raw.enum.length === 0) return { code: "enum", name: path };
      const values = raw.enum;
      if (!values.every(item => typeof item === "string" || typeof item === "number" || typeof item === "boolean")) {
        return { code: "enum", name: path };
      }
      fields.push({
        path,
        type: "enum",
        required,
        description,
        hasDefault,
        ...(hasDefault ? { defaultValue } : {}),
        enumValues: [...values],
      });
      continue;
    }
    const type = raw.type;
    if (type === "object" || isObject(raw.properties)) {
      if (!isObject(raw.properties)) return { code: "nested", name: path };
      const nestedRequired = raw.required === undefined ? [] : raw.required;
      if (!Array.isArray(nestedRequired) || !nestedRequired.every(item => typeof item === "string")) {
        return { code: "required", name: path };
      }
      const error = parseProperties(raw.properties, new Set(nestedRequired), path, fields);
      if (error) return error;
      continue;
    }
    if (type === "array") {
      if (!isObject(raw.items) || typeof raw.items.type !== "string" || !PRIMITIVE_TYPES.has(raw.items.type)) {
        return { code: "items", name: path };
      }
      fields.push({
        path,
        type: "array",
        required,
        description,
        hasDefault,
        ...(hasDefault ? { defaultValue } : {}),
        itemsType: raw.items.type as SchemaPrimitiveType,
      });
      continue;
    }
    if (typeof type !== "string" || !PRIMITIVE_TYPES.has(type)) return { code: "type", name: path };
    fields.push({
      path,
      type: type as SchemaPrimitiveType,
      required,
      description,
      hasDefault,
      ...(hasDefault ? { defaultValue } : {}),
    });
  }
  return null;
}

export function parseJsonSchema(schema: unknown): SchemaParseResult {
  if (schema === undefined || schema === null) return { ok: false, error: { code: "missing" } };
  if (!isObject(schema)) return { ok: false, error: { code: "not_object" } };
  if (schema.type !== "object") return { ok: false, error: { code: "root_type" } };
  const properties = schema.properties === undefined ? {} : schema.properties;
  if (!isObject(properties)) return { ok: false, error: { code: "properties" } };
  const required = schema.required === undefined ? [] : schema.required;
  if (!Array.isArray(required) || !required.every(item => typeof item === "string")) {
    return { ok: false, error: { code: "required" } };
  }
  const fields: SchemaArgumentField[] = [];
  const error = parseProperties(properties, new Set(required), "", fields);
  if (error) return { ok: false, error };
  return { ok: true, fields };
}

function isBlank(value: ArgumentValue): boolean {
  return value === undefined || value === null || value === "";
}

function convertPrimitive(value: ArgumentValue, type: SchemaPrimitiveType): { ok: true; value: unknown } | { ok: false } {
  if (type === "boolean") {
    if (typeof value === "boolean") return { ok: true, value };
    if (value === "true") return { ok: true, value: true };
    if (value === "false") return { ok: true, value: false };
    return { ok: false };
  }
  if (type === "number" || type === "integer") {
    if (typeof value !== "number" && typeof value !== "string") return { ok: false };
    if (typeof value === "string" && value.trim() === "") return { ok: false };
    const parsed = typeof value === "number" ? value : Number(value);
    if (!Number.isFinite(parsed)) return { ok: false };
    if (type === "integer" && !Number.isInteger(parsed)) return { ok: false };
    return { ok: true, value: parsed };
  }
  if (typeof value === "string") return { ok: true, value };
  if (typeof value === "number" || typeof value === "boolean") return { ok: true, value: String(value) };
  return { ok: false };
}

function setPath(target: Record<string, unknown>, path: string, value: unknown): void {
  const parts = path.split(".");
  let cursor = target;
  for (const part of parts.slice(0, -1)) {
    const next = cursor[part];
    if (!isObject(next)) {
      cursor[part] = {};
    }
    cursor = cursor[part] as Record<string, unknown>;
  }
  cursor[parts[parts.length - 1]] = value;
}

/**
 * Convert table values back into the JSON object sent to the tool. Empty
 * values fall back to the schema default, then are omitted unless required.
 */
export function buildArgumentsFromSchema(
  fields: SchemaArgumentField[],
  values: ArgumentValues,
): ArgumentBuildResult {
  const result: Record<string, unknown> = {};
  const errors: ArgumentBuildError[] = [];
  for (const field of fields) {
    const raw = Object.prototype.hasOwnProperty.call(values, field.path) ? values[field.path] : undefined;
    if (isBlank(raw)) {
      if (field.hasDefault) {
        setPath(result, field.path, field.defaultValue);
        continue;
      }
      if (field.required) errors.push({ field: field.path, code: "required", type: field.type });
      continue;
    }
    if (field.type === "enum") {
      const options = field.enumValues ?? [];
      const index = options.findIndex(option => option === raw || String(option) === String(raw));
      if (index < 0) {
        errors.push({ field: field.path, code: "invalid_enum", type: field.type });
        continue;
      }
      setPath(result, field.path, options[index]);
      continue;
    }
    if (field.type === "array") {
      let items: unknown[];
      if (Array.isArray(raw)) {
        items = raw;
      } else if (typeof raw === "string") {
        const text = raw.trim();
        if (text.startsWith("[")) {
          try {
            const parsed = JSON.parse(text) as unknown;
            if (!Array.isArray(parsed)) {
              errors.push({ field: field.path, code: "invalid_array", type: field.type });
              continue;
            }
            items = parsed;
          } catch {
            errors.push({ field: field.path, code: "invalid_array", type: field.type });
            continue;
          }
        } else {
          items = text === "" ? [] : text.split(",").map(item => item.trim());
        }
      } else {
        errors.push({ field: field.path, code: "invalid_array", type: field.type });
        continue;
      }
      const converted: unknown[] = [];
      let failed = false;
      for (const item of items) {
        const next = convertPrimitive(item as ArgumentValue, field.itemsType ?? "string");
        if (!next.ok) {
          failed = true;
          break;
        }
        converted.push(next.value);
      }
      if (failed) {
        errors.push({ field: field.path, code: "invalid", type: field.type });
        continue;
      }
      setPath(result, field.path, converted);
      continue;
    }
    const converted = convertPrimitive(raw, field.type);
    if (!converted.ok) {
      errors.push({ field: field.path, code: "invalid", type: field.type });
      continue;
    }
    setPath(result, field.path, converted.value);
  }
  if (errors.length > 0) return { ok: false, errors };
  return { ok: true, value: result };
}

/** Initial table values: explicit defaults are prefilled so the JSON matches. */
export function initialArgumentValues(fields: SchemaArgumentField[]): ArgumentValues {
  const values: ArgumentValues = {};
  for (const field of fields) {
    if (!field.hasDefault) continue;
    const value = field.defaultValue;
    if (Array.isArray(value)) values[field.path] = JSON.stringify(value);
    else if (typeof value === "string" || typeof value === "number" || typeof value === "boolean") values[field.path] = value;
  }
  return values;
}

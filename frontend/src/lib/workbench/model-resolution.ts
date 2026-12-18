import { getJson, mutateJson, query, WORKBENCH_PATH } from "./http";

/** Backend 2D layered model resolution document (contract §17.4). */
export interface ModelResolutionDto {
  environment: string;
  project_id: string | null;
  task_id: string | null;
  session_id: string | null;
  agent_profile_id: string | null;
  profile_id: string;
  profile_source: string;
  effective: Record<string, unknown>;
  source: Record<string, string>;
  mapping: Record<string, string>;
  layers: Record<string, Record<string, unknown>>;
}

export interface ModelOverrideDto {
  scope_type: "task" | "session";
  scope_id: string;
  overrides: Record<string, unknown>;
  created_at: string;
  updated_at: string;
}

export interface ModelResolutionQuery {
  environment?: string;
  project_id?: string;
  task_id?: string;
  session_id?: string;
  agent_profile_id?: string;
}

export type ModelOverrideFields = Record<string, string | number | boolean | null>;

export const MODEL_OVERRIDE_NUMBER_FIELDS: readonly string[] = [
  "context_window",
  "max_tokens",
  "request_timeout_seconds",
  "idle_timeout_seconds",
  "max_retries",
  "rate_limit_per_minute",
  "rate_per_second",
];

export type ModelOverrideBuildResult =
  | { ok: true; overrides: ModelOverrideFields }
  | { ok: false; error: { field: string; code: "invalid_number" | "empty" } };

/** Turn one stored layer document into editable form strings. */
export function overrideValuesFromLayer(layer: Record<string, unknown> | undefined): Record<string, string> {
  const values: Record<string, string> = {};
  if (layer) {
    for (const [key, value] of Object.entries(layer)) {
      values[key] = value === null || value === undefined ? "" : String(value);
    }
  }
  return values;
}

/**
 * Build the partial override body from the form strings. Blank fields are
 * omitted so they keep falling back to the next layer; numbers are typed only
 * when they parse, never sent as strings that the backend would reject later.
 */
export function buildModelOverridePayload(values: Record<string, string>): ModelOverrideBuildResult {
  const overrides: ModelOverrideFields = {};
  for (const [key, raw] of Object.entries(values)) {
    const value = raw.trim();
    if (!value) continue;
    if (MODEL_OVERRIDE_NUMBER_FIELDS.includes(key)) {
      const parsed = Number(value);
      if (!Number.isFinite(parsed)) return { ok: false, error: { field: key, code: "invalid_number" } };
      overrides[key] = parsed;
    } else {
      overrides[key] = value;
    }
  }
  if (Object.keys(overrides).length === 0) return { ok: false, error: { field: "", code: "empty" } };
  return { ok: true, overrides };
}

export const getModelResolution = (
  params: ModelResolutionQuery,
  signal?: AbortSignal,
): Promise<ModelResolutionDto> =>
  getJson<ModelResolutionDto>(`${WORKBENCH_PATH}/model-resolution${query({ environment: params.environment, project_id: params.project_id, task_id: params.task_id, session_id: params.session_id, agent_profile_id: params.agent_profile_id })}`, { signal });

export const putModelOverride = (
  scope: "task" | "session",
  id: string,
  overrides: ModelOverrideFields,
  idempotencyKey?: string,
): Promise<ModelOverrideDto> =>
  mutateJson<ModelOverrideDto>(
    "PUT",
    `${WORKBENCH_PATH}/${scope === "task" ? "tasks" : "sessions"}/${id}/model-override`,
    overrides,
    { idempotencyKey },
  );

export const deleteModelOverride = (
  scope: "task" | "session",
  id: string,
  idempotencyKey?: string,
): Promise<void> =>
  mutateJson<void>(
    "DELETE",
    `${WORKBENCH_PATH}/${scope === "task" ? "tasks" : "sessions"}/${id}/model-override`,
    undefined,
    { idempotencyKey },
  );

/** The project default model is a separate layer from the global `is_default`. */
export const saveProjectDefaultModel = (
  projectId: string,
  modelProfileId: string | null,
  revision: number,
  idempotencyKey?: string,
): Promise<unknown> =>
  mutateJson(
    "PATCH",
    `${WORKBENCH_PATH}/projects/${projectId}`,
    { default_model_id: modelProfileId },
    { revision, idempotencyKey },
  );

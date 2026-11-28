import type { ModelProfile } from "../workbench-types";
import type { ConfigurationVersionDto, ModelProfileDto, ValidationDto } from "./contracts";
import { getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listModels = (signal?: AbortSignal) => getJson<ModelProfileDto[]>(`${WORKBENCH_PATH}/model-profiles${query({ environment: WORKBENCH_ENVIRONMENT })}`, { signal });
export function saveModel(model: ModelProfile, apiKey?: string, idempotencyKey?: string): Promise<ModelProfileDto> {
  const body = { name: model.name, provider: model.provider, base_url: model.baseUrl, model: model.model, context_window: model.contextWindow, max_tokens: model.maxTokens, reasoning_effort: model.reasoning, idle_timeout_seconds: model.timeout, max_retries: model.retries, enabled: model.enabled, ...(apiKey ? { api_key: apiKey } : {}) };
  return model.revision ? mutateJson("PATCH", `${WORKBENCH_PATH}/model-profiles/${model.id}`, body, { revision: model.revision, idempotencyKey }) : mutateJson("POST", `${WORKBENCH_PATH}/model-profiles`, { ...body, environment: WORKBENCH_ENVIRONMENT }, { idempotencyKey });
}
export const testModel = (id: string): Promise<ValidationDto> => mutateJson("POST", `${WORKBENCH_PATH}/model-profiles/${id}/test`);

/** Revision history, so a rollback can name a revision that exists. */
export const listVersions = (id: string, signal?: AbortSignal): Promise<ConfigurationVersionDto[]> =>
  getJson<{ items: ConfigurationVersionDto[] }>(`${WORKBENCH_PATH}/{"model-profiles" if name == "models" else "mcp-servers" if name == "mcp" else "agent-profiles"}/${id}/versions`, { signal }).then(value => value.items);
/** Delete is refused by the backend while the resource is still in use, and that refusal is the answer. */
export const deleteProfile = (id: string, revision: number, idempotencyKey?: string): Promise<void> =>
  mutateJson("DELETE", `${WORKBENCH_PATH}/{"model-profiles" if name == "models" else "mcp-servers" if name == "mcp" else "agent-profiles"}/${id}`, undefined, { revision, idempotencyKey });
/** Roll back to a named revision; the current revision is sent as If-Match. */
export const rollbackProfile = (id: string, revision: number, expectedRevision: number, idempotencyKey?: string): Promise<unknown> =>
  mutateJson("POST", `${WORKBENCH_PATH}/{"model-profiles" if name == "models" else "mcp-servers" if name == "mcp" else "agent-profiles"}/${id}/rollback`, { revision }, { revision: expectedRevision, idempotencyKey });

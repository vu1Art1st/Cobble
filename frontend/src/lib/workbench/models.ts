import type { ModelProfile } from "../workbench-types";
import type { ConfigurationVersionDto, ModelProfileDto, ValidationDto } from "./contracts";
import { getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listModels = (signal?: AbortSignal) => getJson<ModelProfileDto[]>(`${WORKBENCH_PATH}/model-profiles${query({ environment: WORKBENCH_ENVIRONMENT })}`, { signal });
export function saveModel(model: ModelProfile, apiKey?: string, idempotencyKey?: string): Promise<ModelProfileDto> {
  const body = {
    name: model.name, provider: model.provider, format: model.format, base_url: model.baseUrl, model: model.model,
    context_window: model.contextWindow, max_tokens: model.maxTokens, reasoning_effort: model.reasoning,
    thinking_type: model.thinkingType, request_timeout_seconds: model.requestTimeout,
    idle_timeout_seconds: model.timeout, max_retries: model.retries,
    rate_limit_per_minute: model.rateLimit, rate_per_second: model.ratePerSecond,
    proxy: model.proxy.trim() || null, is_default: model.isDefault, enabled: model.enabled,
    ...(apiKey ? { api_key: apiKey } : {}),
  };
  return model.revision
    ? mutateJson("PATCH", `${WORKBENCH_PATH}/model-profiles/${model.id}`, body, { revision: model.revision, idempotencyKey })
    : mutateJson("POST", `${WORKBENCH_PATH}/model-profiles`, {
      ...body, environment: WORKBENCH_ENVIRONMENT, scope: model.scope,
      ...(model.scope === "project" ? { project_id: model.projectId } : {}),
    }, { idempotencyKey });
}
export const testModel = (id: string): Promise<ValidationDto> => mutateJson("POST", `${WORKBENCH_PATH}/model-profiles/${id}/test`);
export const listProfileModels = (id: string, signal?: AbortSignal): Promise<string[]> =>
  getJson<{ items: string[] }>(`${WORKBENCH_PATH}/model-profiles/${id}/models`, { signal }).then(value => value.items);

/** Revision history, so a rollback can name a revision that exists. */
export const listVersions = (id: string, signal?: AbortSignal): Promise<ConfigurationVersionDto[]> =>
  getJson<{ items: ConfigurationVersionDto[] }>(`${WORKBENCH_PATH}/model-profiles/${id}/versions`, { signal }).then(value => value.items);
/** Delete is refused by the backend while the resource is still in use, and that refusal is the answer. */
export const deleteProfile = (id: string, revision: number, idempotencyKey?: string): Promise<void> =>
  mutateJson("DELETE", `${WORKBENCH_PATH}/model-profiles/${id}`, undefined, { revision, idempotencyKey });
/** Roll back to a named revision; the current revision is sent as If-Match. */
export const rollbackProfile = (id: string, revision: number, expectedRevision: number, idempotencyKey?: string): Promise<unknown> =>
  mutateJson("POST", `${WORKBENCH_PATH}/model-profiles/${id}/rollback`, { revision }, { revision: expectedRevision, idempotencyKey });

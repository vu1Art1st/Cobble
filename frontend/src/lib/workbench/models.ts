import type { ModelProfile } from "../workbench-types";
import type { ModelProfileDto, ValidationDto } from "./contracts";
import { getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listModels = (signal?: AbortSignal) => getJson<ModelProfileDto[]>(`${WORKBENCH_PATH}/model-profiles${query({ environment: WORKBENCH_ENVIRONMENT })}`, { signal });
export function saveModel(model: ModelProfile, apiKey?: string, idempotencyKey?: string): Promise<ModelProfileDto> {
  const body = { name: model.name, provider: model.provider, base_url: model.baseUrl, model: model.model, context_window: model.contextWindow, max_tokens: model.maxTokens, reasoning_effort: model.reasoning, idle_timeout_seconds: model.timeout, max_retries: model.retries, enabled: model.enabled, ...(apiKey ? { api_key: apiKey } : {}) };
  return model.revision ? mutateJson("PATCH", `${WORKBENCH_PATH}/model-profiles/${model.id}`, body, { revision: model.revision, idempotencyKey }) : mutateJson("POST", `${WORKBENCH_PATH}/model-profiles`, { ...body, environment: WORKBENCH_ENVIRONMENT }, { idempotencyKey });
}
export const testModel = (id: string): Promise<ValidationDto> => mutateJson("POST", `${WORKBENCH_PATH}/model-profiles/${id}/test`);

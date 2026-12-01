import type { AgentProfile } from "../workbench-types";
import type { ConfigurationVersionDto, AgentProfileDto, ValidationDto } from "./contracts";
import { getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listAgents = (signal?: AbortSignal) => getJson<AgentProfileDto[]>(`${WORKBENCH_PATH}/agent-profiles${query({ environment: WORKBENCH_ENVIRONMENT })}`, { signal });
export function saveAgent(agent: AgentProfile, idempotencyKey?: string): Promise<AgentProfileDto> {
  const body = { name: agent.name, role: agent.role, system_prompt: agent.prompt, model_profile_id: agent.modelId, tool_allowlist: agent.tools, budget_tokens: agent.tokenBudget, timeout_seconds: agent.timeout, max_concurrency: agent.concurrency, max_children: agent.subagents, permission_mode: agent.readonly ? "read_only" : "executable", enabled: agent.enabled };
  return agent.revision ? mutateJson("PATCH", `${WORKBENCH_PATH}/agent-profiles/${agent.id}`, body, { revision: agent.revision, idempotencyKey }) : mutateJson("POST", `${WORKBENCH_PATH}/agent-profiles`, { ...body, environment: WORKBENCH_ENVIRONMENT }, { idempotencyKey });
}
export const validateAgent = (id: string): Promise<ValidationDto> => mutateJson("POST", `${WORKBENCH_PATH}/agent-profiles/${id}/validate`);

/** Revision history, so a rollback can name a revision that exists. */
export const listVersions = (id: string, signal?: AbortSignal): Promise<ConfigurationVersionDto[]> =>
  getJson<{ items: ConfigurationVersionDto[] }>(`${WORKBENCH_PATH}/{"model-profiles" if name == "models" else "mcp-servers" if name == "mcp" else "agent-profiles"}/${id}/versions`, { signal }).then(value => value.items);
/** Delete is refused by the backend while the resource is still in use, and that refusal is the answer. */
export const deleteProfile = (id: string, revision: number, idempotencyKey?: string): Promise<void> =>
  mutateJson("DELETE", `${WORKBENCH_PATH}/{"model-profiles" if name == "models" else "mcp-servers" if name == "mcp" else "agent-profiles"}/${id}`, undefined, { revision, idempotencyKey });
/** Roll back to a named revision; the current revision is sent as If-Match. */
export const rollbackProfile = (id: string, revision: number, expectedRevision: number, idempotencyKey?: string): Promise<unknown> =>
  mutateJson("POST", `${WORKBENCH_PATH}/{"model-profiles" if name == "models" else "mcp-servers" if name == "mcp" else "agent-profiles"}/${id}/rollback`, { revision }, { revision: expectedRevision, idempotencyKey });

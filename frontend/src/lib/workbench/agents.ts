import type { AgentProfile } from "../workbench-types";
import type { AgentProfileDto, ValidationDto } from "./contracts";
import { getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listAgents = (signal?: AbortSignal) => getJson<AgentProfileDto[]>(`${WORKBENCH_PATH}/agent-profiles${query({ environment: WORKBENCH_ENVIRONMENT })}`, { signal });
export function saveAgent(agent: AgentProfile, idempotencyKey?: string): Promise<AgentProfileDto> {
  const body = { name: agent.name, role: agent.role, system_prompt: agent.prompt, model_profile_id: agent.modelId, tool_allowlist: agent.tools, budget_tokens: agent.tokenBudget, timeout_seconds: agent.timeout, max_concurrency: agent.concurrency, max_children: agent.subagents, permission_mode: agent.readonly ? "read_only" : "executable", enabled: agent.enabled };
  return agent.revision ? mutateJson("PATCH", `${WORKBENCH_PATH}/agent-profiles/${agent.id}`, body, { revision: agent.revision, idempotencyKey }) : mutateJson("POST", `${WORKBENCH_PATH}/agent-profiles`, { ...body, environment: WORKBENCH_ENVIRONMENT }, { idempotencyKey });
}
export const validateAgent = (id: string): Promise<ValidationDto> => mutateJson("POST", `${WORKBENCH_PATH}/agent-profiles/${id}/validate`);

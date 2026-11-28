import type { McpServer } from "../workbench-types";
import type { ConfigurationVersionDto, McpServerDto, ValidationDto } from "./contracts";
import { getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listMcp = (signal?: AbortSignal) => getJson<McpServerDto[]>(`${WORKBENCH_PATH}/mcp-servers${query({ environment: WORKBENCH_ENVIRONMENT })}`, { signal });
export function saveMcp(server: McpServer, idempotencyKey?: string): Promise<McpServerDto> {
  if (server.transport === "stdio" && !server.revision) throw new Error("Creating a stdio server requires command arguments, which the current editor does not capture. Nothing was saved.");
  const body = { name: server.name, transport: server.transport, ...(server.transport === "stdio" ? {} : { url: server.endpoint }), enabled: server.enabled };
  return server.revision ? mutateJson("PATCH", `${WORKBENCH_PATH}/mcp-servers/${server.id}`, body, { revision: server.revision, idempotencyKey }) : mutateJson("POST", `${WORKBENCH_PATH}/mcp-servers`, { ...body, environment: WORKBENCH_ENVIRONMENT }, { idempotencyKey });
}
export const discoverMcp = (id: string): Promise<ValidationDto> => mutateJson("POST", `${WORKBENCH_PATH}/mcp-servers/${id}/discover`);

/** Revision history, so a rollback can name a revision that exists. */
export const listVersions = (id: string, signal?: AbortSignal): Promise<ConfigurationVersionDto[]> =>
  getJson<{ items: ConfigurationVersionDto[] }>(`${WORKBENCH_PATH}/{"model-profiles" if name == "models" else "mcp-servers" if name == "mcp" else "agent-profiles"}/${id}/versions`, { signal }).then(value => value.items);
/** Delete is refused by the backend while the resource is still in use, and that refusal is the answer. */
export const deleteProfile = (id: string, revision: number, idempotencyKey?: string): Promise<void> =>
  mutateJson("DELETE", `${WORKBENCH_PATH}/{"model-profiles" if name == "models" else "mcp-servers" if name == "mcp" else "agent-profiles"}/${id}`, undefined, { revision, idempotencyKey });
/** Roll back to a named revision; the current revision is sent as If-Match. */
export const rollbackProfile = (id: string, revision: number, expectedRevision: number, idempotencyKey?: string): Promise<unknown> =>
  mutateJson("POST", `${WORKBENCH_PATH}/{"model-profiles" if name == "models" else "mcp-servers" if name == "mcp" else "agent-profiles"}/${id}/rollback`, { revision }, { revision: expectedRevision, idempotencyKey });

import type { McpServer } from "../workbench-types";
import type { McpServerDto, ValidationDto } from "./contracts";
import { getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listMcp = (signal?: AbortSignal) => getJson<McpServerDto[]>(`${WORKBENCH_PATH}/mcp-servers${query({ environment: WORKBENCH_ENVIRONMENT })}`, { signal });
export function saveMcp(server: McpServer, idempotencyKey?: string): Promise<McpServerDto> {
  if (server.transport === "stdio" && !server.revision) throw new Error("Creating a stdio server requires command arguments, which the current editor does not capture. Nothing was saved.");
  const body = { name: server.name, transport: server.transport, ...(server.transport === "stdio" ? {} : { url: server.endpoint }), enabled: server.enabled };
  return server.revision ? mutateJson("PATCH", `${WORKBENCH_PATH}/mcp-servers/${server.id}`, body, { revision: server.revision, idempotencyKey }) : mutateJson("POST", `${WORKBENCH_PATH}/mcp-servers`, { ...body, environment: WORKBENCH_ENVIRONMENT }, { idempotencyKey });
}
export const discoverMcp = (id: string): Promise<ValidationDto> => mutateJson("POST", `${WORKBENCH_PATH}/mcp-servers/${id}/discover`);

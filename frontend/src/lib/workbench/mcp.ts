import type { McpServer } from "../workbench-types";
import type {
  ConfigurationVersionDto,
  GlobalAuditDto,
  McpServerDto,
  McpToolCallRequest,
  McpToolDecisionDto,
  ToolCallResultDto,
  ValidationDto,
} from "./contracts";
import { COMPATIBILITY_PATH, getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listMcp = (signal?: AbortSignal) => getJson<McpServerDto[]>(`${WORKBENCH_PATH}/mcp-servers${query({ environment: WORKBENCH_ENVIRONMENT })}`, { signal });
export function saveMcp(server: McpServer, idempotencyKey?: string): Promise<McpServerDto> {
  if (server.transport === "stdio" && !server.revision) throw new Error("Creating a stdio server requires command arguments, which the current editor does not capture. Nothing was saved.");
  const body = { name: server.name, transport: server.transport, ...(server.transport === "stdio" ? {} : { url: server.endpoint }), enabled: server.enabled };
  return server.revision ? mutateJson("PATCH", `${WORKBENCH_PATH}/mcp-servers/${server.id}`, body, { revision: server.revision, idempotencyKey }) : mutateJson("POST", `${WORKBENCH_PATH}/mcp-servers`, { ...body, environment: WORKBENCH_ENVIRONMENT }, { idempotencyKey });
}
export const discoverMcp = (id: string): Promise<ValidationDto> => mutateJson("POST", `${WORKBENCH_PATH}/mcp-servers/${id}/discover`);

/**
 * Phase 4B: the review decision and the call it protects.
 *
 * A decision is bound to the reviewed schema through the definition's etag, so
 * it is read first and the etag is sent verbatim as `If-Match`. Reusing a stale
 * token is refused by the backend rather than silently approving a changed tool.
 */
export const getMcpToolDefinition = (definitionId: string, signal?: AbortSignal): Promise<McpToolDecisionDto> =>
  getJson(`${WORKBENCH_PATH}/mcp-tools/${definitionId}`, { signal });
export const decideMcpTool = (
  definitionId: string,
  decision: "approved" | "rejected",
  reason: string,
  etag: string,
  idempotencyKey?: string,
): Promise<McpToolDecisionDto> =>
  mutateJson("POST", `${WORKBENCH_PATH}/mcp-tools/${definitionId}/decision`, { decision, reason }, { ifMatch: etag, idempotencyKey });
/** Executes one approved tool through ToolBroker and core; the run is persisted. */
export const callMcpTool = (request: McpToolCallRequest, idempotencyKey?: string): Promise<ToolCallResultDto> =>
  mutateJson("POST", `${WORKBENCH_PATH}/mcp-tool-calls`, request, { idempotencyKey });
/** The global audit chain: MCP decisions live there because they belong to no case. */
export const getGlobalAudit = (signal?: AbortSignal): Promise<GlobalAuditDto> =>
  getJson(`${COMPATIBILITY_PATH}/audit/global`, { signal });

/** Revision history, so a rollback can name a revision that exists. */
export const listVersions = (id: string, signal?: AbortSignal): Promise<ConfigurationVersionDto[]> =>
  getJson<{ items: ConfigurationVersionDto[] }>(`${WORKBENCH_PATH}/mcp-servers/${id}/versions`, { signal }).then(value => value.items);
/** Delete is refused by the backend while the resource is still in use, and that refusal is the answer. */
export const deleteProfile = (id: string, revision: number, idempotencyKey?: string): Promise<void> =>
  mutateJson("DELETE", `${WORKBENCH_PATH}/mcp-servers/${id}`, undefined, { revision, idempotencyKey });
/** Roll back to a named revision; the current revision is sent as If-Match. */
export const rollbackProfile = (id: string, revision: number, expectedRevision: number, idempotencyKey?: string): Promise<unknown> =>
  mutateJson("POST", `${WORKBENCH_PATH}/mcp-servers/${id}/rollback`, { revision }, { revision: expectedRevision, idempotencyKey });

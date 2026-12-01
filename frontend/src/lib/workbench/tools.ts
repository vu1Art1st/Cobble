import type { ToolDefinitionDto } from "./contracts";
import { COMPATIBILITY_PATH, getJson } from "./http";

/**
 * The governed tool catalog: native actions from the checksum-locked Cobble
 * catalog and MCP tools discovered for review. `execution_allowed` is core's
 * answer about authority, so a discovered MCP tool shows as reviewable but not
 * executable rather than looking like a callable native tool.
 *
 * The route answers with one catalog envelope (`tool_definitions` plus the
 * catalog version and checksum), not a paginated collection. Reading it as a
 * page yielded `undefined.items` and left the whole catalog empty.
 */
export interface ToolCatalogDto {
  catalog_version: string;
  catalog_sha256: string;
  tool_definitions: ToolDefinitionDto[];
}
export const getToolCatalog = (signal?: AbortSignal): Promise<ToolCatalogDto> =>
  getJson<ToolCatalogDto>(`${COMPATIBILITY_PATH}/tool-definitions`, { signal });
export const listToolDefinitions = (signal?: AbortSignal): Promise<ToolDefinitionDto[]> =>
  getToolCatalog(signal).then(catalog => catalog.tool_definitions);

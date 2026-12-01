import type { ToolDefinitionDto } from "./contracts";
import { allPages, COMPATIBILITY_PATH } from "./http";

/**
 * The governed tool catalog: native actions from the checksum-locked Cobble
 * catalog and MCP tools discovered for review. `execution_allowed` is core's
 * answer about authority, so a discovered MCP tool shows as reviewable but not
 * executable rather than looking like a callable native tool.
 */
export const listToolDefinitions = (signal?: AbortSignal): Promise<ToolDefinitionDto[]> =>
  allPages(`${COMPATIBILITY_PATH}/tool-definitions`, { limit: 200 }, signal);

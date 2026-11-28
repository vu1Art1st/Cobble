import type { ToolDefinitionDto } from "./contracts";
import { allPages, COMPATIBILITY_PATH } from "./http";

/**
 * The tool catalog the backend publishes. This is metadata about governed tools
 * (risk, approval requirement, allowlist), not an observed run, so the Tools page
 * can show what may be called instead of only what has been called.
 */
export const listToolDefinitions = (signal?: AbortSignal): Promise<ToolDefinitionDto[]> =>
  allPages(`${COMPATIBILITY_PATH}/tool-definitions`, { limit: 200 }, signal);

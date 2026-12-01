import type { WorkspaceSettingsDto, WorkspaceSettingsVersionDto } from "./contracts";
import { getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH, type RequestOptions } from "./http";
/**
 * Workspace settings are per environment and revisioned. The response reports
 * every field the screen knows about: the writable ones with their enforced
 * value, the read-only ones with a reason, and the unsupported ones with the
 * interface that owns them instead. A field in the last two groups is refused by
 * the backend rather than accepted and ignored, so the screen must not offer a
 * control for it.
 */
export const getSettings = (environment: string = WORKBENCH_ENVIRONMENT, signal?: AbortSignal): Promise<WorkspaceSettingsDto> =>
  getJson(`${WORKBENCH_PATH}/settings${query({ environment })}`, { signal });
export const saveSettings = (values: Record<string, number>, expectedRevision: number, environment: string = WORKBENCH_ENVIRONMENT, options?: RequestOptions): Promise<WorkspaceSettingsDto> =>
  mutateJson("PUT", `${WORKBENCH_PATH}/settings${query({ environment })}`, { expected_revision: expectedRevision, values }, options);
export const listSettingsVersions = (environment: string = WORKBENCH_ENVIRONMENT, signal?: AbortSignal): Promise<{ settings_id: string; versions: WorkspaceSettingsVersionDto[] }> =>
  getJson(`${WORKBENCH_PATH}/settings/versions${query({ environment })}`, { signal });

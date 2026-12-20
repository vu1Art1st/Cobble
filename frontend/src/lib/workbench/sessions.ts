import type { SessionDto } from "./contracts";
import { allPages, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";

/**
 * Read the native workbench Session projection.
 *
 * The old BFF `GET /api/v1/sessions/{id}`, `PATCH /api/v1/sessions/{id}` and
 * `/api/v1/turns` history/detail surface was removed in the legacy cleanup.
 * Sessions are read from the native read-only `/api/v1/workbench/sessions`
 * projection; conversation transcripts are read from core's agent API.
 */
export const listSessions = (signal?: AbortSignal): Promise<SessionDto[]> =>
  allPages(`${WORKBENCH_PATH}/sessions`, { environment: WORKBENCH_ENVIRONMENT }, signal);

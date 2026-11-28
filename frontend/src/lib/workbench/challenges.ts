import type { ChallengeDto, ChallengeImportRequest, ChallengeImportResponseDto, FlagLedgerDto, ProjectDto } from "./contracts";
import { allPages, COMPATIBILITY_PATH, getJson, mutateJson, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH, type RequestOptions } from "./http";
export const listProjects = (signal?: AbortSignal): Promise<ProjectDto[]> => allPages(`${WORKBENCH_PATH}/projects`, { environment: WORKBENCH_ENVIRONMENT }, signal);
export const listChallenges = (signal?: AbortSignal): Promise<ChallengeDto[]> => allPages(`${WORKBENCH_PATH}/challenges`, { environment: WORKBENCH_ENVIRONMENT }, signal);
/**
 * The flag ledger is a real read: core's candidate flags with their grounding,
 * and the submissions it recorded. Writes to it are what the backend does not
 * serve yet, so this stays a projection.
 */
export const getFlagLedger = (challengeId: string, signal?: AbortSignal): Promise<FlagLedgerDto> =>
  getJson(`${COMPATIBILITY_PATH}/challenges/${challengeId}/candidates`, { signal });
export const importBundle = (request: ChallengeImportRequest, options?: RequestOptions): Promise<ChallengeImportResponseDto> =>
  mutateJson("POST", `${WORKBENCH_PATH}/challenges/import-bundle`, request, options);

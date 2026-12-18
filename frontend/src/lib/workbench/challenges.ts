import type {
  CandidateCreateRequest,
  CandidateFlagDto,
  CandidateGroundingDto,
  ChallengeDto,
  ChallengeImportRequest,
  ChallengeImportResponseDto,
  ChallengeReopenResponse,
  FlagLedgerDto,
  FlagSubmissionDto,
  ProjectDto,
} from "./contracts";
import { allPages, COMPATIBILITY_PATH, getJson, mutateJson, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH, type RequestOptions } from "./http";
export const listProjects = (signal?: AbortSignal): Promise<ProjectDto[]> => allPages(`${WORKBENCH_PATH}/projects`, { environment: WORKBENCH_ENVIRONMENT }, signal);
export const listChallenges = (signal?: AbortSignal): Promise<ChallengeDto[]> => allPages(`${WORKBENCH_PATH}/challenges`, { environment: WORKBENCH_ENVIRONMENT }, signal);
/** Core's ledger for one Challenge: candidates with grounding, plus submissions. */
export const getFlagLedger = (challengeId: string, signal?: AbortSignal): Promise<FlagLedgerDto> =>
  getJson(`${COMPATIBILITY_PATH}/challenges/${challengeId}/candidates`, { signal });
export const importBundle = (request: ChallengeImportRequest, options?: RequestOptions): Promise<ChallengeImportResponseDto> =>
  mutateJson("POST", `${WORKBENCH_PATH}/challenges/import-bundle`, request, options);

/**
 * Phase 4A flag write path.
 *
 * Every mutation is a real core operation: the BFF validates the request, core
 * records the fact and decides the grounding. The caller must send one
 * `Idempotency-Key` per operator intent, so a transport retry replays the same
 * write instead of creating a second fact.
 */
export const createCandidate = (challengeId: string, request: CandidateCreateRequest, options?: RequestOptions): Promise<CandidateFlagDto> =>
  mutateJson("POST", `${COMPATIBILITY_PATH}/challenges/${challengeId}/candidates`, request, options);
/** Returns core's own grounding decision, not a client-side inference. */
export const groundCandidate = (challengeId: string, candidateId: number, options?: RequestOptions): Promise<CandidateGroundingDto> =>
  mutateJson("POST", `${COMPATIBILITY_PATH}/challenges/${challengeId}/candidates/${candidateId}/ground`, undefined, options);
export const rejectCandidate = (challengeId: string, candidateId: number, reason: string, options?: RequestOptions): Promise<CandidateFlagDto> =>
  mutateJson("POST", `${COMPATIBILITY_PATH}/challenges/${challengeId}/candidates/${candidateId}/reject`, { reason }, options);
/** The response carries the platform's verdict (`status` / `score`), never ours. */
export const submitFlag = (challengeId: string, candidateId: number, options?: RequestOptions): Promise<FlagSubmissionDto> =>
  mutateJson("POST", `${COMPATIBILITY_PATH}/challenges/${challengeId}/submissions`, { candidate_id: candidateId }, options);

/**
 * Reopen a solved Challenge through core's explicit feedback path. The caller
 * supplies one Idempotency-Key per operator intent and the revision it read.
 */
export const reopenChallenge = (challengeId: string, reason: string, source: string, expectedRevision: number, options?: RequestOptions): Promise<ChallengeReopenResponse> =>
  mutateJson("POST", `${WORKBENCH_PATH}/challenges/${challengeId}/reopen`, { reason, ...(source.trim() ? { source: source.trim() } : {}) }, { revision: expectedRevision, ...options });

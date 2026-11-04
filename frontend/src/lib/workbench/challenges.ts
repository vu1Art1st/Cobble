import type { ChallengeDto, ProjectDto } from "./contracts";
import { allPages, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const listProjects = (signal?: AbortSignal): Promise<ProjectDto[]> => allPages(`${WORKBENCH_PATH}/projects`, { environment: WORKBENCH_ENVIRONMENT }, signal);
export const listChallenges = (signal?: AbortSignal): Promise<ChallengeDto[]> => allPages(`${WORKBENCH_PATH}/challenges`, { environment: WORKBENCH_ENVIRONMENT }, signal);
export function submitFlag(): never { throw new Error("Candidate grounding and submission endpoints are not implemented. Nothing was submitted."); }

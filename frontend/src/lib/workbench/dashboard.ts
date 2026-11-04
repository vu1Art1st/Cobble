import type { Dashboard } from "../workbench-types";
import type { CaseDto, DashboardDto } from "./contracts";
import { allPages, getJson, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export const getDashboard = (signal?: AbortSignal): Promise<Dashboard> => getJson<DashboardDto>(`${WORKBENCH_PATH}/dashboard?environment=${WORKBENCH_ENVIRONMENT}`, { signal });
export const listCases = (signal?: AbortSignal): Promise<CaseDto[]> => allPages(`${WORKBENCH_PATH}/cases`, { environment: WORKBENCH_ENVIRONMENT }, signal);


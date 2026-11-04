import type { ReportDto } from "./contracts";
import { getJson, getText, mutateJson, query, WORKBENCH_PATH } from "./http";
export async function listReports(caseIds: string[], signal?: AbortSignal): Promise<ReportDto[]> {
  const results = await Promise.all(caseIds.map(caseId => getJson<{ items: ReportDto[] }>(`${WORKBENCH_PATH}/reports${query({ case_id: caseId, limit: 200 })}`, { signal })));
  return results.flatMap(result => result.items);
}
export const reportContent = (id: string, signal?: AbortSignal) => getText(`${WORKBENCH_PATH}/reports/${id}/content`, { signal });
export const retryReport = (id: string, idempotencyKey?: string) => mutateJson<ReportDto>("POST", `${WORKBENCH_PATH}/reports/${id}/retry`, undefined, { idempotencyKey });
export function createReport(caseId: string, taskId: string, agentProfileId: string, title: string, evidenceIds: string[], idempotencyKey?: string): Promise<ReportDto> {
  return mutateJson("POST", `${WORKBENCH_PATH}/reports`, { case_id: caseId, task_id: taskId, agent_profile_id: agentProfileId, title, evidence_ids: evidenceIds }, { idempotencyKey });
}

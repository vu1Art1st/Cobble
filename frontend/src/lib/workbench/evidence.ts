import type { ApprovalDto, EvidenceDto, ToolRunDto } from "./contracts";
import { COMPATIBILITY_PATH, getJson, getText, mutateJson, query } from "./http";
import { enumLabel, t } from "@/i18n";
export async function listEvidence(caseIds: string[], signal?: AbortSignal): Promise<EvidenceDto[]> {
  const results = await Promise.all(caseIds.map(caseId => getJson<{ evidence: EvidenceDto[] }>(`${COMPATIBILITY_PATH}/evidence${query({ case_id: caseId, limit: 200 })}`, { signal })));
  return results.flatMap(result => result.evidence);
}
export const artifactContent = (caseId: string, artifactId: string, signal?: AbortSignal) => getText(`${COMPATIBILITY_PATH}/artifacts/${artifactId}/content${query({ case_id: caseId })}`, { signal });
export async function listToolRuns(caseIds: string[], signal?: AbortSignal): Promise<ToolRunDto[]> {
  const results = await Promise.all(caseIds.map(caseId => getJson<{ tool_runs: ToolRunDto[] }>(`${COMPATIBILITY_PATH}/tool-runs${query({ case_id: caseId, limit: 200 })}`, { signal })));
  return results.flatMap(result => result.tool_runs);
}
export const listApprovals = (caseId: string, signal?: AbortSignal) => getJson<{ approvals: ApprovalDto[] }>(`${COMPATIBILITY_PATH}/approvals${query({ case_id: caseId })}`, { signal });
export const decideApproval = (id: string, decision: "approved" | "rejected", argumentsSha256: string) => mutateJson("POST", `${COMPATIBILITY_PATH}/approvals/${id}/decision`, { decision, actor: "workbench-user", reason: t("api.approvalReason", { decision: enumLabel(decision), hash: argumentsSha256 }) });

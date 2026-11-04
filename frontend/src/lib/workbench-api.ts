import type { AgentProfile, Challenge, Evidence, McpServer, ModelProfile, Report, Task, WorkbenchData } from "./workbench-types";
import { listAgents, saveAgent, validateAgent } from "./workbench/agents";
import { listChallenges, submitFlag } from "./workbench/challenges";
import { confidence, dateLabel, failureText, jsonText, permission, reasoning, transport, type AgentProfileDto, type ChallengeDto, type EvidenceDto, type McpServerDto, type ModelProfileDto, type ReportDto, type SessionDto, type TaskDto } from "./workbench/contracts";
import { getDashboard, listCases } from "./workbench/dashboard";
import { subscribeWorkbench, type StreamState } from "./workbench/events";
import { artifactContent, decideApproval, listApprovals, listEvidence, listToolRuns } from "./workbench/evidence";
import { discoverMcp, listMcp, saveMcp } from "./workbench/mcp";
import { listModels, saveModel, testModel } from "./workbench/models";
import { createReport, listReports, reportContent, retryReport } from "./workbench/reports";
import { saveSettings } from "./workbench/settings";
import { createSession, listSessions, sendMessage } from "./workbench/sessions";
import { controlTask, listTasks } from "./workbench/tasks";
import type { ApprovalDto } from "./workbench/contracts";

export const apiSource = { mode: (import.meta.env.VITE_WORKBENCH_DATA_MODE === "mock" ? "mock" : "remote") as "mock" | "remote", label: import.meta.env.VITE_WORKBENCH_DATA_MODE === "mock" ? "Demo data ? explicit test Mock Adapter" : "Remote Workbench API" };
export const errorText = (error: unknown): string => error instanceof Error ? `${error.message}${"detail" in error && typeof error.detail === "string" ? ` | ${error.detail}` : ""}` : "Unknown request failure";
const mapChallenge = (value: ChallengeDto): Challenge => ({ id: value.challenge_id, title: value.title, source: value.source, project: "Project association unavailable", category: "Not returned by projection", points: null, status: value.status, attachments: null, flagFormat: "Not returned", attempts: null, sessionId: null, submission: "Submission projection unavailable", environment: value.environment === "test" ? "test" : "production" });
const mapTask = (value: TaskDto, challengeId: string, sessionId: string): Task => ({ id: value.id, challengeId, caseId: value.case_id, sessionId, goal: value.goal, status: value.status, model: "Not projected", progress: null, tokens: null, duration: "Not projected", updatedAt: dateLabel(value.updated_at) });
const mapReport = (value: ReportDto, task?: Task): Report => ({ id: value.id, caseId: value.case_id, taskId: value.task_id, title: value.title, challengeId: task?.challengeId ?? value.case_id, sessionId: task?.sessionId ?? "", version: value.version, updatedAt: dateLabel(value.updated_at), status: value.status, error: value.failure ? failureText(value.failure) : undefined, failure: value.failure ?? undefined, evidenceIds: value.evidence_ids, toolRunIds: [], candidateFlag: null, content: "" });
const mapEvidence = (value: EvidenceDto, caseId: string): Evidence => ({ id: value.id, challengeId: caseId, caseId, artifactId: value.artifact_id, type: "artifact", title: value.locator, locator: value.locator, summary: value.note, source: "Source link not projected", toolRunId: "", sessionId: "", confidence: confidence(value.confidence), createdAt: dateLabel(value.created_at), content: "" });
async function loadRemote(signal?: AbortSignal): Promise<WorkbenchData> {
  const [dashboard, cases, sessionDtos, taskDtos, challengeDtos, modelDtos, mcpDtos, agentDtos] = await Promise.all([getDashboard(signal), listCases(signal), listSessions(signal), listTasks(signal), listChallenges(signal), listModels(signal), listMcp(signal), listAgents(signal)]);
  const caseIds = cases.map(item => item.id);
  const [reportDtos, evidenceDtos, runDtos] = await Promise.all([listReports(caseIds, signal), listEvidence(caseIds, signal), listToolRuns(caseIds, signal)]);
  const sessions = sessionDtos.map((value: SessionDto) => { const challenge = challengeDtos.find(item => item.case_id === value.case_id); return { id: value.id, title: `Session ${value.id}`, challengeId: challenge?.challenge_id ?? value.case_id, caseId: value.case_id, taskId: value.task_id, updatedAt: dateLabel(value.updated_at), status: value.status, model: "Not projected", agent: value.role, tokens: null }; });
  const tasks = taskDtos.map(value => { const session = sessions.find(item => item.taskId === value.id); return mapTask(value, challengeDtos.find(item => item.case_id === value.case_id)?.challenge_id ?? "", session?.id ?? ""); });
  const approvals = (await Promise.all(caseIds.map(caseId => listApprovals(caseId, signal)))).flatMap(value => value.approvals);
  const reports = await Promise.all(reportDtos.map(async value => {
    const report = mapReport(value, tasks.find(task => task.id === value.task_id));
    if (value.artifact_id) { try { report.content = await reportContent(value.id, signal); } catch (error) { report.contentError = errorText(error); } }
    return report;
  }));
  const evidence = await Promise.all(evidenceDtos.map(async value => {
    const item = mapEvidence(value, value.case_id);
    try { item.content = await artifactContent(value.case_id, value.artifact_id, signal); } catch (error) { item.contentError = errorText(error); }
    return item;
  }));
  const models: ModelProfile[] = modelDtos.map((value: ModelProfileDto) => ({ id: value.id, name: value.name, provider: value.provider, baseUrl: value.base_url, model: value.model, credentialHint: value.credential_hint ?? (value.credential_configured ? "Credential configured" : "No credential configured"), contextWindow: value.context_window, maxTokens: value.max_tokens, reasoning: reasoning(value.reasoning_effort), timeout: value.idle_timeout_seconds, retries: value.max_retries, isDefault: false, enabled: value.enabled, status: "unknown", revision: value.revision }));
  const mcp: McpServer[] = mcpDtos.map((value: McpServerDto) => ({ id: value.id, name: value.name, transport: transport(value.transport), endpoint: value.url ?? (value.command_configured ? "Command configured (arguments are not returned)" : "No command configured"), enabled: value.enabled, status: "unknown", tools: [], calls: null, failureRate: null, revision: value.revision, commandConfigured: value.command_configured }));
  const agents: AgentProfile[] = agentDtos.map((value: AgentProfileDto) => ({ id: value.id, name: value.name, role: value.role, description: "Backend AgentProfile", modelId: value.model_profile_id, prompt: value.system_prompt, tools: value.tool_allowlist, tokenBudget: value.budget_tokens, timeout: value.timeout_seconds, concurrency: value.max_concurrency, subagents: value.max_children, readonly: permission(value.permission_mode) === "read_only", version: value.revision, revision: value.revision, enabled: value.enabled }));
  const tools: WorkbenchData["tools"] = [...new Map(runDtos.map(run => [run.tool, run])).values()].map(run => ({ id: run.id, name: run.tool, category: run.action, description: "Observed governed ToolRun; ToolDefinition metadata is not available.", status: run.status, source: "native", calls: null, successRate: null, allowlisted: false }));
  return { sessions, messages: [], tasks, challenges: challengeDtos.map(mapChallenge), reports, evidence, models, mcp, agents, tools, settings: null, dashboard, approvals: approvals.map(mapApproval) };
}
const mapApproval = (value: ApprovalDto): WorkbenchData["approvals"][number] => ({ id: value.id, caseId: value.case_id, tool: value.tool, action: value.action, reason: `${value.arguments_summary} | ${value.reason}`, argumentsSha256: value.arguments_sha256, status: value.status === "approved" || value.status === "rejected" ? value.status : "pending" as const });
async function loadMock(): Promise<WorkbenchData> {
  const { workbenchApi: mock } = await import("./workbench-mock");
  const value = await mock.load();
  return { sessions: value.sessions.map(s => ({...s, caseId: s.challengeId, taskId: ""})), messages: value.messages.map(m => ({...m, approval: m.approval ? {...m.approval, caseId: "", argumentsSha256: "test-only"} : undefined})), tasks: value.tasks.map(t => ({...t, caseId: t.challengeId})), challenges: value.challenges.map(c => ({...c, environment: c.environment === "test" ? "test" : "production"})), reports: value.reports.map(r => ({...r, caseId: r.challengeId, taskId: ""})), evidence: value.evidence.map(e => ({...e, caseId: e.challengeId, artifactId: e.id})), models: value.models.map(m => ({...m, enabled: true, status: "unknown", revision: 0})), mcp: value.mcp.map(m => ({...m, status: "unknown", revision: 0, commandConfigured: m.transport === "stdio"})), agents: value.agents.map(a => ({...a, revision: a.version, enabled: true})), tools: value.tools, settings: null, dashboard: null, approvals: [] };
}
export const workbenchApi = {
  load: import.meta.env.VITE_WORKBENCH_DATA_MODE === "mock" ? loadMock : loadRemote,
  subscribe: subscribeWorkbench,
  createSession: () => Promise.resolve().then(() => createSession()),
  sendMessage: () => Promise.resolve().then(() => sendMessage()),
  setTaskStatus: () => Promise.resolve().then(() => controlTask()),
  submitFlag: () => Promise.resolve().then(() => submitFlag()),
  saveSettings: () => Promise.resolve().then(() => saveSettings()),
  saveModel, testModel, saveMcp, discoverMcp, saveAgent, validateAgent, retryReport, createReport,
  decideApproval: (approval: ApprovalDto, decision: "approved" | "rejected") => decideApproval(approval.id, decision, approval.arguments_sha256).then(() => undefined),
};
export type { StreamState };
export { jsonText };


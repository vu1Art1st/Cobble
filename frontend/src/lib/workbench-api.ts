import type { AgentProfile, Challenge, Evidence, McpServer, ModelProfile, Project, Report, Task, WorkbenchData } from "./workbench-types";
import { listAgents, saveAgent, validateAgent } from "./workbench/agents";
import { getFlagLedger, importBundle, listChallenges, listProjects } from "./workbench/challenges";
import { confidence, dateLabel, failureText, jsonText, permission, reasoning, transport, type AgentProfileDto, type ChallengeDto, type EvidenceDto, type McpServerDto, type ModelProfileDto, type ProjectDto, type ReportDto, type SessionDto, type TaskDto } from "./workbench/contracts";
import { getDashboard, listCases } from "./workbench/dashboard";
import { subscribeWorkbench, type StreamState } from "./workbench/events";
import { WorkbenchApiError, WORKBENCH_ENVIRONMENT } from "./workbench/http";
import { artifactContent, decideApproval, listApprovals, listEvidence, listToolRuns } from "./workbench/evidence";
import { discoverMcp, listMcp, saveMcp } from "./workbench/mcp";
import { listModels, saveModel, testModel } from "./workbench/models";
import { createReport, listReports, reportContent, retryReport } from "./workbench/reports";
import { getSettings, saveSettings } from "./workbench/settings";
import { cancelTurn, createSessionUnsupported, getSession, listSessionTurns, listSessions, listTurnMessages, renameSession, sendMessage } from "./workbench/sessions";
import { controlTask, getTask, listTasks, type TaskControl } from "./workbench/tasks";
import { DECLARED_BLOCKED, deriveCapabilities, type Observation } from "./workbench/capabilities";
import { listToolDefinitions } from "./workbench/tools";
import type { FlagLedger, Turn, TurnMessage } from "./workbench-types";
import type { ApprovalDto as ApprovalWireDto, SessionDetailDto, TaskDetailDto, TurnDto, TurnMessageDto } from "./workbench/contracts";

export const apiSource = { mode: (import.meta.env.VITE_WORKBENCH_DATA_MODE === "mock" ? "mock" : "remote") as "mock" | "remote", label: import.meta.env.VITE_WORKBENCH_DATA_MODE === "mock" ? "Demo data ? explicit test Mock Adapter" : "Remote Workbench API" };
/**
 * Capability observations, derived from the reads this load already performed.
 *
 * No extra request is made: the answer to "is this surface served" is the result
 * of the projection the page needed anyway. `served: null` means the surface has
 * nothing to read yet, which is reported as not exercised rather than as blocked.
 */
function observeCapabilities(input: {
  taskFlagsObserved: boolean;
  taskFlagFailure?: unknown;
  settingsLoaded: boolean;
  settingsFailure?: unknown;
  catalogLoaded: boolean;
  catalogFailure?: unknown;
  turnsLoaded: boolean;
  turnsFailure?: unknown;
}): Observation[] {
  const failureOf = (cause: unknown): { code: string; requestId?: string } | undefined => {
    if (!(cause instanceof WorkbenchApiError)) return undefined;
    return { code: cause.code, ...(cause.requestId ? { requestId: cause.requestId } : {}) };
  };
  return [
    {
      key: "task.control",
      label: "Task pause, resume, cancel and retry",
      endpoint: "POST /api/v1/tasks/{task_id}/{pause,resume,cancel,retry}",
      reason: "task controls are not served, so a task cannot be steered",
      served: input.taskFlagsObserved ? true : input.taskFlagFailure ? false : null,
      ...(input.taskFlagFailure ? { failure: failureOf(input.taskFlagFailure) } : {}),
    },
    {
      key: "turn.history",
      label: "Turn history and messages",
      endpoint: "GET /api/v1/sessions/{session_id}/turns",
      reason: "conversation history is not served, so a refresh cannot restore a transcript",
      served: input.turnsLoaded ? true : input.turnsFailure ? false : null,
      ...(input.turnsFailure ? { failure: failureOf(input.turnsFailure) } : {}),
    },
    {
      key: "settings.read",
      label: "Workspace settings",
      endpoint: "GET /api/v1/workbench/settings",
      reason: "retention cannot be read or changed",
      served: input.settingsLoaded ? true : input.settingsFailure ? false : null,
      ...(input.settingsFailure ? { failure: failureOf(input.settingsFailure) } : {}),
    },
    {
      key: "tool.catalog",
      label: "ToolDefinition catalog",
      endpoint: "GET /api/v1/tool-definitions",
      reason: "the tools page can only show observed runs",
      served: input.catalogLoaded ? true : input.catalogFailure ? false : null,
      ...(input.catalogFailure ? { failure: failureOf(input.catalogFailure) } : {}),
    },
  ];
}
export const errorText = (error: unknown): string => error instanceof Error ? `${error.message}${"detail" in error && typeof error.detail === "string" ? ` | ${error.detail}` : ""}` : "Unknown request failure";
const mapProject = (value: ProjectDto): Project => ({ id: value.id, name: value.name, description: value.description, status: value.status, environment: value.environment === "test" ? "test" : "production", revision: value.revision, createdAt: dateLabel(value.created_at), updatedAt: dateLabel(value.updated_at) });
const mapChallenge = (value: ChallengeDto, projects: Project[], sessions: WorkbenchData["sessions"]): Challenge => ({ id: value.challenge_id, projectId: value.project_id, title: value.title, source: value.source, project: projects.find(item => item.id === value.project_id)?.name ?? value.project_id, category: value.category, description: value.description, points: value.score, status: value.status, attachments: value.attachment_ids.length, flagFormat: value.flag_format, attempts: null, sessionId: sessions.find(item => value.case_ids.includes(item.caseId) || item.challengeId === value.challenge_id)?.id ?? null, submission: "Submission outcomes are not projected", environment: value.environment === "test" ? "test" : "production", caseIds: value.case_ids, revision: value.revision });
/**
 * A task row is built from the list projection plus its detail record. The detail
 * is what carries `can_*`; without it the flags are reported as unknown rather
 * than guessed, so a control is never offered on an assumption.
 */
function mapTask(value: TaskDto, sessionId: string, detail: TaskDetailDto | null, session: SessionDetailDto | null): Task {
  const started = Date.parse(value.created_at);
  const updated = Date.parse(value.updated_at);
  const elapsedMs = Number.isFinite(started) && Number.isFinite(updated) && updated >= started ? updated - started : null;
  return {
    id: value.id,
    projectId: value.project_id,
    challengeId: value.challenge_id,
    caseId: value.case_id,
    sessionId,
    goal: value.goal,
    status: detail?.status ?? value.status,
    model: session?.usage.model ?? session?.usage.model_profile_id ?? "Model not reported for this task",
    turns: session?.turn_count ?? null,
    tokens: session?.usage.total_tokens ?? null,
    duration: elapsedMs === null ? "Not enough timestamps" : formatElapsed(elapsedMs),
    updatedAt: dateLabel(value.updated_at),
    canPause: detail?.can_pause ?? false,
    canResume: detail?.can_resume ?? false,
    canCancel: detail?.can_cancel ?? false,
    canRetry: detail?.can_retry ?? false,
    canPauseKnown: detail !== null,
    lastTurnStatus: session?.last_turn_status ?? null,
  };
}
const mapTurn = (value: TurnDto): Turn => ({ id: value.id, taskId: value.task_id, sessionId: value.session_id, turnNo: value.turn_no, role: value.role, inputSummary: value.input_summary, status: value.status, finishReason: value.finish_reason, cancelRequested: Boolean(value.cancel_requested_at), llmCallId: value.llm_call_id, toolRunIds: value.tool_run_ids, createdAt: value.created_at ? dateLabel(value.created_at) : null });
const mapTurnMessage = (value: TurnMessageDto): TurnMessage => ({ id: value.id, turnId: value.turn_id, seq: value.seq, role: value.role, content: value.content, truncated: value.truncated, createdAt: dateLabel(value.created_at) });
const formatElapsed = (milliseconds: number): string => {
  const seconds = Math.max(0, Math.round(milliseconds / 1000));
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ${seconds % 60}s`;
  return `${Math.floor(minutes / 60)}h ${minutes % 60}m`;
};
const mapReport = (value: ReportDto, task?: Task): Report => ({ id: value.id, caseId: value.case_id, taskId: value.task_id, title: value.title, challengeId: value.challenge_id ?? task?.challengeId ?? null, sessionId: value.session_id ?? task?.sessionId ?? "", version: value.version, updatedAt: dateLabel(value.updated_at), status: value.status, generationMode: value.generation_mode, attemptCount: value.attempt_count, error: value.failure ? failureText(value.failure) : undefined, failure: value.failure ?? undefined, evidenceIds: value.evidence_ids, toolRunIds: [], candidateFlag: null, content: "" });
const mapEvidence = (value: EvidenceDto, caseId: string): Evidence => ({ id: value.id, challengeId: caseId, caseId, artifactId: value.artifact_id, type: "artifact", title: value.locator, locator: value.locator, summary: value.note, source: "Source link not projected", toolRunId: "", sessionId: "", confidence: confidence(value.confidence), createdAt: dateLabel(value.created_at), content: "" });
async function loadRemote(signal?: AbortSignal): Promise<WorkbenchData> {
  const [dashboard, cases, projectDtos, sessionDtos, taskDtos, challengeDtos, modelDtos, mcpDtos, agentDtos] = await Promise.all([getDashboard(signal), listCases(signal), listProjects(signal), listSessions(signal), listTasks(signal), listChallenges(signal), listModels(signal), listMcp(signal), listAgents(signal)]);
  const caseIds = cases.map(item => item.id);
  const [reportDtos, evidenceDtos, runDtos] = await Promise.all([listReports(caseIds, signal), listEvidence(caseIds, signal), listToolRuns(caseIds, signal)]);
  const projects = projectDtos.map(mapProject);
  // Session titles, turn counts and usage live on the detail record, so the
  // listing is hydrated from it instead of inventing a placeholder title.
  const sessionDetails = await Promise.all(sessionDtos.map(value => getSession(value.id, signal).catch(() => null)));
  const detailById = new Map(sessionDetails.filter((value): value is SessionDetailDto => value !== null).map(value => [value.id, value]));
  const sessions = sessionDtos.map((value: SessionDto) => {
    const detail = detailById.get(value.id) ?? null;
    return {
      id: value.id,
      title: detail?.title ?? `Session ${value.id}`,
      titleIsOperatorSet: Boolean(detail?.title),
      projectId: value.project_id,
      challengeId: value.challenge_id,
      caseId: value.case_id,
      taskId: value.task_id,
      updatedAt: dateLabel(value.updated_at),
      status: detail?.status ?? value.status,
      model: detail?.usage.model ?? detail?.usage.model_profile_id ?? "Model not reported yet",
      agent: value.role,
      tokens: detail?.usage.total_tokens ?? null,
      turnCount: detail?.turn_count ?? 0,
      lastTurnStatus: detail?.last_turn_status ?? null,
      lastFinishReason: detail?.last_finish_reason ?? null,
    };
  });
  const taskDetails = await Promise.all(taskDtos.map(value => getTask(value.id, signal).catch(() => null)));
  const taskDetailById = new Map(taskDetails.filter((value): value is TaskDetailDto => value !== null).map(value => [value.id, value]));
  const tasks = taskDtos.map(value => {
    const session = sessions.find(item => item.taskId === value.id);
    return mapTask(
      value,
      session?.id ?? "",
      taskDetailById.get(value.id) ?? null,
      session ? detailById.get(session.id) ?? null : null,
    );
  });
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
  const settingsResult = await getSettings(WORKBENCH_ENVIRONMENT, signal).then(value => ({ value, error: undefined as string | undefined })).catch((cause: unknown) => ({ value: null, error: errorText(cause) }));
  // The catalog is read here as well, because the Tools page is not always the
  // page being viewed and its availability is a fact about this backend.
  const catalogResult = await listToolDefinitions(signal).then(value => ({ value, error: undefined as unknown })).catch((cause: unknown) => ({ value: null, error: cause }));
  const taskDetailFailures = taskDetails.find(value => value === null);
  const firstSession = sessionDtos[0];
  const turnsResult = firstSession
    ? await listSessionTurns(firstSession.id, signal).then(value => ({ value, error: undefined as unknown })).catch((cause: unknown) => ({ value: null, error: cause }))
    : { value: null, error: undefined };
  const capabilities = deriveCapabilities(observeCapabilities({
    taskFlagsObserved: taskDetails.some(value => value !== null),
    ...(taskDetailFailures === null && taskDtos.length > 0 && !taskDetails.some(value => value !== null) ? { taskFlagFailure: new WorkbenchApiError("task detail was not returned", 0, "client.unavailable", "") } : {}),
    settingsLoaded: settingsResult.value !== null,
    ...(settingsResult.error ? { settingsFailure: new WorkbenchApiError(settingsResult.error, 0, "client.unavailable", "") } : {}),
    catalogLoaded: catalogResult.value !== null,
    ...(catalogResult.error ? { catalogFailure: catalogResult.error } : {}),
    turnsLoaded: turnsResult.value !== null,
    ...(firstSession && turnsResult.error ? { turnsFailure: turnsResult.error } : {}),
  }));
  return { projects, sessions, messages: [], tasks, challenges: challengeDtos.map(value => mapChallenge(value, projects, sessions)), reports, evidence, models, mcp, agents, tools, settings: settingsResult.value === null ? null : { environment: settingsResult.value.environment === "test" ? "test" as const : "production" as const, revision: settingsResult.value.revision, values: settingsResult.value.values, fields: settingsResult.value.fields.map(field => ({ field: field.field, writable: field.writable, value: field.value, reason: field.reason, owner: field.owner })), updatedAt: dateLabel(settingsResult.value.updated_at) }, settingsError: settingsResult.error, dashboard, approvals: approvals.map(mapApproval), capabilities: [...DECLARED_BLOCKED.map(item => ({ ...item, available: false })), ...capabilities] };
}
const mapApproval = (value: ApprovalWireDto): WorkbenchData["approvals"][number] => ({ id: value.id, caseId: value.case_id, tool: value.tool, action: value.action, reason: `${value.arguments_summary} | ${value.reason}`, argumentsSha256: value.arguments_sha256, status: value.status === "approved" || value.status === "rejected" ? value.status : "pending" as const });
async function loadMock(): Promise<WorkbenchData> {
  const { workbenchApi: mock } = await import("./workbench-mock");
  const value = await mock.load();
  const projectNames = [...new Set(value.challenges.map(challenge => challenge.project))];
  const projects: Project[] = projectNames.map((name, index) => ({ id: `mock-project-${index + 1}`, name, description: "Explicit mock project", status: "active", environment: "production", revision: 0, createdAt: "Mock fixture", updatedAt: "Mock fixture" }));
  const projectIdFor = (name: string) => projects.find(project => project.name === name)?.id ?? projects[0]?.id ?? "mock-project-1";
  return {
    projects,
    sessions: value.sessions.map(session => { const challenge = value.challenges.find(item => item.id === session.challengeId); return {...session, projectId: projectIdFor(challenge?.project ?? "Mock project"), caseId: session.challengeId, taskId: "", turnCount: 0, lastTurnStatus: null, lastFinishReason: null, titleIsOperatorSet: false}; }),
    messages: value.messages.map(message => ({...message, approval: message.approval ? {...message.approval, caseId: "", argumentsSha256: "test-only"} : undefined})),
    tasks: value.tasks.map(task => { const challenge = value.challenges.find(item => item.id === task.challengeId); return {...task, projectId: projectIdFor(challenge?.project ?? "Mock project"), caseId: task.challengeId, turns: null, canPause: false, canResume: false, canCancel: false, canRetry: false, canPauseKnown: false, lastTurnStatus: null}; }),
    challenges: value.challenges.map(challenge => ({...challenge, projectId: projectIdFor(challenge.project), description: "Explicit mock challenge", caseIds: [challenge.id], revision: 0, environment: challenge.environment === "test" ? "test" : "production"})),
    reports: value.reports.map(report => ({...report, caseId: report.challengeId, taskId: "", generationMode: "deterministic_fallback", attemptCount: 1, status: report.status === "ready" ? "completed" : report.status === "generating" ? "running" : report.status})),
    evidence: value.evidence.map(item => ({...item, caseId: item.challengeId, artifactId: item.id})),
    models: value.models.map(model => ({...model, enabled: true, status: "unknown", revision: 0})),
    mcp: value.mcp.map(server => ({...server, status: "unknown", revision: 0, commandConfigured: server.transport === "stdio"})),
    agents: value.agents.map(agent => ({...agent, revision: agent.version, enabled: true})),
    tools: value.tools, settings: null, dashboard: null, approvals: [], capabilities: []
  };
}
export const workbenchApi = {
  load: import.meta.env.VITE_WORKBENCH_DATA_MODE === "mock" ? loadMock : loadRemote,
  subscribe: subscribeWorkbench,
  /**
   * Session creation is declared blocked rather than attempted: the backend has
   * no route for it, so calling one would be a fabricated failure.
   */
  createSession: (): Promise<never> => Promise.reject(new WorkbenchApiError("Session creation is not served by this backend. No session was created.", 501, "capability.unavailable", "", createSessionUnsupported)),
  sendMessage: (taskId: string, userRequest: string, idempotencyKey?: string): Promise<Turn> => sendMessage(taskId, userRequest, idempotencyKey ? { idempotencyKey } : undefined).then(mapTurn),
  taskControl: (taskId: string, action: TaskControl, idempotencyKey?: string) => controlTask(taskId, action, idempotencyKey ? { idempotencyKey } : undefined),
  cancelTurn: (turnId: string, idempotencyKey?: string): Promise<Turn> => cancelTurn(turnId, idempotencyKey ? { idempotencyKey } : undefined).then(mapTurn),
  listSessionTurns: (sessionId: string, signal?: AbortSignal): Promise<Turn[]> => listSessionTurns(sessionId, signal).then(turns => turns.map(mapTurn)),
  listTurnMessages: (turnId: string, signal?: AbortSignal): Promise<TurnMessage[]> => listTurnMessages(turnId, signal).then(messages => messages.map(mapTurnMessage)),
  renameSession: (sessionId: string, title: string, idempotencyKey?: string) => renameSession(sessionId, title, idempotencyKey ? { idempotencyKey } : undefined),
  saveSettings: (values: Record<string, number>, expectedRevision: number, idempotencyKey?: string) => saveSettings(values, expectedRevision, WORKBENCH_ENVIRONMENT, idempotencyKey ? { idempotencyKey } : undefined),
  /** Core's ledger for one challenge: candidates with grounding, plus submissions. */
  getFlagLedger: (challengeId: string, signal?: AbortSignal): Promise<FlagLedger> => getFlagLedger(challengeId, signal).then(ledger => ({ challengeId: ledger.challenge_id, candidates: ledger.candidates.map(candidate => ({ id: candidate.id, flag: candidate.flag, body: candidate.body, status: candidate.status, directVerified: candidate.direct_verified, sourceFactId: candidate.source_fact_id, derivations: candidate.derivations.map(d => ({ sourceFactId: d.source_fact_id, relation: d.relation, confidence: d.confidence, detail: d.detail })) })), submissions: ledger.submissions.map(row => ({ id: row.id, flag: row.flag, status: row.status, score: row.score })) })),
  /** Import a Challenge bundle: the route takes base64 file contents, not multipart. */
  importBundle: (request: Parameters<typeof importBundle>[0], idempotencyKey?: string) => importBundle(request, idempotencyKey ? { idempotencyKey } : undefined),
  /** No backend route writes a candidate or a submission; declaring it is honest. */
  submitFlag: (): Promise<never> => Promise.reject(new WorkbenchApiError("Candidate grounding and submission are not served by this backend. Nothing was submitted.", 501, "capability.unavailable", "", "POST /api/v1/challenges/{challenge_id}/submissions")),
  saveModel, testModel, saveMcp, discoverMcp, saveAgent, validateAgent, retryReport, createReport,
  // The decision is bound to the reviewed arguments, so it takes the hash the
  // approval was listed with rather than an id alone.
  decideApproval: (approval: { id: string; argumentsSha256: string }, decision: "approved" | "rejected") => decideApproval(approval.id, decision, approval.argumentsSha256).then(() => undefined),
  /** The governed catalog, which is declaration rather than observed run. */
  listToolDefinitions,
};
export type { StreamState };
export { jsonText };


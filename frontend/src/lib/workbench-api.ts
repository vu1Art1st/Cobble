import type { AgentProfile, CaseSummary, Challenge, Evidence, McpServer, ModelProfile, Project, Report, Task, Turn, TurnMessage, WorkbenchData } from "./workbench-types";
import { listAgents, saveAgent, validateAgent } from "./workbench/agents";
import { createCandidate, getFlagLedger, groundCandidate, importBundle, listChallenges, listProjects, rejectCandidate, reopenChallenge, submitFlag } from "./workbench/challenges";
import { confidence, dateLabel, failureText, jsonText, permission, reasoning, transport, type AgentProfileDto, type CaseDto, type ChallengeDto, type CandidateFlagDto, type EvidenceDto, type McpServerDto, type ModelProfileDto, type ProjectDto, type ReportDto, type SessionDto, type TaskDto, type ToolRunDto } from "./workbench/contracts";
import { getDashboard, listCases } from "./workbench/dashboard";
import { subscribeWorkbench, type StreamEvent, type StreamState } from "./workbench/events";
import { WorkbenchApiError, WORKBENCH_ENVIRONMENT } from "./workbench/http";
import { artifactContent, decideApproval, listApprovals, listEvidence, listToolRuns } from "./workbench/evidence";
import { callMcpTool, decideMcpTool, discoverMcp, getGlobalAudit, getMcpToolDefinition, listMcp, saveMcp } from "./workbench/mcp";
import { listModels, listProfileModels, saveModel, testModel } from "./workbench/models";
import { createReport, listReports, reportContent, retryReport } from "./workbench/reports";
import { getSettings, saveSettings } from "./workbench/settings";
import { cancelTurn, getSession, listSessionTurns, listSessions, listTurnMessages, renameSession, sendMessage } from "./workbench/sessions";
import { createTask, controlTask, getTask, listTasks, type TaskControl } from "./workbench/tasks";
import { DECLARED_BLOCKED, deriveCapabilities, type Observation } from "./workbench/capabilities";
import { getToolCatalog, listToolDefinitions } from "./workbench/tools";
import { deleteModelOverride, getModelResolution, putModelOverride, saveProjectDefaultModel, type ModelOverrideFields, type ModelResolutionDto, type ModelResolutionQuery } from "./workbench/model-resolution";
import type { FlagLedger, FlagSubmission, CandidateFlag, ToolRunDetail, TurnUsage } from "./workbench-types";
import type { ApprovalDto as ApprovalWireDto, SessionDetailDto, TaskDetailDto, TurnDto, TurnMessageDto } from "./workbench/contracts";
import { errorMessage, formatElapsed as formatElapsedLabel, t } from "@/i18n";
import { errorDetailText, errorText } from "./workbench/error";
export { errorDetailText, errorText };

export const apiSource = { mode: (import.meta.env.VITE_WORKBENCH_DATA_MODE === "mock" ? "mock" : "remote") as "mock" | "remote", label: import.meta.env.VITE_WORKBENCH_DATA_MODE === "mock" ? t("api.source.local") : t("api.source.remote") };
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
      label: t("api.capability.taskControl"),
      endpoint: "POST /api/v1/tasks/{task_id}/{pause,resume,cancel,retry}",
      reason: t("api.capability.taskControlReason"),
      served: input.taskFlagsObserved ? true : input.taskFlagFailure ? false : null,
      ...(input.taskFlagFailure ? { failure: failureOf(input.taskFlagFailure) } : {}),
    },
    {
      key: "turn.history",
      label: t("api.capability.turnHistory"),
      endpoint: "GET /api/v1/sessions/{session_id}/turns",
      reason: t("api.capability.turnHistoryReason"),
      served: input.turnsLoaded ? true : input.turnsFailure ? false : null,
      ...(input.turnsFailure ? { failure: failureOf(input.turnsFailure) } : {}),
    },
    {
      key: "settings.read",
      label: t("api.capability.settings"),
      endpoint: "GET /api/v1/workbench/settings",
      reason: t("api.capability.settingsReason"),
      served: input.settingsLoaded ? true : input.settingsFailure ? false : null,
      ...(input.settingsFailure ? { failure: failureOf(input.settingsFailure) } : {}),
    },
    {
      key: "tool.catalog",
      label: t("api.capability.toolCatalog"),
      endpoint: "GET /api/v1/tool-definitions",
      reason: t("api.capability.toolCatalogReason"),
      served: input.catalogLoaded ? true : input.catalogFailure ? false : null,
      ...(input.catalogFailure ? { failure: failureOf(input.catalogFailure) } : {}),
    },
  ];
}
const mapProject = (value: ProjectDto): Project => ({ id: value.id, name: value.name, description: value.description, status: value.status, environment: value.environment === "test" ? "test" : "production", revision: value.revision, createdAt: dateLabel(value.created_at), updatedAt: dateLabel(value.updated_at), defaultModelId: value.default_model_id ?? null, defaultAgentId: value.default_agent_id ?? null });
const mapChallenge = (value: ChallengeDto, projects: Project[], sessions: WorkbenchData["sessions"]): Challenge => ({ id: value.challenge_id, projectId: value.project_id, title: value.title, source: value.source, project: projects.find(item => item.id === value.project_id)?.name ?? value.project_id, category: value.category, description: value.description, points: value.score, status: value.status, attachments: value.attachment_ids.length, flagFormat: value.flag_format, attempts: null, sessionId: sessions.find(item => value.case_ids.includes(item.caseId) || item.challengeId === value.challenge_id)?.id ?? null, submission: t("api.challenge.submissionNotProjected"), environment: value.environment === "test" ? "test" : "production", caseIds: value.case_ids, revision: value.revision, externalId: value.external_id });
const mapCase = (value: CaseDto): CaseSummary => ({ id: value.id, name: value.name, projectId: value.project_id, challengeId: value.challenge_id, environment: value.environment === "test" ? "test" : "production" });
const mapCandidate = (value: CandidateFlagDto): CandidateFlag => ({ id: value.id, flag: value.flag, body: value.body, status: value.status, directVerified: value.direct_verified, sourceFactId: value.source_fact_id, derivations: value.derivations.map(item => ({ sourceFactId: item.source_fact_id, relation: item.relation, confidence: item.confidence, detail: item.detail })) });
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
    model: session?.usage.model ?? session?.usage.model_profile_id ?? t("api.model.notReported"),
    turns: session?.turn_count ?? null,
    tokens: session?.usage.total_tokens ?? null,
    duration: elapsedMs === null ? t("tasks.duration.notEnoughTimestamps") : formatElapsedLabel(elapsedMs),
    updatedAt: dateLabel(value.updated_at),
    canPause: detail?.can_pause ?? false,
    canResume: detail?.can_resume ?? false,
    canCancel: detail?.can_cancel ?? false,
    canRetry: detail?.can_retry ?? false,
    canPauseKnown: detail !== null,
    lastTurnStatus: session?.last_turn_status ?? null,
  };
}
/** Turn usage is the runtime's own accounting; a missing field stays missing. */
function mapTurnUsage(usage: Record<string, unknown>): TurnUsage {
  const number = (value: unknown): number | null => (typeof value === "number" ? value : null);
  const text = (value: unknown): string | null => (typeof value === "string" ? value : null);
  return { totalTokens: number(usage.total_tokens), inputTokens: number(usage.input_tokens), outputTokens: number(usage.output_tokens), model: text(usage.model), provider: text(usage.provider) };
}
const mapTurn = (value: TurnDto): Turn => ({ id: value.id, taskId: value.task_id, sessionId: value.session_id, turnNo: value.turn_no, role: value.role, inputSummary: value.input_summary, status: value.status, finishReason: value.finish_reason, cancelRequested: Boolean(value.cancel_requested_at), llmCallId: value.llm_call_id, toolRunIds: value.tool_run_ids, createdAt: value.created_at ? dateLabel(value.created_at) : null, usage: mapTurnUsage(value.usage ?? {}) });
const mapTurnMessage = (value: TurnMessageDto): TurnMessage => ({ id: value.id, turnId: value.turn_id, seq: value.seq, role: value.role, content: value.content, truncated: value.truncated, createdAt: dateLabel(value.created_at) });
const mapToolRun = (value: ToolRunDto): ToolRunDetail => {
  const result = value.result ?? {};
  return {
    id: value.id,
    caseId: value.case_id,
    taskId: value.task_id,
    tool: value.tool,
    action: value.action,
    status: value.status,
    requestSha: value.request_sha256,
    elapsedMs: value.elapsed_ms,
    summary: typeof result.summary === "string" ? result.summary : "",
    error: value.error ? failureText(value.error) : null,
    truncated: result.truncated === true,
    originalSize: typeof result.original_size === "number" ? result.original_size : 0,
  };
};
const mapReport = (value: ReportDto, task?: Task): Report => ({ id: value.id, caseId: value.case_id, taskId: value.task_id, title: value.title, challengeId: value.challenge_id ?? task?.challengeId ?? null, sessionId: value.session_id ?? task?.sessionId ?? "", version: value.version, updatedAt: dateLabel(value.updated_at), status: value.status, generationMode: value.generation_mode, attemptCount: value.attempt_count, error: undefined, failure: value.failure ?? undefined, evidenceIds: value.evidence_ids, toolRunIds: [], candidateFlag: null, content: "" });
const mapEvidence = (value: EvidenceDto, caseId: string): Evidence => ({ id: value.id, challengeId: caseId, caseId, artifactId: value.artifact_id, type: "artifact", title: value.locator, locator: value.locator, summary: value.note, source: t("api.evidence.sourceNotProjected"), toolRunId: "", sessionId: "", confidence: confidence(value.confidence), createdAt: dateLabel(value.created_at), content: "" });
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
      title: detail?.title ?? t("api.sessionTitle", { id: value.id }),
      titleIsOperatorSet: Boolean(detail?.title),
      projectId: value.project_id,
      challengeId: value.challenge_id,
      caseId: value.case_id,
      taskId: value.task_id,
      updatedAt: dateLabel(value.updated_at),
      status: detail?.status ?? value.status,
      model: detail?.usage.model ?? detail?.usage.model_profile_id ?? t("api.model.notReportedYet"),
      agent: value.role,
      tokens: detail?.usage.total_tokens ?? null,
      turnCount: detail?.turn_count ?? 0,
      lastTurnStatus: detail?.last_turn_status ?? null,
      lastFinishReason: detail?.last_finish_reason ?? null,
      inputTokens: detail?.usage.input_tokens ?? null,
      outputTokens: detail?.usage.output_tokens ?? null,
      callCount: detail?.usage.call_count ?? null,
      provider: detail?.usage.provider ?? null,
      modelProfileId: detail?.usage.model_profile_id ?? null,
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
    if (value.artifact_id) { try { report.content = await reportContent(value.id, signal); } catch (error) { report.contentError = error; } }
    return report;
  }));
  const evidence = await Promise.all(evidenceDtos.map(async value => {
    const item = mapEvidence(value, value.case_id);
    try { item.content = await artifactContent(value.case_id, value.artifact_id, signal); } catch (error) { item.contentError = error; }
    return item;
  }));
  const models: ModelProfile[] = modelDtos.map((value: ModelProfileDto) => ({
    id: value.id, name: value.name, provider: value.provider, baseUrl: value.base_url, model: value.model,
    credentialHint: value.credential_hint ?? (value.credential_configured ? t("models.credentialConfigured") : t("models.noCredential")),
    contextWindow: value.context_window, maxTokens: value.max_tokens, reasoning: reasoning(value.reasoning_effort),
    format: value.format === "anthropic" || value.format === "openai-responses" ? value.format : "openai",
    thinkingType: value.thinking_type === "disabled" ? "disabled" : "enabled",
    requestTimeout: value.request_timeout_seconds ?? 600,
    timeout: value.idle_timeout_seconds, retries: value.max_retries,
    rateLimit: value.rate_limit_per_minute ?? null, ratePerSecond: value.rate_per_second ?? null,
    proxy: value.proxy ?? "", scope: value.scope === "project" ? "project" : "global", projectId: value.project_id ?? "",
    isDefault: value.is_default === true, enabled: value.enabled,
    status: value.status === "healthy" || value.status === "degraded" || value.status === "failing" ? value.status : "unknown",
    revision: value.revision, lastError: value.last_error ?? undefined,
    checkedAt: value.checked_at ? dateLabel(value.checked_at) : null, latencyMs: value.latency_ms ?? null,
    cooldownUntil: value.cooldown_until ? dateLabel(value.cooldown_until) : null,
  }));
  const mcp: McpServer[] = mcpDtos.map((value: McpServerDto) => ({ id: value.id, name: value.name, transport: transport(value.transport), endpoint: value.url ?? (value.command_configured ? t("api.mcp.commandConfigured") : t("api.mcp.noCommandConfigured")), enabled: value.enabled, status: value.status === "healthy" || value.status === "degraded" || value.status === "failing" ? value.status : "unknown", tools: [], calls: null, failureRate: null, revision: value.revision, commandConfigured: value.command_configured, lastError: value.last_error ?? undefined, checkedAt: value.checked_at ? dateLabel(value.checked_at) : null, latencyMs: value.latency_ms ?? null }));
  const agents: AgentProfile[] = agentDtos.map((value: AgentProfileDto) => ({ id: value.id, name: value.name, role: value.role, description: t("api.agent.backendProfile"), modelId: value.model_profile_id, prompt: value.system_prompt, tools: value.tool_allowlist, tokenBudget: value.budget_tokens, timeout: value.timeout_seconds, concurrency: value.max_concurrency, subagents: value.max_children, readonly: permission(value.permission_mode) === "read_only", version: value.revision, revision: value.revision, enabled: value.enabled }));
  const tools: WorkbenchData["tools"] = [...new Map(runDtos.map(run => [run.tool, run])).values()].map(run => ({ id: run.id, name: run.tool, category: run.action, description: t("api.tool.observedOnly"), status: run.status, source: "native", calls: null, successRate: null, allowlisted: false }));
  const settingsResult = await getSettings(WORKBENCH_ENVIRONMENT, signal).then(value => ({ value, error: undefined as unknown })).catch((cause: unknown) => ({ value: null, error: cause }));
  // The catalog is read here as well, because the Tools page is not always the
  // page being viewed and its availability is a fact about this backend.
  const catalogResult = await getToolCatalog(signal).then(value => ({ value, error: undefined as unknown })).catch((cause: unknown) => ({ value: null, error: cause }));
  const taskDetailFailures = taskDetails.find(value => value === null);
  const firstSession = sessionDtos[0];
  const turnsResult = firstSession
    ? await listSessionTurns(firstSession.id, signal).then(value => ({ value, error: undefined as unknown })).catch((cause: unknown) => ({ value: null, error: cause }))
    : { value: null, error: undefined };
  const capabilities = deriveCapabilities(observeCapabilities({
    taskFlagsObserved: taskDetails.some(value => value !== null),
    ...(taskDetailFailures === null && taskDtos.length > 0 && !taskDetails.some(value => value !== null) ? { taskFlagFailure: new WorkbenchApiError("task detail was not returned", 0, "client.unavailable", "") } : {}),
    settingsLoaded: settingsResult.value !== null,
    ...(settingsResult.error ? { settingsFailure: settingsResult.error } : {}),
    catalogLoaded: catalogResult.value !== null,
    ...(catalogResult.error ? { catalogFailure: catalogResult.error } : {}),
    turnsLoaded: turnsResult.value !== null,
    ...(firstSession && turnsResult.error ? { turnsFailure: turnsResult.error } : {}),
  }));
  return { projects, cases: cases.map(mapCase), sessions, messages: [], tasks, challenges: challengeDtos.map(value => mapChallenge(value, projects, sessions)), reports, evidence, models, mcp, agents, tools, toolRuns: runDtos.map(mapToolRun), settings: settingsResult.value === null ? null : { environment: settingsResult.value.environment === "test" ? "test" as const : "production" as const, revision: settingsResult.value.revision, values: settingsResult.value.values, fields: settingsResult.value.fields.map(field => ({ field: field.field, writable: field.writable, value: field.value, reason: field.reason, owner: field.owner })), updatedAt: dateLabel(settingsResult.value.updated_at) }, settingsError: settingsResult.error, dashboard, approvals: approvals.map(mapApproval), capabilities: [...DECLARED_BLOCKED.map(item => ({ ...item, available: false })), ...capabilities] };
}
const mapApproval = (value: ApprovalWireDto): WorkbenchData["approvals"][number] => ({ id: value.id, caseId: value.case_id, tool: value.tool, action: value.action, reason: `${value.arguments_summary} | ${value.reason}`, argumentsSha256: value.arguments_sha256, status: value.status === "approved" || value.status === "rejected" ? value.status : "pending" as const });
async function loadMock(): Promise<WorkbenchData> {
  const { workbenchApi: mock } = await import("./workbench-mock");
  const value = await mock.load();
  const projectNames = [...new Set(value.challenges.map(challenge => challenge.project))];
  const projects: Project[] = projectNames.map((name, index) => ({ id: `mock-project-${index + 1}`, name, description: t("api.local.project"), status: "active", environment: "production", revision: 0, createdAt: t("api.local.sample"), updatedAt: t("api.local.sample"), defaultModelId: null, defaultAgentId: null }));
  const projectIdFor = (name: string) => projects.find(project => project.name === name)?.id ?? projects[0]?.id ?? "mock-project-1";
  return {
    projects,
    // The explicit mock has no Cases, so "new conversation" reports that the
    // backend (which this mode is not) is absent rather than faking a task.
    cases: [],
    sessions: value.sessions.map(session => { const challenge = value.challenges.find(item => item.id === session.challengeId); return {...session, projectId: projectIdFor(challenge?.project ?? t("api.local.projectName")), caseId: session.challengeId, taskId: "", turnCount: 0, lastTurnStatus: null, lastFinishReason: null, titleIsOperatorSet: false, inputTokens: null, outputTokens: null, callCount: null, provider: null, modelProfileId: null}; }),
    messages: value.messages.map(message => ({...message, approval: message.approval ? {...message.approval, caseId: "", argumentsSha256: "test-only"} : undefined})),
    tasks: value.tasks.map(task => { const challenge = value.challenges.find(item => item.id === task.challengeId); return {...task, projectId: projectIdFor(challenge?.project ?? t("api.local.projectName")), caseId: task.challengeId, turns: null, canPause: false, canResume: false, canCancel: false, canRetry: false, canPauseKnown: false, lastTurnStatus: null}; }),
    challenges: value.challenges.map(challenge => ({...challenge, projectId: projectIdFor(challenge.project), description: t("api.local.challengeDescription"), caseIds: [challenge.id], revision: 0, externalId: null, environment: challenge.environment === "test" ? "test" : "production"})),
    reports: value.reports.map(report => ({...report, caseId: report.challengeId, taskId: "", generationMode: "deterministic_fallback", attemptCount: 1, status: report.status === "ready" ? "completed" : report.status === "generating" ? "running" : report.status})),
    evidence: value.evidence.map(item => ({...item, caseId: item.challengeId, artifactId: item.id})),
    models: value.models.map(model => ({...model, format: model.provider.toLowerCase().includes("anthropic") ? "anthropic" as const : "openai" as const, thinkingType: "enabled" as const, requestTimeout: 600, rateLimit: null, ratePerSecond: null, proxy: "", scope: "global" as const, projectId: "", cooldownUntil: null, enabled: true, status: "unknown" as const, revision: 0})),
    mcp: value.mcp.map(server => ({...server, status: "unknown", revision: 0, commandConfigured: server.transport === "stdio"})),
    agents: value.agents.map(agent => ({...agent, revision: agent.version, enabled: true})),
    tools: value.tools, toolRuns: [], settings: null, dashboard: null, approvals: [], capabilities: []
  };
}
export const workbenchApi = {
  load: import.meta.env.VITE_WORKBENCH_DATA_MODE === "mock" ? loadMock : loadRemote,
  subscribe: subscribeWorkbench,
  sendMessage: (taskId: string, userRequest: string, idempotencyKey?: string, sessionId?: string): Promise<Turn> => sendMessage(taskId, userRequest, sessionId, idempotencyKey ? { idempotencyKey } : undefined).then(mapTurn),
  taskControl: (taskId: string, action: TaskControl, idempotencyKey?: string) => controlTask(taskId, action, idempotencyKey ? { idempotencyKey } : undefined),
  /** "New conversation" = a new Task; its Session appears with the first turn. */
  createTask: (caseId: string, goal: string, idempotencyKey: string): Promise<{ id: string; caseId: string; goal: string; status: string }> =>
    createTask(caseId, goal, { idempotencyKey }).then(task => ({ id: task.id, caseId: task.case_id, goal: task.goal, status: task.status })),
  cancelTurn: (turnId: string, idempotencyKey?: string): Promise<Turn> => cancelTurn(turnId, idempotencyKey ? { idempotencyKey } : undefined).then(mapTurn),
  listSessionTurns: (sessionId: string, signal?: AbortSignal): Promise<Turn[]> => listSessionTurns(sessionId, signal).then(turns => turns.map(mapTurn)),
  listTurnMessages: (turnId: string, signal?: AbortSignal): Promise<TurnMessage[]> => listTurnMessages(turnId, signal).then(messages => messages.map(mapTurnMessage)),
  renameSession: (sessionId: string, title: string, idempotencyKey?: string) => renameSession(sessionId, title, idempotencyKey ? { idempotencyKey } : undefined),
  saveSettings: (values: Record<string, number>, expectedRevision: number, idempotencyKey?: string) => saveSettings(values, expectedRevision, WORKBENCH_ENVIRONMENT, idempotencyKey ? { idempotencyKey } : undefined),
  /** Core's ledger for one challenge: candidates with grounding, plus submissions. */
  getFlagLedger: (challengeId: string, signal?: AbortSignal): Promise<FlagLedger> => getFlagLedger(challengeId, signal).then(ledger => ({ challengeId: ledger.challenge_id, candidates: ledger.candidates.map(mapCandidate), submissions: ledger.submissions.map(row => ({ id: row.id, flag: row.flag, status: row.status, score: row.score })) })),
  /** Phase 4A: every write is core's, and every caller sends one key per intent. */
  createCandidate: (challengeId: string, request: { source_fact_id: number; flag: string; body: string }, idempotencyKey: string): Promise<CandidateFlag> =>
    createCandidate(challengeId, request, { idempotencyKey }).then(mapCandidate),
  groundCandidate: (challengeId: string, candidateId: number, idempotencyKey: string): Promise<{ grounded: boolean; status: string; candidate: CandidateFlag }> =>
    groundCandidate(challengeId, candidateId, { idempotencyKey }).then(result => ({ grounded: result.grounded, status: result.status, candidate: mapCandidate(result.candidate) })),
  rejectCandidate: (challengeId: string, candidateId: number, reason: string, idempotencyKey: string): Promise<CandidateFlag> =>
    rejectCandidate(challengeId, candidateId, reason, { idempotencyKey }).then(mapCandidate),
  submitFlag: (challengeId: string, candidateId: number, idempotencyKey: string): Promise<FlagSubmission> =>
    submitFlag(challengeId, candidateId, { idempotencyKey }).then(row => ({ id: row.id, flag: row.flag, status: row.status, score: row.score })),
  /** Import a Challenge bundle: the route takes base64 file contents, not multipart. */
  importBundle: (request: Parameters<typeof importBundle>[0], idempotencyKey?: string) => importBundle(request, idempotencyKey ? { idempotencyKey } : undefined),
  reopenChallenge: (challengeId: string, reason: string, source: string, expectedRevision: number, idempotencyKey: string) => reopenChallenge(challengeId, reason, source, expectedRevision, { idempotencyKey }),
  saveModel, testModel, listProfileModels, saveMcp, discoverMcp, saveAgent, validateAgent, retryReport, createReport,
  // The decision is bound to the reviewed arguments, so it takes the hash the
  // approval was listed with rather than an id alone.
  decideApproval: (approval: { id: string; argumentsSha256: string }, decision: "approved" | "rejected") => decideApproval(approval.id, decision, approval.argumentsSha256).then(() => undefined),
  /** The governed catalog, which is declaration rather than observed run. */
  listToolDefinitions,
  /**
   * Phase 4B: review is bound to the schema by its etag; execution is core's.
   * Both are pass-throughs: the page never makes up a review state or a result.
   */
  getMcpTool: getMcpToolDefinition,
  decideMcpTool: (definitionId: string, decision: "approved" | "rejected", reason: string, etag: string, idempotencyKey: string) =>
    decideMcpTool(definitionId, decision, reason, etag, idempotencyKey),
  callMcpTool,
  getGlobalAudit,
  getModelResolution,
  putTaskModelOverride: (taskId: string, overrides: ModelOverrideFields, idempotencyKey?: string) => putModelOverride("task", taskId, overrides, idempotencyKey),
  putSessionModelOverride: (sessionId: string, overrides: ModelOverrideFields, idempotencyKey?: string) => putModelOverride("session", sessionId, overrides, idempotencyKey),
  deleteTaskModelOverride: (taskId: string, idempotencyKey?: string) => deleteModelOverride("task", taskId, idempotencyKey),
  deleteSessionModelOverride: (sessionId: string, idempotencyKey?: string) => deleteModelOverride("session", sessionId, idempotencyKey),
  saveProjectDefaultModel,
};
export type { StreamEvent, StreamState };
export type { ModelOverrideFields, ModelResolutionDto, ModelResolutionQuery };
export { jsonText };

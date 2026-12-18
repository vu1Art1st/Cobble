import type {
  CobbleTurnRequest,
  CobbleTurnResponse,
  ApiErrorEnvelope,
  Approval,
  ApprovalDecisionRequest,
  ApprovalListResponse,
  Artifact,
  ArtifactListResponse,
  ArtifactView,
  AuditExportResponse,
  AuditVerification,
  Case,
  CaseListResponse,
  ContextSummaryListResponse,
  Evidence,
  EvidenceListResponse,
  EvidenceSearchResponse,
  HarnessStatus,
  HealthResponse,
  Task,
  TaskCheckpoint,
  TaskCheckpointListResponse,
  TaskEvent,
  TaskFlagEvidenceRequest,
  TaskRecoveryResponse,
  TimelineResponse,
  ToolCallInvokeRequest,
  ToolCallResult,
  ToolRun,
  ToolRunListResponse,
} from "@/types/domain";

export class CobbleApiError extends Error {
  readonly code: string;
  readonly category: string;
  readonly requestId: string | null;

  constructor(params: {
    message: string;
    code: string;
    category: string;
    requestId?: string | null;
  }) {
    super(params.message);
    this.name = "CobbleApiError";
    this.code = params.code;
    this.category = params.category;
    this.requestId = params.requestId ?? null;
  }
}

const legacyApiBase = import.meta.env.VITE_CAIRN_API_BASE;
if (!import.meta.env.VITE_COBBLE_API_BASE && legacyApiBase) {
  console.warn("VITE_CAIRN_API_BASE is deprecated; set VITE_COBBLE_API_BASE instead.");
}
const API_BASE = import.meta.env.VITE_COBBLE_API_BASE ?? legacyApiBase ?? "";

export function apiPath(path: string): string {
  const normalized = path.startsWith("/") ? path : `/${path}`;
  return `${API_BASE}${normalized}`;
}

function query(params: Record<string, string | number | undefined | null>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== null && `${value}`.length > 0) {
      search.set(key, `${value}`);
    }
  }
  const value = search.toString();
  return value.length === 0 ? "" : `?${value}`;
}

async function readError(response: Response): Promise<CobbleApiError> {
  try {
    const payload = (await response.json()) as ApiErrorEnvelope;
    const error = payload.error;
    return new CobbleApiError({
      message: error.message,
      code: error.code,
      category: error.category,
      requestId: error.request_id,
    });
  } catch {
    return new CobbleApiError({
      message: `Cobble API request failed with HTTP ${response.status}`,
      code: "api.http_error",
      category: "api",
    });
  }
}

async function requestJson<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(apiPath(path), {
    ...init,
    headers: {
      Accept: "application/json",
      ...(init?.body === undefined ? {} : { "Content-Type": "application/json" }),
      ...init?.headers,
    },
  });
  if (!response.ok) {
    throw await readError(response);
  }
  return (await response.json()) as T;
}

async function requestVoid<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(apiPath(path), {
    ...init,
    headers: {
      Accept: "application/json",
      ...init?.headers,
    },
  });
  if (!response.ok) {
    throw await readError(response);
  }
  return (await response.json()) as T;
}

export function getHealth(): Promise<HealthResponse> {
  return requestJson<HealthResponse>("/api/v1/health");
}

export function listCases(): Promise<CaseListResponse> {
  return requestJson<CaseListResponse>("/api/v1/cases");
}

export function createCase(input: { name: string; scope: string }): Promise<Case> {
  return requestJson<Case>("/api/v1/cases", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function createTask(caseId: string, input: { goal: string }): Promise<Task> {
  return requestJson<Task>(`/api/v1/cases/${caseId}/tasks`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function getTask(taskId: string): Promise<Task> {
  return requestJson<Task>(`/api/v1/tasks/${taskId}`);
}

export function saveTaskFlagEvidence(
  taskId: string,
  input: TaskFlagEvidenceRequest,
): Promise<Evidence> {
  return requestJson<Evidence>(`/api/v1/tasks/${taskId}/flag-evidence`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function listTimeline(taskId: string, afterSeq = 0): Promise<TimelineResponse> {
  return requestJson<TimelineResponse>(
    `/api/v1/tasks/${taskId}/timeline${query({ after_seq: afterSeq, limit: 500 })}`,
  );
}

export function listEvidence(caseId: string): Promise<EvidenceListResponse> {
  return requestJson<EvidenceListResponse>(`/api/v1/evidence${query({ case_id: caseId })}`);
}

export function listArtifacts(caseId: string): Promise<ArtifactListResponse> {
  return requestJson<ArtifactListResponse>(
    `/api/v1/artifacts${query({ case_id: caseId, limit: 100 })}`,
  );
}

export async function ingestApk(caseId: string, file: File): Promise<Artifact> {
  const response = await fetch(
    apiPath(
      `/api/v1/cases/${caseId}/artifacts/apk${query({ filename: file.name })}`,
    ),
    {
      method: "POST",
      headers: {
        Accept: "application/json",
        "Content-Type": "application/vnd.android.package-archive",
      },
      body: await file.arrayBuffer(),
    },
  );
  if (!response.ok) {
    throw await readError(response);
  }
  return (await response.json()) as Artifact;
}

export function getEvidence(caseId: string, evidenceId: string): Promise<Evidence> {
  return requestJson<Evidence>(
    `/api/v1/evidence/${evidenceId}${query({ case_id: caseId })}`,
  );
}

export function searchEvidence(
  caseId: string,
  queryText: string,
  limit = 20,
): Promise<EvidenceSearchResponse> {
  return requestJson<EvidenceSearchResponse>(
    `/api/v1/evidence/search${query({ case_id: caseId, q: queryText, limit })}`,
  );
}

export async function getArtifactContent(
  caseId: string,
  artifactId: string,
): Promise<ArtifactView> {
  const response = await fetch(
    apiPath(`/api/v1/artifacts/${artifactId}/content${query({ case_id: caseId })}`),
    { headers: { Accept: "*/*" } },
  );
  if (!response.ok) {
    throw await readError(response);
  }
  return {
    artifact_id: artifactId,
    bytes: await response.arrayBuffer(),
    content_type: response.headers.get("Content-Type"),
    // ADR-0032: new header first, old header still accepted during the window.
    sha256: response.headers.get("X-Cobble-Artifact-SHA256") ?? response.headers.get("X-Cairn-Artifact-SHA256"),
  };
}

export function listApprovals(caseId: string): Promise<ApprovalListResponse> {
  return requestJson<ApprovalListResponse>(
    `/api/v1/approvals${query({ case_id: caseId })}`,
  );
}

export function decideApproval(
  approvalId: string,
  input: ApprovalDecisionRequest,
): Promise<Approval> {
  return requestJson<Approval>(`/api/v1/approvals/${approvalId}/decision`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function listToolRuns(caseId: string): Promise<ToolRunListResponse> {
  return requestJson<ToolRunListResponse>(
    `/api/v1/tool-runs${query({ case_id: caseId, limit: 100 })}`,
  );
}

export function getToolRun(runId: string): Promise<ToolRun> {
  return requestJson<ToolRun>(`/api/v1/tool-runs/${runId}`);
}

export function invokeTool(request: ToolCallInvokeRequest): Promise<ToolCallResult> {
  return requestJson<ToolCallResult>("/api/v1/tool-calls", {
    method: "POST",
    body: JSON.stringify(request),
  });
}

export function getHarnessStatus(): Promise<HarnessStatus> {
  return requestJson<HarnessStatus>("/api/v1/harness/status");
}

export function startHarness(): Promise<HarnessStatus> {
  return requestVoid<HarnessStatus>("/api/v1/harness/start", { method: "POST" });
}

export function restartHarness(): Promise<HarnessStatus> {
  return requestVoid<HarnessStatus>("/api/v1/harness/restart", { method: "POST" });
}

export function cancelHarness(): Promise<HarnessStatus> {
  return requestVoid<HarnessStatus>("/api/v1/harness/cancel", { method: "POST" });
}

export function runCobbleTurn(
  taskId: string,
  input: CobbleTurnRequest,
): Promise<CobbleTurnResponse> {
  return requestJson<CobbleTurnResponse>(`/api/v1/tasks/${taskId}/turns`, {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function createTaskCheckpoint(taskId: string): Promise<TaskCheckpoint> {
  return requestJson<TaskCheckpoint>(`/api/v1/tasks/${taskId}/checkpoints`, {
    method: "POST",
  });
}

export function listTaskCheckpoints(taskId: string): Promise<TaskCheckpointListResponse> {
  return requestJson<TaskCheckpointListResponse>(`/api/v1/tasks/${taskId}/checkpoints`);
}

export function recoverTask(taskId: string): Promise<TaskRecoveryResponse> {
  return requestJson<TaskRecoveryResponse>(`/api/v1/tasks/${taskId}/recover`, {
    method: "POST",
  });
}

export function wrapUpTask(taskId: string, userRequest: string): Promise<CobbleTurnResponse> {
  return requestJson<CobbleTurnResponse>(`/api/v1/tasks/${taskId}/wrap-up`, {
    method: "POST",
    body: JSON.stringify({ user_request: userRequest }),
  });
}

export function listContextSummaries(taskId: string): Promise<ContextSummaryListResponse> {
  return requestJson<ContextSummaryListResponse>(
    `/api/v1/tasks/${taskId}/context/summaries`,
  );
}

export function verifyAudit(caseId: string): Promise<AuditVerification> {
  return requestJson<AuditVerification>(`/api/v1/audit/cases/${caseId}/verify`);
}

export function exportAudit(caseId: string): Promise<AuditExportResponse> {
  return requestVoid<AuditExportResponse>(`/api/v1/audit/cases/${caseId}/exports`, {
    method: "POST",
  });
}

export async function* streamTaskEvents(
  taskId: string,
  afterSeq: number,
  signal: AbortSignal,
): AsyncGenerator<TaskEvent> {
  const response = await fetch(apiPath(`/api/v1/tasks/${taskId}/events`), {
    headers: {
      Accept: "text/event-stream",
      "Last-Event-ID": `${afterSeq}`,
    },
    signal,
  });
  if (!response.ok) {
    throw await readError(response);
  }
  if (response.body === null) {
    throw new CobbleApiError({
      message: "Cobble SSE response did not include a body",
      code: "event.stream_empty",
      category: "api",
    });
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  while (!signal.aborted) {
    const { value, done } = await reader.read();
    if (done) {
      break;
    }
    buffer += decoder.decode(value, { stream: true }).replace(/\r\n/g, "\n");
    let boundary = buffer.indexOf("\n\n");
    while (boundary >= 0) {
      const block = buffer.slice(0, boundary);
      buffer = buffer.slice(boundary + 2);
      const event = parseEventBlock(block);
      if (event !== null) {
        yield event;
      }
      boundary = buffer.indexOf("\n\n");
    }
  }
}

function parseEventBlock(block: string): TaskEvent | null {
  const dataLines: string[] = [];
  for (const line of block.split("\n")) {
    if (line.startsWith("data:")) {
      dataLines.push(line.slice(5).trimStart());
    }
  }
  if (dataLines.length === 0) {
    return null;
  }
  return JSON.parse(dataLines.join("\n")) as TaskEvent;
}

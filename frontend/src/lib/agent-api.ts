import { errorMessage } from "@/i18n";
import { WorkbenchApiError } from "./workbench/http";

const baseUrl = (import.meta.env.VITE_WORKBENCH_API_BASE_URL ?? "").replace(/\/$/, "");

export interface AgentSession {
  id: string;
  title: string;
  model_profile_id: string;
  status: string;
  agent_key: string;
  parent_session_id: string;
  root_session_id: string;
  depth: number;
  created_at: number;
  updated_at: number;
  turn_count?: number;
  tokens?: number;
  pinned_at?: number;
  restored_from?: AgentArchiveRestoredFrom;
}

export interface AgentRole {
  key: string;
  name: string;
  description: string;
  run_seconds: number;
  max_turns: number;
  default_model_profile_id: string;
  enabled: boolean;
  builtin: boolean;
}

export interface AgentOutcomeEvidenceRef {
  session_id?: string;
  id: string;
}

export interface AgentOutcome {
  id?: string;
  session_id?: string;
  run_id?: string;
  turn_id?: string;
  state: string;
  verification_level: string;
  summary: string;
  criterion: string;
  verification: string;
  evidence: AgentOutcomeEvidenceRef[];
  artifacts: string[];
  experiment_id?: string;
  baseline_evidence?: AgentOutcomeEvidenceRef | null;
  result_evidence?: AgentOutcomeEvidenceRef | null;
  acceptance_evidence?: AgentOutcomeEvidenceRef | null;
  created_at?: number;
  updated_at?: number;
}

export interface AgentResearchEntry {
  id: string;
  kind: string;
  summary: string;
  scope?: string;
  evidence_ids?: string[];
  created_at?: string;
}

export interface AgentResearchRun {
  status: string;
  objective: string;
  summary?: string;
  evidence_ids?: string[];
  blocker?: string;
  resume_when?: string;
  requests?: number;
  continuations?: number;
  idle_stops?: number;
  deadline?: string;
  role?: string;
}

export interface AgentResearchOverview {
  run?: AgentResearchRun;
  objective?: string;
  completion_criteria?: string[];
  next_steps?: string[];
  entries?: AgentResearchEntry[];
  revision?: number;
  records?: number;
  tool_observations?: number;
  more?: boolean;
  error?: string;
}

export interface AgentWorkflowOverview {
  root_session_id?: string;
  state?: string;
  model_calls_used?: number;
  model_call_budget?: number;
  deadline_at?: number;
  active_children?: number;
  total_children?: number;
  direct_children?: number;
  active_direct_children?: number;
  child_pending_approvals?: number;
}

export interface AgentChild {
  session_id: string;
  agent_key: string;
  title: string;
  state: string;
  task?: string;
  result?: string;
  error?: string;
  outcome?: AgentOutcome | null;
  delivered: boolean;
  pending_approvals: number;
  pending_approval_ids?: string[];
  last_activity?: string;
  updated_at: number;
  depth: number;
}

export interface AgentModelHealthInfo {
  profile_id: string;
  state: string;
  consecutive_failures: number;
  hard_failure: boolean;
  cooldown_until: number;
  last_error_class: string;
  last_error: string;
  last_attempt_at: number;
  last_success_at: number;
  latency_ms: number;
  updated_at: number;
}

export interface AgentModelProfile {
  id: string;
  name: string;
  format: string;
  base_url: string;
  model: string;
  is_default: boolean;
  configured: boolean;
  has_api_key: boolean;
  fake: boolean;
  context_window?: number;
  max_tokens?: number;
  reasoning_effort?: string;
  thinking_type?: string;
  request_timeout_ms?: number;
  max_retries?: number;
  retry_interval_ms?: number;
  proxy?: string;
  priority?: number;
  pool_enabled?: boolean;
  enabled?: boolean;
  rate_limit_per_sec?: number;
  rate_limit_per_min?: number;
  session_header_key?: string;
  cache_enabled?: boolean;
  credential_ref?: string;
  health?: AgentModelHealthInfo;
  verified_efforts?: string[];
}

export interface AgentModelProfilePayload {
  id?: string;
  name?: string;
  format?: string;
  base_url?: string;
  model?: string;
  secret_name?: string;
  api_key?: string;
  clear_api_key?: boolean;
  is_default?: boolean;
  context_window?: number;
  max_tokens?: number;
  reasoning_effort?: string;
  thinking_type?: string;
  request_timeout_ms?: number;
  max_retries?: number;
  retry_interval_ms?: number;
  proxy?: string;
  priority?: number;
  pool_enabled?: boolean;
  enabled?: boolean;
  rate_limit_per_sec?: number;
  rate_limit_per_min?: number;
  session_header_key?: string;
  cache_enabled?: boolean;
}

export interface AgentModelUsage {
  id: number;
  session_id: string;
  run_id: string;
  profile_id: string;
  model: string;
  attempt: number;
  status: string;
  error_class: string;
  transferred_from: string;
  started_at: number;
  ended_at: number;
  latency_ms: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  reasoning_tokens: number;
  request_chars: number;
  response_chars: number;
  created_at: number;
}

export interface AgentModelUsageTotals {
  profile_id: string;
  calls: number;
  failures: number;
  transfers: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  reasoning_tokens: number;
}

export interface AgentSideQuestion {
  id: string;
  session_id: string;
  approval_id: string;
  run_id: string;
  question: string;
  answer: string;
  status: string;
  error: string;
  model: string;
  usage: Record<string, number>;
  created_at: number;
  updated_at: number;
  completed_at: number;
}

export interface AgentArchive {
  id: string;
  session_id: string;
  root_session_id: string;
  reason: string;
  filename: string;
  size_bytes: number;
  sha256: string;
  item_count: number;
  created_at: number;
}

export interface AgentArchiveRestoredFrom {
  archive_id: string;
  source_session_id: string;
  source_root_session_id: string;
  archive_format: string;
  archive_sha256: string;
  archived_at: number;
  restored_at: number;
  restored_by: string;
  restored_session_id: string;
}

export interface AgentArchiveRestoreResearch {
  restored: boolean;
  source: string;
  objective_restored: boolean;
  entries_restored: number;
  entries_skipped: number;
  observations_archived: number;
  observations_restored: number;
  completion_criteria_restored?: number;
  next_steps_restored?: number;
  skipped_entries: Array<Record<string, unknown>>;
  error?: string;
  note?: string;
}

export interface AgentArchiveRestoreReport {
  format: string;
  archive_format: string;
  restored_at: number;
  title: string;
  agent_key: string;
  model_profile_id: string;
  files_restored: number;
  bytes_restored: number;
  files: string[];
  path_mappings: Array<{ from: string; to: string }>;
  messages_restored: number;
  messages_skipped: number;
  events_restored: number;
  events_synthesized: number;
  events_skipped: number;
  runs_closed: number;
  turns_archived: number;
  tool_runs_archived: number;
  usage_archived: Record<string, unknown>;
  outcome_restored: boolean;
  research: AgentArchiveRestoreResearch;
  transcript_available: boolean;
  transcript_internal_restored: boolean;
  skipped: Array<{ path: string; reason: string }>;
  warnings: string[];
  unavailable: string[];
  notes: string[];
  limits: Record<string, number>;
}

export interface AgentArchiveRestoreResult {
  session: AgentSession;
  restored_from: AgentArchiveRestoredFrom;
  restore: AgentArchiveRestoreReport;
}

export interface AgentArchiveRestoreInfo {
  session_id: string;
  restored: boolean;
  restored_from?: AgentArchiveRestoredFrom;
  report?: AgentArchiveRestoreReport;
}

export interface AgentAttachment {
  id: string;
  name: string;
  original_name?: string;
  size: number;
  path: string;
  sha256?: string;
}

export interface AgentTurn {
  id: string;
  session_id: string;
  seq: number;
  user_input: string;
  attachments: AgentAttachment[];
  status: string;
  run_id: string;
  model: string;
  usage: Record<string, number>;
  error: string;
  created_at: number;
  updated_at: number;
}

export interface AgentMessage {
  id: number;
  session_id: string;
  turn_id: string;
  run_id: string;
  role: string;
  blocks: Array<Record<string, unknown>>;
  usage: Record<string, number>;
  created_at: number;
}

export interface AgentEvent {
  seq: number;
  type: string;
  session_id: string;
  run_id: string;
  turn_id: string;
  payload: Record<string, any>;
  created_at: number;
}

export interface AgentToolRun {
  id: string;
  session_id: string;
  run_id: string;
  turn_id: string;
  tool_use_id: string;
  tool_name: string;
  input: unknown;
  output?: string;
  output_preview?: string;
  status: string;
  policy: string;
  approval_id: string;
  lease_id: string;
  artifact_id: string;
  evidence_id: string;
  exit_code: number;
  duration_ms: number;
  bytes_out: number;
  sha256: string;
  error: string;
  created_at: number;
  updated_at: number;
  evidence?: { id: string; kind: string; summary: string; sha256: string; artifact_id: string; content: string };
}

export interface AgentApproval {
  id: string;
  session_id: string;
  run_id: string;
  tool_run_id: string;
  tool_name: string;
  input: unknown;
  input_sha256: string;
  summary: string;
  status: "pending" | "approved" | "rejected" | "expired" | string;
  decided_by: string;
  decision_note: string;
  risk?: string;
  rule?: string;
  detail?: unknown;
  created_at: number;
  decided_at: number;
  expires_at: number;
}

export interface AgentFile {
  path: string;
  kind: string;
  size: number;
  modified_at: number;
  session_id?: string;
  session_role?: string;
}

export interface AgentFileContent {
  path: string;
  size: number;
  truncated: boolean;
  binary: boolean;
  content: string;
  sha256: string;
}

export interface AgentOverview {
  session: AgentSession;
  running: boolean;
  latest_run: {
    id: string;
    status: string;
    terminal_reason: string;
    error: string;
    model: string;
    turns: number;
    usage: Record<string, number>;
    started_at: number;
    ended_at: number;
  } | null;
  usage: Record<string, number>;
  duration_ms: number;
  tool_calls: number;
  pending_approvals: number;
  evidence_count: number;
  turns: number;
  agent_key?: string;
  role?: { key: string; name: string; description: string; run_seconds: number; max_turns: number };
  research?: AgentResearchOverview;
  latest_outcome?: AgentOutcome | null;
  workflow?: AgentWorkflowOverview;
}

interface AgentErrorEnvelope {
  error?: { code?: unknown; message?: unknown; hint?: unknown; request_id?: unknown };
}

async function agentFetch(path: string, init: RequestInit = {}, signal?: AbortSignal): Promise<Response> {
  try {
    return await fetch(`${baseUrl}/api/v1/agent${path}`, {
      ...init,
      signal,
      headers: {
        Accept: "application/json",
        ...(init.body && !(init.body instanceof FormData) ? { "Content-Type": "application/json" } : {}),
        ...(init.headers ?? {}),
      },
    });
  } catch (cause) {
    throw new WorkbenchApiError(
      errorMessage("agent.core_unavailable"),
      0,
      "agent.core_unavailable",
      "",
      cause instanceof Error ? cause.message : undefined,
    );
  }
}

export async function agentJson<T>(path: string, init: RequestInit = {}, signal?: AbortSignal): Promise<T> {
  const response = await agentFetch(path, init, signal);
  if (response.ok) {
    if (response.status === 204) return undefined as T;
    return (await response.json()) as T;
  }
  let envelope: AgentErrorEnvelope = {};
  try {
    envelope = (await response.json()) as AgentErrorEnvelope;
  } catch {
    // The proxy or a reverse proxy may answer with a non-JSON body.
  }
  const error = envelope.error ?? {};
  throw new WorkbenchApiError(
    typeof error.message === "string" ? error.message : `HTTP ${response.status}`,
    response.status,
    typeof error.code === "string" ? error.code : `http.${response.status}`,
    typeof error.request_id === "string" ? error.request_id : response.headers.get("X-Request-ID") ?? "",
    typeof error.hint === "string" ? error.hint : undefined,
  );
}

const jsonBody = (value: unknown): RequestInit => ({ body: JSON.stringify(value) });

export const agentApi = {
  listModels: (signal?: AbortSignal) => agentJson<{ profiles: AgentModelProfile[] }>("/models", {}, signal).then(r => r.profiles),
  listRoles: (signal?: AbortSignal) => agentJson<{ roles: AgentRole[] }>("/roles", {}, signal).then(r => r.roles),
  listSessions: (signal?: AbortSignal) => agentJson<{ sessions: AgentSession[] }>("/sessions", {}, signal).then(r => r.sessions),
  createSession: (body: { title?: string; model_profile_id?: string; agent_key?: string }, signal?: AbortSignal) =>
    agentJson<{ session: AgentSession }>("/sessions", { method: "POST", ...jsonBody(body) }, signal).then(r => r.session),
  getSession: (id: string, signal?: AbortSignal) =>
    agentJson<{ session: AgentSession; running: boolean }>(`/sessions/${encodeURIComponent(id)}`, {}, signal),
  updateSession: (id: string, body: { title?: string; model_profile_id?: string }, signal?: AbortSignal) =>
    agentJson<{ session: AgentSession }>(`/sessions/${encodeURIComponent(id)}`, { method: "PATCH", ...jsonBody(body) }, signal).then(r => r.session),
  deleteSession: (id: string) =>
    agentJson<{ deleted: boolean }>(`/sessions/${encodeURIComponent(id)}`, { method: "DELETE" }),
  sendMessage: (
    id: string,
    body: { content: string; idempotency_key?: string; attachments?: Array<{ id: string; name?: string }>; interrupt?: boolean; model_profile_id?: string },
    signal?: AbortSignal,
  ) => agentJson<{ session_id: string; run_id: string; turn: AgentTurn }>(`/sessions/${encodeURIComponent(id)}/messages`, { method: "POST", ...jsonBody(body) }, signal),
  stopSession: (id: string) =>
    agentJson<{ session_id: string; run_id: string; stopping: boolean }>(`/sessions/${encodeURIComponent(id)}/stop`, { method: "POST" }),
  listTurns: (id: string, signal?: AbortSignal) =>
    agentJson<{ turns: AgentTurn[] }>(`/sessions/${encodeURIComponent(id)}/turns`, {}, signal).then(r => r.turns),
  listMessages: (id: string, afterId = 0, limit = 500, signal?: AbortSignal) =>
    agentJson<{ messages: AgentMessage[]; next_after_id: number }>(`/sessions/${encodeURIComponent(id)}/messages?after_id=${afterId}&limit=${limit}`, {}, signal),
  listEvents: (id: string, afterSeq = 0, limit = 1000, signal?: AbortSignal) =>
    agentJson<{ events: AgentEvent[]; next_seq: number }>(`/sessions/${encodeURIComponent(id)}/events?after_seq=${afterSeq}&limit=${limit}`, {}, signal),
  listToolRuns: (id: string, signal?: AbortSignal) =>
    agentJson<{ tool_runs: AgentToolRun[] }>(`/sessions/${encodeURIComponent(id)}/tool-runs`, {}, signal).then(r => r.tool_runs),
  getToolRun: (sessionId: string, runId: string, signal?: AbortSignal) =>
    agentJson<{ tool_run: AgentToolRun }>(`/sessions/${encodeURIComponent(sessionId)}/tool-runs/${encodeURIComponent(runId)}`, {}, signal).then(r => r.tool_run),
  listApprovals: (id: string, signal?: AbortSignal) =>
    agentJson<{ approvals: AgentApproval[] }>(`/sessions/${encodeURIComponent(id)}/approvals`, {}, signal).then(r => r.approvals),
  decideApproval: (approvalId: string, decision: "approve" | "reject", note = "") =>
    agentJson<{ approval: AgentApproval }>(`/approvals/${encodeURIComponent(approvalId)}/decision`, { method: "POST", ...jsonBody({ decision, note }) }),
  listFiles: (id: string, includeChildren = false, signal?: AbortSignal) =>
    agentJson<{ files: AgentFile[] }>(`/sessions/${encodeURIComponent(id)}/files${includeChildren ? "?include_children=1" : ""}`, {}, signal).then(r => r.files),
  listChildren: (id: string, signal?: AbortSignal) =>
    agentJson<{ children: AgentChild[] }>(`/sessions/${encodeURIComponent(id)}/children`, {}, signal).then(r => r.children),
  cancelChild: (id: string, childId: string) =>
    agentJson<{ child_session_id: string; run_id: string; stopping: boolean }>(`/sessions/${encodeURIComponent(id)}/children/${encodeURIComponent(childId)}/cancel`, { method: "POST" }),
  getFileContent: (id: string, path: string, signal?: AbortSignal) =>
    agentJson<AgentFileContent>(`/sessions/${encodeURIComponent(id)}/files/content?path=${encodeURIComponent(path)}`, {}, signal),
  uploadFiles: async (id: string, files: File[], signal?: AbortSignal): Promise<AgentAttachment[]> => {
    const form = new FormData();
    for (const file of files) form.append("files", file, file.name);
    const result = await agentJson<{ uploads: AgentAttachment[] }>(`/sessions/${encodeURIComponent(id)}/uploads`, { method: "POST", body: form }, signal);
    return result.uploads;
  },
  getOverview: (id: string, signal?: AbortSignal) =>
    agentJson<AgentOverview>(`/sessions/${encodeURIComponent(id)}/overview`, {}, signal),
  fileDownloadUrl: (id: string, path: string) =>
    `${baseUrl}/api/v1/agent/sessions/${encodeURIComponent(id)}/files/download?path=${encodeURIComponent(path)}`,
  health: (signal?: AbortSignal) => agentJson<{ status: string }>("/health", {}, signal),
  pinSession: (id: string, pinned: boolean) =>
    agentJson<{ session: AgentSession }>(`/sessions/${encodeURIComponent(id)}/pin`, { method: "POST", ...jsonBody({ pinned }) }).then(r => r.session),
  listSideQuestions: (id: string, signal?: AbortSignal) =>
    agentJson<{ side_questions: AgentSideQuestion[] }>(`/sessions/${encodeURIComponent(id)}/side-questions`, {}, signal).then(r => r.side_questions),
  askSideQuestion: (id: string, body: { question: string; approval_id?: string }) =>
    agentJson<{ side_question: AgentSideQuestion }>(`/sessions/${encodeURIComponent(id)}/side-questions`, { method: "POST", ...jsonBody(body) }).then(r => r.side_question),
  cancelSideQuestion: (questionId: string) =>
    agentJson<{ cancel_requested: boolean; side_question: AgentSideQuestion }>(`/side-questions/${encodeURIComponent(questionId)}/cancel`, { method: "POST" }),
  clearSideQuestions: (id: string) =>
    agentJson<{ cleared: boolean }>(`/sessions/${encodeURIComponent(id)}/side-questions`, { method: "DELETE" }),
  listArchives: (sessionId = "", signal?: AbortSignal) =>
    agentJson<{ archives: AgentArchive[] }>(`/archives${sessionId ? `?session_id=${encodeURIComponent(sessionId)}` : ""}`, {}, signal).then(r => r.archives),
  createArchive: (id: string, reason = "explicit") =>
    agentJson<{ archive: AgentArchive }>(`/sessions/${encodeURIComponent(id)}/archive`, { method: "POST", ...jsonBody({ reason }) }).then(r => r.archive),
  deleteArchive: (archiveId: string) =>
    agentJson<{ deleted: boolean }>(`/archives/${encodeURIComponent(archiveId)}`, { method: "DELETE" }),
  cleanupArchives: (retainSeconds = 0) =>
    agentJson<{ deleted: number }>("/archives/cleanup", { method: "POST", ...jsonBody({ retain_seconds: retainSeconds }) }),
  archiveDownloadUrl: (archiveId: string) => `${baseUrl}/api/v1/agent/archives/${encodeURIComponent(archiveId)}/download`,
  restoreAgentArchive: (archiveId: string, body: { title?: string; agent_key?: string } = {}, signal?: AbortSignal) =>
    agentJson<AgentArchiveRestoreResult>(`/archives/${encodeURIComponent(archiveId)}/restore`, { method: "POST", ...jsonBody(body) }, signal),
  getSessionRestore: (id: string, signal?: AbortSignal) =>
    agentJson<AgentArchiveRestoreInfo>(`/sessions/${encodeURIComponent(id)}/restore`, {}, signal),
  createModelProfile: (body: AgentModelProfilePayload) =>
    agentJson<{ profile: AgentModelProfile }>("/model-profiles", { method: "POST", ...jsonBody(body) }).then(r => r.profile),
  updateModelProfile: (id: string, body: AgentModelProfilePayload) =>
    agentJson<{ profile: AgentModelProfile }>(`/model-profiles/${encodeURIComponent(id)}`, { method: "PATCH", ...jsonBody(body) }).then(r => r.profile),
  deleteModelProfile: (id: string) =>
    agentJson<{ deleted: boolean }>(`/model-profiles/${encodeURIComponent(id)}`, { method: "DELETE" }),
  setDefaultModelProfile: (id: string) =>
    agentJson<{ default_profile_id: string }>(`/model-profiles/${encodeURIComponent(id)}/default`, { method: "POST", ...jsonBody({}) }),
  testModelProfile: (id: string) =>
    agentJson<{ ok: boolean; reply?: string; latency_ms?: number; error_class?: string; message?: string; usage?: Record<string, number>; model?: string }>(`/model-profiles/${encodeURIComponent(id)}/test`, { method: "POST", ...jsonBody({}) }),
  discoverModelProfile: (id: string) =>
    agentJson<{ models: string[] }>(`/model-profiles/${encodeURIComponent(id)}/discover`, { method: "POST", ...jsonBody({}) }).then(r => r.models),
  probeModelEffort: (id: string, body: { efforts?: string[]; thinking_type?: string }) =>
    agentJson<{ probes: Array<{ effort: string; supported: boolean; detail: string }>; verified_efforts: string[] }>(`/model-profiles/${encodeURIComponent(id)}/effort/probe`, { method: "POST", ...jsonBody(body) }),
  resetModelHealth: (id: string) =>
    agentJson<{ health: AgentModelHealthInfo }>(`/model-profiles/${encodeURIComponent(id)}/health/reset`, { method: "POST", ...jsonBody({}) }),
  listModelHealth: (signal?: AbortSignal) =>
    agentJson<{ health: Array<Record<string, unknown>>; server_time: number }>("/model-health", {}, signal),
  listModelUsage: (sessionId = "", signal?: AbortSignal) =>
    agentJson<{ usage: AgentModelUsage[]; totals: AgentModelUsageTotals[] }>(`/model-usage${sessionId ? `?session_id=${encodeURIComponent(sessionId)}` : ""}`, {}, signal),
  effectiveModel: (params: { session_id?: string; agent_key?: string }, signal?: AbortSignal) =>
    agentJson<Record<string, unknown>>(`/models/effective?${new URLSearchParams(Object.entries(params).filter(([, v]) => Boolean(v)) as Array<[string, string]>).toString()}`, {}, signal),
};

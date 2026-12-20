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
};

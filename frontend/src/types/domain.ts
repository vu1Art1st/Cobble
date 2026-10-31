export type JsonPrimitive = string | number | boolean | null;
export type JsonValue = JsonPrimitive | JsonValue[] | { [key: string]: JsonValue };
export type JsonObject = { [key: string]: JsonValue };

export type PromptRole =
  | "planner"
  | "device_worker"
  | "static_worker"
  | "network_worker"
  | "summarizer"
  | "reporter";

export type ToolRunStatus =
  | "requested"
  | "awaiting_approval"
  | "running"
  | "succeeded"
  | "failed"
  | "cancelled"
  | string;

export type ToolName =
  | "case"
  | "device"
  | "frida"
  | "reverse"
  | "network"
  | "evidence"
  | "shell"
  | "web"
  | "subagent";

export interface HealthResponse {
  status: string;
  version: string;
  request_id: string | null;
}

export interface Case {
  id: string;
  schema_version: string;
  name: string;
  scope: string;
  status: string;
  created_at: string;
  updated_at: string;
}

export interface CaseListResponse {
  cases: Case[];
}

export interface Task {
  id: string;
  case_id: string;
  schema_version: string;
  goal: string;
  status: string;
  created_at: string;
  updated_at: string;
}

export interface TaskEvent {
  event_id: string;
  case_id: string;
  task_id: string;
  schema_version: string;
  seq: number;
  kind: string;
  actor: string;
  payload: JsonObject;
  payload_sha256: string;
  created_at: string;
}

export interface TimelineResponse {
  events: TaskEvent[];
}

export interface Evidence {
  id: string;
  case_id: string;
  artifact_id: string;
  chunk_id: string | null;
  schema_version: string;
  confidence: "observed" | "inferred" | "assumed" | string;
  locator: string;
  note: string;
  created_at: string;
}

export interface EvidenceListResponse {
  evidence: Evidence[];
}

export interface TaskFlagEvidenceRequest {
  flag: string;
  note?: string;
}

export interface EvidenceSearchResult {
  chunk_id: string;
  evidence_id: string | null;
  artifact_id: string;
  locator: string;
  snippet: string;
  truncated: boolean;
  rank: number;
}

export interface EvidenceSearchResponse {
  query: string;
  results: EvidenceSearchResult[];
}

export interface Artifact {
  id: string;
  case_id: string;
  schema_version: string;
  sha256: string;
  mime_type: string;
  size_bytes: number;
  source_kind: string;
  created_at: string;
}

export interface ArtifactListResponse {
  artifacts: Artifact[];
}

export interface ArtifactView {
  artifact_id: string;
  bytes: ArrayBuffer;
  content_type: string | null;
  sha256: string | null;
}

export interface Approval {
  id: string;
  case_id: string;
  run_id: string;
  schema_version: string;
  tool: string;
  action: string;
  risk: string;
  requester: string;
  role: string;
  arguments_summary: string;
  arguments_sha256: string;
  status: "pending" | "approved" | "rejected" | "expired" | string;
  reason: string;
  decided_by: string | null;
  created_at: string;
  decided_at: string | null;
  consumed_at: string | null;
}

export interface ApprovalListResponse {
  approvals: Approval[];
}

export interface ApprovalDecisionRequest {
  decision: "approved" | "rejected";
  actor: string;
  reason: string;
}

export interface ToolRun {
  id: string;
  case_id: string;
  task_id: string | null;
  schema_version: string;
  tool: string;
  action: string;
  risk: string;
  status: ToolRunStatus;
  requester: string;
  role: string;
  idempotency_key: string;
  request: JsonObject;
  request_sha256: string;
  result: JsonObject | null;
  error: JsonObject | null;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
  elapsed_ms: number | null;
}

export interface ToolRunListResponse {
  tool_runs: ToolRun[];
}

export interface ToolCallInvokeRequest {
  case_id: string;
  task_id?: string | null;
  tool: ToolName;
  action: string;
  arguments: JsonObject;
  idempotency_key: string;
  timeout_ms?: number | null;
}

export interface ToolCallResult {
  schema_version: string;
  ok: boolean;
  run_id: string;
  status: ToolRunStatus;
  tool: ToolName;
  action: string;
  summary: string;
  facts: JsonObject;
  artifacts: Array<{
    id: string;
    type: string;
    sha256: string;
    relative_path: string;
  }>;
  preview: string[];
  truncated: boolean;
  original_size: number;
  warnings: string[];
  next: string[];
  usage: {
    wall_ms: number;
  };
  error: JsonObject | null;
  approval_id: string | null;
}

export interface HarnessStatus {
  enabled: boolean;
  mode: string;
  running: boolean;
  profile: string;
  provider: string;
  model: string;
  sdk_version: string;
  runtime_version: string;
  last_session_id: string | null;
}

export interface CobbleTurnRequest {
  role: PromptRole;
  user_request: string;
  search_query?: string | null;
  session_id?: string | null;
}

export interface CobbleTurnResponse {
  case_id: string;
  task_id: string;
  session_id: string;
  session_status: string;
  task_status: string;
  role: string;
  context_plan_id: string;
  checkpoint_id: string;
  checkpoint_generation: number;
  prompt_template_id: string;
  prompt_version: string;
  stable_prefix_sha256: string;
  dynamic_context_sha256: string;
  state: string;
  estimated_tokens: number;
  input_budget_tokens: number;
  final_response: string;
  finish_reason: string | null;
  event_count: number;
  notification_count: number;
  mirrored_event_count: number;
}

export interface TaskCheckpoint {
  id: string;
  case_id: string;
  task_id: string;
  schema_version: string;
  generation: number;
  reason: string;
  task_state: string;
  last_event_seq: number;
  agent_session_id: string | null;
  context_plan_id: string | null;
  payload: JsonObject;
  payload_sha256: string;
  created_at: string;
}

export interface TaskCheckpointListResponse {
  checkpoints: TaskCheckpoint[];
}

export interface TaskRecoveryResponse {
  task_id: string;
  case_id: string;
  status: string;
  latest_checkpoint: TaskCheckpoint | null;
}

export interface ContextSummary {
  id: string;
  case_id: string;
  task_id: string;
  schema_version: string;
  kind: string;
  generation: number;
  generator: string;
  body: string;
  body_sha256: string;
  sources: Array<{
    kind: string;
    id: string;
    version: number;
    sha256: string;
    ordinal: number;
  }>;
  created_at: string;
}

export interface ContextSummaryListResponse {
  summaries: ContextSummary[];
}

export interface AuditVerification {
  ok: boolean;
  event_count: number;
  last_seq: number;
  last_hash: string | null;
  first_bad_seq: number | null;
  reason: string | null;
}

export interface AuditExportResponse {
  relative_path: string;
  manifest_sha256: string;
  event_count: number;
  last_seq: number;
  last_hash: string | null;
  verification: AuditVerification;
}

export interface ApiErrorEnvelope {
  error: {
    code: string;
    category: string;
    message: string;
    request_id?: string | null;
  };
}

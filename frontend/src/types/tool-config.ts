export type ToolFamily =
  | "case"
  | "device"
  | "frida"
  | "reverse"
  | "network"
  | "evidence"
  | "shell"
  | "web"
  | "subagent";
export type ToolRisk = "r0" | "r1" | "r2" | "r3";
export type ToolLane = "evidence" | "device" | "static" | "network" | "process";
export type ToolExecutor = "cobble_handler" | "external_process" | "mcp" | "disabled";

export interface ToolLimitsConfig {
  summary_chars: number;
  preview_lines: number;
  preview_bytes: number;
  default_timeout_ms: number;
  max_timeout_ms: number;
  max_output_bytes: number;
}

export interface ToolActionDraft {
  id: string;
  tool: ToolFamily;
  action: string;
  enabled: boolean;
  risk: ToolRisk;
  lane: ToolLane;
  writer: boolean;
  idempotent: boolean;
  arguments_model: string;
  timeout_ms: number;
  executor: ToolExecutor;
  executable_ref: string;
  allowed_root: string;
  mcp_capability: string;
  approval_required: boolean;
  summary_chars: number;
  preview_lines: number;
  preview_bytes: number;
  max_output_bytes: number;
  notes: string;
}

export interface ToolConfigDraft {
  schema_version: "draft-1.0";
  catalog_version: string;
  catalog_sha256: string;
  updated_at: string | null;
  limits: ToolLimitsConfig;
  actions: ToolActionDraft[];
}

export interface ToolValidationIssue {
  actionId: string;
  field: keyof ToolActionDraft | "draft";
  severity: "error" | "warning";
  message: string;
}

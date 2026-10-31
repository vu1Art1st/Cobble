import type {
  ToolActionDraft,
  ToolConfigDraft,
  ToolValidationIssue,
} from "@/types/tool-config";

export function createDefaultToolConfig(): ToolConfigDraft {
  const limits = {
    summary_chars: 1500,
    preview_lines: 20,
    preview_bytes: 4096,
    default_timeout_ms: 30000,
    max_timeout_ms: 300000,
    max_output_bytes: 1048576,
  };
  const action = (
    tool: ToolActionDraft["tool"],
    name: string,
    input: Pick<
      ToolActionDraft,
      "risk" | "lane" | "writer" | "arguments_model" | "timeout_ms"
    >,
  ): ToolActionDraft => ({
    id: `${tool}.${name}`,
    tool,
    action: name,
    enabled: true,
    idempotent: true,
    executor: "cobble_handler",
    executable_ref: "",
    allowed_root: "workspace://tools",
    mcp_capability: "",
    approval_required:
      input.writer || input.risk === "r2" || input.risk === "r3",
    summary_chars: limits.summary_chars,
    preview_lines: limits.preview_lines,
    preview_bytes: limits.preview_bytes,
    max_output_bytes: limits.max_output_bytes,
    notes: "",
    ...input,
  });

  return {
    schema_version: "draft-1.0",
    catalog_version: "2026-10-29.1",
    catalog_sha256: "897052f7609abfaf84c238834b829b1fac8156f34f060961575f94ec2ebf7e59",
    updated_at: null,
    limits,
    actions: [
      action("case", "status", {
        risk: "r0",
        lane: "evidence",
        writer: false,
        arguments_model: "empty",
        timeout_ms: 5000,
      }),
      action("device", "info", {
        risk: "r1",
        lane: "device",
        writer: false,
        arguments_model: "device_info",
        timeout_ms: 15000,
      }),
      action("device", "install", {
        risk: "r2",
        lane: "device",
        writer: true,
        arguments_model: "device_install",
        timeout_ms: 120000,
      }),
      action("frida", "preflight", {
        risk: "r1",
        lane: "device",
        writer: false,
        arguments_model: "frida_preflight",
        timeout_ms: 30000,
      }),
      action("frida", "start", {
        risk: "r2",
        lane: "device",
        writer: true,
        arguments_model: "frida_start",
        timeout_ms: 60000,
      }),
      action("reverse", "jadx_class", {
        risk: "r0",
        lane: "static",
        writer: false,
        arguments_model: "jadx_class",
        timeout_ms: 30000,
      }),
      action("network", "summary", {
        risk: "r0",
        lane: "network",
        writer: false,
        arguments_model: "network_summary",
        timeout_ms: 30000,
      }),
      action("evidence", "search", {
        risk: "r0",
        lane: "evidence",
        writer: false,
        arguments_model: "evidence_search",
        timeout_ms: 15000,
      }),
      action("shell", "run", {
        risk: "r3",
        lane: "process",
        writer: true,
        arguments_model: "shell_run",
        timeout_ms: 30000,
      }),
      action("web", "fetch", {
        risk: "r2",
        lane: "network",
        writer: false,
        arguments_model: "web_fetch",
        timeout_ms: 30000,
      }),
      action("subagent", "spawn", {
        risk: "r2",
        lane: "static",
        writer: false,
        arguments_model: "subagent_spawn",
        timeout_ms: 15000,
      }),
      action("subagent", "status", {
        risk: "r0",
        lane: "static",
        writer: false,
        arguments_model: "subagent_status",
        timeout_ms: 5000,
      }),
      action("subagent", "cancel", {
        risk: "r1",
        lane: "static",
        writer: false,
        arguments_model: "subagent_cancel",
        timeout_ms: 5000,
      }),
    ],
  };
}

export function validateToolConfig(draft: ToolConfigDraft): ToolValidationIssue[] {
  const issues: ToolValidationIssue[] = [];
  for (const action of draft.actions) {
    if (action.enabled && action.executor === "external_process" && action.executable_ref.trim() === "") {
      issues.push({
        actionId: action.id,
        field: "executable_ref",
        severity: "error",
        message: "external_process 必须配置 allowlist 内的可执行附件相对路径",
      });
    }
    if (action.enabled && action.executor === "mcp" && action.mcp_capability.trim() === "") {
      issues.push({
        actionId: action.id,
        field: "mcp_capability",
        severity: "error",
        message: "mcp executor 必须声明 scoped capability",
      });
    }
    if (action.timeout_ms < 100 || action.timeout_ms > draft.limits.max_timeout_ms) {
      issues.push({
        actionId: action.id,
        field: "timeout_ms",
        severity: "error",
        message: `timeout_ms 必须在 100 到 ${draft.limits.max_timeout_ms} 之间`,
      });
    }
    if (action.max_output_bytes < 1024 || action.max_output_bytes > 64 * 1024 * 1024) {
      issues.push({
        actionId: action.id,
        field: "max_output_bytes",
        severity: "error",
        message: "max_output_bytes 必须在 1KB 到 64MB 之间",
      });
    }
    if (action.writer && action.risk !== "r2" && action.risk !== "r3") {
      issues.push({
        actionId: action.id,
        field: "risk",
        severity: "error",
        message: "writer action 必须是 R2/R3",
      });
    }
    if (action.writer && !action.approval_required) {
      issues.push({
        actionId: action.id,
        field: "approval_required",
        severity: "error",
        message: "writer action 必须进入确认队列",
      });
    }
    if (action.executable_ref.includes("..") || action.allowed_root.includes("..")) {
      issues.push({
        actionId: action.id,
        field: "executable_ref",
        severity: "error",
        message: "路径不得包含父目录逃逸片段",
      });
    }
    if (action.enabled && action.executor === "disabled") {
      issues.push({
        actionId: action.id,
        field: "executor",
        severity: "warning",
        message: "启用动作不应使用 disabled executor",
      });
    }
  }
  return issues;
}

export function toolConfigChanged(current: ToolConfigDraft, baseline: ToolConfigDraft): boolean {
  return JSON.stringify({ ...current, updated_at: null }) !== JSON.stringify({ ...baseline, updated_at: null });
}

import type { JsonObject, JsonValue } from "@/types/domain";

export function formatTime(value: string | null | undefined): string {
  if (value === null || value === undefined || value.length === 0) {
    return "未记录";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return new Intl.DateTimeFormat("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  }).format(date);
}

export function formatDuration(elapsedMs: number | null): string {
  if (elapsedMs === null) {
    return "进行中";
  }
  if (elapsedMs < 1_000) {
    return `${elapsedMs}ms`;
  }
  return `${(elapsedMs / 1_000).toFixed(1)}s`;
}

export function shortenHash(value: string | null | undefined, size = 12): string {
  if (value === null || value === undefined || value.length <= size) {
    return value ?? "未记录";
  }
  return `${value.slice(0, size)}…${value.slice(-6)}`;
}

export function jsonPreview(value: JsonValue, maxLength = 220): string {
  const text = typeof value === "string" ? value : JSON.stringify(value, null, 2);
  if (text.length <= maxLength) {
    return text;
  }
  return `${text.slice(0, maxLength)}…`;
}

export function resultSummary(result: JsonObject | null): string {
  if (result === null) {
    return "尚无可展示结果";
  }
  if (typeof result.summary === "string") {
    return result.summary;
  }
  if (typeof result.preview === "string") {
    return result.preview;
  }
  return jsonPreview(result);
}

export function errorSummary(error: JsonObject | null): string {
  if (error === null) {
    return "无错误";
  }
  if (typeof error.message === "string") {
    return error.message;
  }
  if (typeof error.code === "string") {
    return error.code;
  }
  return jsonPreview(error);
}

export function humanStatus(status: string): string {
  const labels: Record<string, string> = {
    requested: "已请求",
    awaiting_approval: "等待确认",
    running: "运行中",
    succeeded: "成功",
    failed: "失败",
    cancelled: "已取消",
    pending: "待处理",
    approved: "已批准",
    rejected: "已拒绝",
    expired: "已过期",
    ready: "就绪",
    planning: "规划中",
    paused: "暂停",
    interrupted: "已中断",
    completed: "已完成",
    archived: "已归档",
    active: "活跃",
  };
  return labels[status] ?? status;
}

export function artifactPreview(bytes: ArrayBuffer): string {
  const view = new Uint8Array(bytes.slice(0, 4096));
  const lines: string[] = [];
  for (let offset = 0; offset < view.length; offset += 16) {
    const row = view.slice(offset, offset + 16);
    const hex = Array.from(row, (byte) => byte.toString(16).padStart(2, "0")).join(" ");
    const ascii = Array.from(row, (byte) =>
      byte >= 32 && byte <= 126 ? String.fromCharCode(byte) : ".",
    ).join("");
    lines.push(`${offset.toString(16).padStart(8, "0")}  ${hex.padEnd(47)}  ${ascii}`);
  }
  return lines.join("\n");
}

export function findEvidenceId(value: JsonValue): string | null {
  if (typeof value === "object" && value !== null && !Array.isArray(value)) {
    if (typeof value.evidence_id === "string") {
      return value.evidence_id;
    }
    if (typeof value.evidence_ref === "string") {
      return value.evidence_ref;
    }
    for (const item of Object.values(value)) {
      const found = findEvidenceId(item);
      if (found !== null) {
        return found;
      }
    }
  }
  if (Array.isArray(value)) {
    for (const item of value) {
      const found = findEvidenceId(item);
      if (found !== null) {
        return found;
      }
    }
  }
  return null;
}

export function findArtifactId(value: JsonValue): string | null {
  if (typeof value === "object" && value !== null && !Array.isArray(value)) {
    if (typeof value.artifact_id === "string") {
      return value.artifact_id;
    }
    for (const item of Object.values(value)) {
      const found = findArtifactId(item);
      if (found !== null) {
        return found;
      }
    }
  }
  if (Array.isArray(value)) {
    for (const item of value) {
      const found = findArtifactId(item);
      if (found !== null) {
        return found;
      }
    }
  }
  return null;
}

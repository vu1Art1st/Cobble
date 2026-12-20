import type { JsonObject, JsonValue } from "@/types/domain";
import { enumLabel, t } from "@/i18n";

export function formatTime(value: string | null | undefined): string {
  if (value === null || value === undefined || value.length === 0) {
    return t("format.notRecorded");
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
    return t("format.inProgress");
  }
  if (elapsedMs < 1_000) {
    return `${elapsedMs}ms`;
  }
  return `${(elapsedMs / 1_000).toFixed(1)}s`;
}

export function shortenHash(value: string | null | undefined, size = 12): string {
  if (value === null || value === undefined || value.length <= size) {
    return value ?? t("format.notRecorded");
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
    return t("format.notAvailable");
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
    return t("format.noError");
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
  return enumLabel(status);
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

/** Human-readable byte count used by workspace/attachment surfaces. */
export function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value < 0) return String(value);
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KiB`;
  if (value < 1024 * 1024 * 1024) return `${(value / (1024 * 1024)).toFixed(1)} MiB`;
  return `${(value / (1024 * 1024 * 1024)).toFixed(1)} GiB`;
}

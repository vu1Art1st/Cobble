import { t, type MessageKey } from "@/i18n";
import type { AgentEvent } from "@/lib/agent-api";

/**
 * One dictionary for every Agent/run/outcome enum the chat workspace renders.
 * The labels mirror prtseek ctf-status.ts so the same value never appears as a raw
 * enum in one panel and Chinese in another. Unknown values fall back to an
 * explicit "unknown" label instead of leaking the backend enum.
 */
export type StatusTone = "ok" | "warn" | "bad" | "idle";

const EXECUTION_KEYS: Record<string, MessageKey> = {
  running: "agent.state.running",
  chat_only: "agent.state.chat_only",
  blocked: "agent.state.blocked",
  budget_exhausted: "agent.state.budget_exhausted",
  stalled: "agent.state.stalled",
  completed: "agent.state.completed",
  cancelled: "agent.state.cancelled",
  interrupted: "agent.state.interrupted",
  timed_out: "agent.state.timed_out",
  failed: "agent.state.failed",
  idle: "agent.state.idle",
  stopped: "agent.state.stopped",
  timeout: "agent.state.timeout",
  max_turns: "agent.state.max_turns",
};

const OUTCOME_KEYS: Record<string, MessageKey> = {
  verified: "agent.outcomeState.verified",
  partial: "agent.outcomeState.partial",
  blocked: "agent.outcomeState.blocked",
  unverified: "agent.outcomeState.unverified",
};

const VERIFICATION_KEYS: Record<string, MessageKey> = {
  inference: "agent.verificationLevel.inference",
  observed: "agent.verificationLevel.observed",
  reproduced: "agent.verificationLevel.reproduced",
  accepted: "agent.verificationLevel.accepted",
};

const END_REASON_KEYS: Record<string, MessageKey> = {
  completed: "agent.endReason.completed",
  incomplete_stream: "agent.endReason.incomplete_stream",
  service_restart: "agent.endReason.service_restart",
  server_restart: "agent.endReason.server_restart",
  cancelled: "agent.endReason.cancelled",
  cancelled_by_operator: "agent.endReason.cancelled_by_operator",
  timeout: "agent.endReason.timeout",
  timed_out: "agent.endReason.timed_out",
  max_turns: "agent.endReason.max_turns",
  model_error: "agent.endReason.model_error",
  runner_error: "agent.endReason.runner_error",
  aborted_streaming: "agent.endReason.aborted_streaming",
  aborted_tools: "agent.endReason.aborted_tools",
  blocking_limit: "agent.endReason.blocking_limit",
  prompt_too_long: "agent.endReason.prompt_too_long",
  image_error: "agent.endReason.image_error",
  stop_hook_prevented: "agent.endReason.stop_hook_prevented",
  hook_stopped: "agent.endReason.hook_stopped",
  research_memory_unavailable: "agent.endReason.research_memory_unavailable",
  budget_exhausted: "agent.endReason.budget_exhausted",
  blocked: "agent.endReason.blocked",
  stalled: "agent.endReason.stalled",
  chat_only: "agent.endReason.chat_only",
  research_checkpoint_failed: "agent.endReason.research_checkpoint_failed",
  research_incomplete: "agent.endReason.research_incomplete",
  max_duration: "agent.endReason.max_duration",
  deadline: "agent.endReason.deadline",
};

const RESEARCH_KEYS: Record<string, MessageKey> = {
  active: "agent.research.status.active",
  completed: "agent.research.status.completed",
  blocked: "agent.research.status.blocked",
  stalled: "agent.research.status.stalled",
};

const BTW_KEYS: Record<string, MessageKey> = {
  queued: "agent.btw.status.queued",
  running: "agent.btw.status.running",
  completed: "agent.btw.status.completed",
  cancelled: "agent.btw.status.cancelled",
  timeout: "agent.btw.status.timeout",
  failed: "agent.btw.status.failed",
};

const EVENT_KEYS: Record<string, MessageKey> = {
  "message.user": "agent.event.messageUser",
  "run.started": "agent.event.runStarted",
  "run.finished": "agent.event.runFinished",
  "run.interrupted": "agent.event.runInterrupted",
  "assistant.text_delta": "agent.event.assistantText",
  "assistant.thinking_delta": "agent.event.assistantThinking",
  "tool.requested": "agent.event.toolRequested",
  "tool.started": "agent.event.toolStarted",
  "tool.result": "agent.event.toolResult",
  "tool.progress": "agent.event.toolProgress",
  "approval.requested": "agent.event.approvalRequested",
  "approval.resolved": "agent.event.approvalResolved",
  "delegation.created": "agent.event.delegationCreated",
  "delegation.updated": "agent.event.delegationUpdated",
  "research.state": "agent.event.researchState",
  "research.recorded": "agent.event.researchRecorded",
  "research.experiment": "agent.event.researchExperiment",
  "research.continuation": "agent.event.researchContinuation",
  "outcome.updated": "agent.event.outcomeUpdated",
  "archive.created": "agent.event.archiveCreated",
  "archive.failed": "agent.event.archiveFailed",
  "model.fallback": "agent.event.modelFallback",
  "model.attempt_failed": "agent.event.modelAttemptFailed",
  "prompt.template_error": "agent.event.promptTemplateError",
  "session.updated": "agent.event.sessionUpdated",
  "session.created": "agent.event.sessionUpdated",
  "skill.loaded": "agent.event.skillLoaded",
  "browser.action": "agent.event.browserAction",
  "mcp.discovered": "agent.event.mcpDiscovered",
  "pty.opened": "agent.event.ptyOpened",
  "pty.closed": "agent.event.ptyClosed",
};

export function executionLabel(state: string | null | undefined, running = false): string {
  if (running || state === "running" || state === "active") return t("agent.state.running");
  const key = state ? EXECUTION_KEYS[state] : undefined;
  return key ? t(key) : t("agent.state.unknown");
}

export function executionTone(state: string | null | undefined, running = false): StatusTone {
  if (running || state === "running" || state === "active") return "warn";
  if (state === "completed") return "ok";
  if (state === "idle" || !state) return "idle";
  if (state === "failed" || state === "cancelled" || state === "interrupted" || state === "timed_out" || state === "stopped" || state === "timeout" || state === "max_turns") return "bad";
  return "warn";
}

export function outcomeLabel(state: string | null | undefined): string {
  const key = state ? OUTCOME_KEYS[state] : undefined;
  return key ? t(key) : t("agent.outcomeState.unknown");
}

export function outcomeTone(state: string | null | undefined): StatusTone {
  if (state === "verified") return "ok";
  if (state === "partial" || state === "blocked") return "warn";
  return "idle";
}

export function verificationLevelLabel(level: string | null | undefined): string {
  const key = level ? VERIFICATION_KEYS[level] : undefined;
  return key ? t(key) : t("agent.verificationLevel.unknown");
}

export function endReasonLabel(reason: string | null | undefined): string {
  const key = reason ? END_REASON_KEYS[reason] : undefined;
  return key ? t(key) : t("agent.endReason.unknown");
}

export function endReasonTone(reason: string | null | undefined): StatusTone {
  if (reason === "completed") return "ok";
  if (!reason) return "idle";
  if (["cancelled", "cancelled_by_operator", "stopped", "interrupted", "timeout", "timed_out", "max_turns", "max_duration", "deadline", "budget_exhausted", "stalled", "blocked", "chat_only", "service_restart", "server_restart", "incomplete_stream"].includes(reason)) return "warn";
  return "bad";
}

export function researchStatusLabel(status: string | null | undefined): string {
  const key = status ? RESEARCH_KEYS[status] : undefined;
  return key ? t(key) : t("agent.research.status.unknown");
}

export function btwStatusLabel(status: string | null | undefined): string {
  const key = status ? BTW_KEYS[status] : undefined;
  return key ? t(key) : t("agent.state.unknown");
}

export function btwStatusTone(status: string | null | undefined): StatusTone {
  if (status === "completed") return "ok";
  if (status === "queued" || status === "running") return "warn";
  if (status === "failed" || status === "timeout") return "bad";
  return "idle";
}

export function approvalStatusLabel(status: string | null | undefined): string {
  switch (status) {
    case "approved": return t("agent.approval.approved");
    case "rejected": return t("agent.approval.rejected");
    case "expired": return t("agent.approval.expired");
    case "cancelled": return t("agent.approval.cancelled");
    default: return t("agent.approval.pending");
  }
}

export function toolStatusLabel(status: string | null | undefined): string {
  switch (status) {
    case "completed": return t("agent.transcript.toolCompleted");
    case "failed": return t("agent.transcript.toolFailed");
    case "denied": return t("agent.transcript.toolDenied");
    case "cancelled": return t("agent.transcript.toolCancelled");
    case "running": return t("agent.transcript.toolRunning");
    case "awaiting_approval": return t("agent.transcript.toolAwaiting");
    default: return t("agent.transcript.toolPending");
  }
}

export function riskLabel(risk: string | null | undefined): string {
  switch (risk) {
    case "high": return t("agent.risk.high");
    case "medium": return t("agent.risk.medium");
    case "low": return t("agent.risk.low");
    default: return t("common.unknown");
  }
}

export function eventLabel(type: string | null | undefined): string {
  const key = type ? EVENT_KEYS[type] : undefined;
  return key ? t(key) : t("agent.event.other");
}

/** Human-readable detail for the "latest activity" line; only reads event payloads. */
export function eventDetail(ev: AgentEvent | null | undefined): string {
  if (!ev) return "";
  const p = ev.payload ?? {};
  const str = (value: unknown) => (value === null || value === undefined ? "" : String(value));
  switch (ev.type) {
    case "tool.requested": return [str(p.tool_name), p.risk ? riskLabel(str(p.risk)) : ""].filter(Boolean).join(" · ");
    case "tool.started": return str(p.tool_name);
    case "tool.result": return [str(p.tool_name), toolStatusLabel(str(p.status))].filter(Boolean).join(" · ");
    case "approval.requested": return [str(p.tool_name), t("agent.approval.pending")].filter(Boolean).join(" · ");
    case "approval.resolved": return [str(p.tool_name), approvalStatusLabel(str(p.status))].filter(Boolean).join(" · ");
    case "delegation.created":
    case "delegation.updated": return [str(p.agent_key), executionLabel(str(p.state))].filter(Boolean).join(" · ");
    case "run.finished": return endReasonLabel(str(p.terminal_reason) || str(p.status));
    case "research.state": return researchStatusLabel(str(p.status));
    case "research.experiment": return str(p.experiment_id);
    case "research.recorded": return str(p.entry_id);
    case "outcome.updated": return outcomeLabel(str(p.state));
    case "archive.created": return str(p.filename);
    case "archive.failed": return str(p.error);
    case "model.fallback": return [str(p.from_model), str(p.to_model)].filter(Boolean).join(" → ");
    case "model.attempt_failed": return [str(p.model), str(p.reason)].filter(Boolean).join(" · ");
    case "prompt.template_error": return str(p.error);
    case "skill.loaded": return str(p.skill);
    case "browser.action": return [str(p.action), str(p.url)].filter(Boolean).join(" ");
    case "mcp.discovered": return str(p.server);
    case "pty.opened":
    case "pty.closed": return str(p.pty_session_id);
    default: return "";
  }
}

export function latestActivity(events: AgentEvent[]): { label: string; detail: string } | null {
  for (let i = events.length - 1; i >= 0; i -= 1) {
    const ev = events[i];
    if (ev.type === "tool.progress" || ev.type === "run.usage" || ev.type === "session.updated" || ev.type === "session.created") continue;
    return { label: eventLabel(ev.type), detail: eventDetail(ev) };
  }
  return null;
}

function pad(value: number): string {
  return String(value).padStart(2, "0");
}

/** `MM/DD HH:mm` in local time, matching prtseek transcript timestamps. */
export function formatMonthDayTime(seconds: number | null | undefined): string {
  if (!seconds || seconds <= 0) return "";
  const date = new Date(seconds * 1000);
  if (Number.isNaN(date.getTime())) return "";
  return `${pad(date.getMonth() + 1)}/${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/** `HH:mm` (optionally with seconds) for compact side-question timestamps. */
export function formatClockTime(seconds: number | null | undefined, withSeconds = false): string {
  if (!seconds || seconds <= 0) return "";
  const date = new Date(seconds * 1000);
  if (Number.isNaN(date.getTime())) return "";
  const base = `${pad(date.getHours())}:${pad(date.getMinutes())}`;
  return withSeconds ? `${base}:${pad(date.getSeconds())}` : base;
}

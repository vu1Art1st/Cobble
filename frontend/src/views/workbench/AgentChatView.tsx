import {
  AlertTriangle,
  ArrowLeft,
  BookOpen,
  Bot,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Download,
  ChevronUp,
  ExternalLink,
  FileCode,
  FileText,
  FlaskConical,
  FolderOpen,
  Loader2,
  MessageSquare,
  Paperclip,
  Pencil,
  Pin,
  PinOff,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Send,
  ShieldAlert,
  Square,
  Target,
  Terminal,
  Trash2,
  X,
  XCircle,
} from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ChangeEvent, type DragEvent, type KeyboardEvent } from "react";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Markdown } from "@/components/workbench/Markdown";
import {
  approvalStatusLabel,
  btwStatusLabel,
  btwStatusTone,
  endReasonLabel,
  endReasonTone,
  eventLabel,
  executionLabel,
  executionTone,
  formatClockTime,
  formatMonthDayTime,
  latestActivity,
  outcomeLabel,
  outcomeTone,
  researchStatusLabel,
  riskLabel,
  verificationLevelLabel,
} from "@/components/workbench/agent-status";
import { useModalFocus } from "@/components/workbench/useModalFocus";
import { Button } from "@/components/ui/Button";
import { enumLabel, errorMessage, formatElapsed, formatTokens, t, type MessageKey } from "@/i18n";
import {
  agentApi,
  type AgentApproval,
  type AgentAttachment,
  type AgentChild,
  type AgentEvent,
  type AgentFile,
  type AgentFileContent,
  type AgentModelProfile,
  type AgentArchive,
  type AgentOutcome,
  type AgentOutcomeEvidenceRef,
  type AgentOverview,
  type AgentSideQuestion,
  type AgentResearchEntry,
  type AgentResearchRun,
  type AgentRole,
  type AgentSession,
  type AgentToolRun,
} from "@/lib/agent-api";
import { cn } from "@/lib/utils";
import { phase4AdminApi, type LibraryChallenge } from "@/lib/agent-admin-api";
import {
  consumeLibraryDraft,
  LIBRARY_DRAFT_EVENT,
  peekLibraryDrafts,
  type LibraryDraftItem,
} from "@/lib/chat-draft-bridge";
import { getSendKeyMode, SEND_KEY_EVENT, type SendKeyMode } from "@/lib/prefs";

interface Props {
  sessionId: string;
  draftRequest: number;
  selectSession: (id: string) => void;
}

type ToolStatus = "pending" | "awaiting_approval" | "running" | "completed" | "failed" | "denied" | "cancelled" | string;

interface ToolTranscriptItem {
  kind: "tool";
  key: string;
  runId: string;
  toolRunId: string;
  toolUseId: string;
  toolName: string;
  input: unknown;
  status: ToolStatus;
  isError: boolean;
  outputPreview: string;
  artifactId: string;
  evidenceId: string;
  approvalId: string;
  exitCode: number | null;
  durationMs: number | null;
  sha256: string;
  createdAt: number;
}

interface ApprovalTranscriptItem {
  kind: "approval";
  key: string;
  approvalId: string;
  toolRunId: string;
  runId: string;
  toolName: string;
  input: unknown;
  summary: string;
  status: string;
  decidedBy: string;
  decisionNote: string;
  risk: string;
  rule: string;
  detail: unknown;
  inputSha256: string;
  expiresAt: number;
  judge: string;
  createdAt: number;
}

interface ResearchTranscriptItem {
  kind: "research";
  key: string;
  status: string;
  summary: string;
  evidenceIds: string[];
  blocker: string;
  resumeWhen: string;
  continuations: number;
  requests: number;
  idleStops: number;
  objective: string;
}

interface ExperimentTranscriptItem {
  kind: "experiment";
  key: string;
  experimentId: string;
  hypothesis: string;
  changedVariable: string;
  prediction: string;
}

interface OutcomeTranscriptItem {
  kind: "outcome";
  key: string;
  outcomeId: string;
  outcome: AgentOutcome;
  createdAt: number;
}

interface DelegationTranscriptItem {
  kind: "delegation";
  key: string;
  childSessionId: string;
  agentKey: string;
  state: string;
  task: string;
  resultPreview: string;
  error: string;
}

type TranscriptItem =
  | { kind: "user"; key: string; text: string; attachments: AgentAttachment[]; createdAt: number }
  | { kind: "thinking"; key: string; text: string; createdAt?: number }
  | { kind: "text"; key: string; text: string; runId: string; createdAt?: number }
  | ToolTranscriptItem
  | ApprovalTranscriptItem
  | ResearchTranscriptItem
  | ExperimentTranscriptItem
  | OutcomeTranscriptItem
  | DelegationTranscriptItem
  | { kind: "error"; key: string; status: string; message: string }
  | { kind: "notice"; key: string; status: string; title: string; detail: string };

const useIsomorphicLayoutEffect = typeof window === "undefined" ? useEffect : useLayoutEffect;

const TRANSCRIPT_PAGE = 80;
const BTW_PAGE = 20;

const TOOL_LABELS: Record<ToolStatus, MessageKey> = {
  pending: "agent.transcript.toolPending",
  awaiting_approval: "agent.transcript.toolAwaiting",
  running: "agent.transcript.toolRunning",
  completed: "agent.transcript.toolCompleted",
  failed: "agent.transcript.toolFailed",
  denied: "agent.transcript.toolDenied",
  cancelled: "agent.transcript.toolCancelled",
};

const APPROVAL_LABELS: Record<string, MessageKey> = {
  pending: "agent.approval.pending",
  approved: "agent.approval.approved",
  rejected: "agent.approval.rejected",
  expired: "agent.approval.expired",
};

const FILE_KIND_KEYS: Record<string, MessageKey> = {
  uploads: "agent.files.kind.uploads",
  workspace: "agent.files.kind.workspace",
  artifacts: "agent.files.kind.artifacts",
  evidence: "agent.files.kind.evidence",
};

function asRecord(value: unknown): Record<string, any> {
  // Core events may carry redacted tool input/args either as an object or as a
  // JSON string (redactJSONInput returns a string). Accept both so previews,
  // approval context and detail blocks never collapse to "{}".
  if (typeof value === "string") {
    try {
      const parsed: unknown = JSON.parse(value);
      return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? (parsed as Record<string, any>) : {};
    } catch {
      return {};
    }
  }
  return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, any>) : {};
}

/** Pretty-print a tool input/args value that may be an object or a JSON string. */
function prettyInput(value: unknown): string {
  if (typeof value === "string") {
    try {
      return JSON.stringify(JSON.parse(value), null, 2);
    } catch {
      return value;
    }
  }
  try {
    return JSON.stringify(value ?? {}, null, 2);
  } catch {
    return String(value);
  }
}

function asString(value: unknown): string {
  return typeof value === "string" ? value : value === null || value === undefined ? "" : String(value);
}

function formatBytes(value: number): string {
  if (!Number.isFinite(value)) return "0 B";
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KiB`;
  return `${(value / (1024 * 1024)).toFixed(1)} MiB`;
}

function shortId(value: string): string {
  const trimmed = value.trim();
  return trimmed.length > 12 ? trimmed.slice(0, 12) : trimmed;
}

function toolPreview(input: unknown, toolName = ""): string {
  const obj = asRecord(input);
  const command = asString(obj.command);
  if (command) return command;
  const action = asString(obj.action);
  const url = asString(obj.url);
  if (action && url) return `${action} ${url}`;
  if (action && asString(obj.selector)) return `${action} ${asString(obj.selector)}`;
  if (action && asString(obj.js)) return `${action} ${asString(obj.js)}`;
  if (action) return action;
  const query = asString(obj.query);
  if (query) {
    const host = asString(obj.host);
    return host ? `${host} · ${query}` : query;
  }
  const host = asString(obj.host);
  if (host) return host;
  const data = asString(obj.data);
  const session = asString(obj.session_id);
  if (session && data) return `${session}: ${data}`;
  const name = asString(obj.name);
  if (name && toolName === "Skill") return name;
  const selector = asString(obj.selector);
  if (selector) return selector;
  const apkPath = asString(obj.apk_path);
  if (apkPath) return apkPath;
  const sha = asString(obj.sha256);
  if (sha) return sha.slice(0, 16);
  const filePath = asString(obj.file_path) || asString(obj.path);
  if (filePath) return filePath;
  if (url) return url;
  const raw = JSON.stringify(obj);
  return raw.length > 120 ? `${raw.slice(0, 120)}…` : raw;
}

function formatOutcomeEvidence(evidence: AgentOutcomeEvidenceRef[] | undefined, translate: typeof t): string {
  if (!evidence || evidence.length === 0) return translate("agent.outcome.noEvidence");
  return evidence.map(item => (item.session_id ? `${item.session_id}#${item.id}` : item.id)).join(", ");
}

function statusTone(status: string): "ok" | "warn" | "bad" | "idle" {
  if (status === "completed" || status === "approved") return "ok";
  if (status === "failed" || status === "denied" || status === "rejected" || status === "expired" || status === "error" || status === "stalled" || status === "budget_exhausted" || status === "timeout" || status === "timed_out" || status === "cancelled" || status === "blocked") return "bad";
  if (status === "pending" || status === "awaiting_approval" || status === "running" || status === "partial" || status === "active") return "warn";
  return "idle";
}

function asOutcome(payload: Record<string, any>): AgentOutcome {
  const evidence = Array.isArray(payload.evidence) ? (payload.evidence as AgentOutcomeEvidenceRef[]) : [];
  const artifacts = Array.isArray(payload.artifacts) ? (payload.artifacts as unknown[]).map(asString) : [];
  return {
    id: asString(payload.outcome_id) || undefined,
    session_id: asString(payload.session_id) || undefined,
    state: asString(payload.state) || "unverified",
    verification_level: asString(payload.verification_level) || "inference",
    summary: asString(payload.summary),
    criterion: asString(payload.criterion),
    verification: asString(payload.verification),
    evidence,
    artifacts,
    experiment_id: asString(payload.experiment_id) || undefined,
    baseline_evidence: payload.baseline_evidence && typeof payload.baseline_evidence === "object" ? (payload.baseline_evidence as AgentOutcomeEvidenceRef) : null,
    result_evidence: payload.result_evidence && typeof payload.result_evidence === "object" ? (payload.result_evidence as AgentOutcomeEvidenceRef) : null,
    acceptance_evidence: payload.acceptance_evidence && typeof payload.acceptance_evidence === "object" ? (payload.acceptance_evidence as AgentOutcomeEvidenceRef) : null,
    created_at: typeof payload.created_at === "number" ? payload.created_at : undefined,
  };
}

export function buildTranscript(events: AgentEvent[]): TranscriptItem[] {
  const items: TranscriptItem[] = [];
  const toolsByRunId = new Map<string, number>();
  const approvalsById = new Map<string, number>();
  let lastSegmentKind = "";
  let lastSegmentRun = "";

  const appendSegment = (kind: "thinking" | "text", runId: string, text: string, createdAt: number) => {
    if (!text) return;
    if (lastSegmentKind === kind && lastSegmentRun === runId && items.length > 0) {
      const last = items[items.length - 1];
      if (last.kind === kind && (last.kind === "thinking" ? true : last.runId === runId)) {
        last.text += text;
        return;
      }
    }
    items.push({ kind, key: `${kind}-${events.length}-${items.length}`, text, createdAt, ...(kind === "text" ? { runId } : {}) } as TranscriptItem);
    lastSegmentKind = kind;
    lastSegmentRun = runId;
  };

  for (const ev of events) {
    const payload = ev.payload ?? {};
    switch (ev.type) {
      case "message.user": {
        items.push({
          kind: "user",
          key: `user-${ev.seq}`,
          text: asString(payload.text),
          attachments: Array.isArray(payload.attachments) ? (payload.attachments as AgentAttachment[]) : [],
          createdAt: ev.created_at,
        });
        lastSegmentKind = "";
        lastSegmentRun = "";
        break;
      }
      case "assistant.thinking_delta":
        appendSegment("thinking", ev.run_id, asString(payload.text), ev.created_at);
        break;
      case "assistant.text_delta":
        appendSegment("text", ev.run_id, asString(payload.text), ev.created_at);
        break;
      case "tool.requested": {
        const toolRunId = asString(payload.tool_run_id) || asString(payload.tool_use_id) || `tool-${ev.seq}`;
        const approvalRequired = payload.approval_required === true;
        const item: ToolTranscriptItem = {
          kind: "tool",
          key: `tool-${toolRunId}`,
          runId: ev.run_id || asString(payload.run_id),
          toolRunId,
          toolUseId: asString(payload.tool_use_id),
          toolName: asString(payload.tool_name),
          input: payload.input ?? {},
          status: approvalRequired ? "awaiting_approval" : "pending",
          isError: false,
          outputPreview: "",
          artifactId: "",
          evidenceId: "",
          approvalId: "",
          exitCode: null,
          durationMs: null,
          sha256: "",
          createdAt: ev.created_at,
        };
        toolsByRunId.set(toolRunId, items.length);
        items.push(item);
        lastSegmentKind = "";
        break;
      }
      case "approval.requested": {
        const approvalId = asString(payload.approval_id);
        const toolRunId = asString(payload.tool_run_id);
        const approval: ApprovalTranscriptItem = {
          kind: "approval",
          key: `approval-${approvalId}`,
          approvalId,
          toolRunId,
          runId: ev.run_id,
          toolName: asString(payload.tool_name),
          input: payload.input ?? {},
          summary: asString(payload.summary),
          status: "pending",
          decidedBy: "",
          decisionNote: "",
          risk: asString(payload.risk),
          rule: asString(payload.rule),
          detail: payload.detail ?? {},
          inputSha256: asString(payload.input_sha256),
          expiresAt: typeof payload.expires_at === "number" ? payload.expires_at : 0,
          judge: asString(asRecord(payload.detail).judge),
          createdAt: ev.created_at,
        };
        if (approvalId) approvalsById.set(approvalId, items.length);
        items.push(approval);
        const toolIndex = toolsByRunId.get(toolRunId);
        if (toolIndex !== undefined && items[toolIndex].kind === "tool") {
          (items[toolIndex] as ToolTranscriptItem).approvalId = approvalId;
          (items[toolIndex] as ToolTranscriptItem).status = "awaiting_approval";
        }
        break;
      }
      case "approval.resolved": {
        const approvalId = asString(payload.approval_id);
        const index = approvalsById.get(approvalId);
        if (index !== undefined && items[index].kind === "approval") {
          const approval = items[index] as ApprovalTranscriptItem;
          approval.status = asString(payload.status) || "approved";
          approval.decidedBy = asString(payload.decided_by);
          approval.decisionNote = asString(payload.decision_note);
        }
        break;
      }
      case "tool.started": {
        const toolRunId = asString(payload.tool_run_id);
        const index = toolsByRunId.get(toolRunId);
        if (index !== undefined && items[index].kind === "tool") {
          (items[index] as ToolTranscriptItem).status = "running";
        }
        break;
      }
      case "tool.result": {
        const toolRunId = asString(payload.tool_run_id);
        let index = toolsByRunId.get(toolRunId);
        if (index === undefined && payload.tool_use_id) {
          const useId = asString(payload.tool_use_id);
          for (let i = items.length - 1; i >= 0; i -= 1) {
            const item = items[i];
            if (item.kind === "tool" && (item as ToolTranscriptItem).toolUseId === useId) {
              index = i;
              break;
            }
          }
        }
        if (index === undefined) {
          const synthetic: ToolTranscriptItem = {
            kind: "tool",
            key: `tool-${toolRunId || ev.seq}`,
            runId: ev.run_id,
            toolRunId: toolRunId || `tool-${ev.seq}`,
            toolUseId: asString(payload.tool_use_id),
            toolName: asString(payload.tool_name),
            input: {},
            status: asString(payload.status),
            isError: payload.is_error === true,
            outputPreview: asString(payload.output),
            artifactId: asString(payload.artifact_id),
            evidenceId: asString(payload.evidence_id),
            approvalId: "",
            exitCode: typeof payload.exit_code === "number" ? payload.exit_code : null,
            durationMs: typeof payload.duration_ms === "number" ? payload.duration_ms : null,
            sha256: asString(payload.sha256),
            createdAt: ev.created_at,
          };
          toolsByRunId.set(synthetic.toolRunId, items.length);
          items.push(synthetic);
        } else if (items[index].kind === "tool") {
          const tool = items[index] as ToolTranscriptItem;
          tool.status = asString(payload.status) || (payload.is_error === true ? "failed" : "completed");
          tool.isError = payload.is_error === true;
          tool.outputPreview = asString(payload.output);
          tool.artifactId = asString(payload.artifact_id);
          tool.evidenceId = asString(payload.evidence_id);
          tool.exitCode = typeof payload.exit_code === "number" ? payload.exit_code : tool.exitCode;
          tool.durationMs = typeof payload.duration_ms === "number" ? payload.duration_ms : tool.durationMs;
          tool.sha256 = asString(payload.sha256);
        }
        lastSegmentKind = "";
        break;
      }
      case "research.state": {
        const runKey = `research-${ev.run_id || "run"}`;
        const existingIndex = items.findIndex(item => item.kind === "research" && item.key === runKey);
        const item: ResearchTranscriptItem = {
          kind: "research",
          key: runKey,
          status: asString(payload.status) || "active",
          summary: asString(payload.summary),
          evidenceIds: Array.isArray(payload.evidence_ids) ? (payload.evidence_ids as unknown[]).map(asString) : [],
          blocker: asString(payload.blocker),
          resumeWhen: asString(payload.resume_when),
          continuations: typeof payload.continuations === "number" ? payload.continuations : 0,
          requests: typeof payload.requests === "number" ? payload.requests : 0,
          idleStops: typeof payload.idle_stops === "number" ? payload.idle_stops : 0,
          objective: asString(payload.objective),
        };
        if (existingIndex >= 0) items[existingIndex] = item;
        else items.push(item);
        lastSegmentKind = "";
        break;
      }
      case "research.continuation":
        items.push({
          kind: "notice",
          key: `notice-${ev.seq}`,
          status: "continuation",
          title: t("agent.research.continuationTitle"),
          detail: t("agent.research.continuationDetail", {
            count: typeof payload.continuation === "number" ? payload.continuation : 0,
            idle: typeof payload.idle_stops === "number" ? payload.idle_stops : 0,
          }),
        });
        lastSegmentKind = "";
        break;
      case "research.experiment":
        items.push({
          kind: "experiment",
          key: `experiment-${ev.seq}`,
          experimentId: asString(payload.experiment_id),
          hypothesis: asString(payload.hypothesis),
          changedVariable: asString(payload.changed_variable),
          prediction: asString(payload.prediction),
        });
        lastSegmentKind = "";
        break;
      case "outcome.updated": {
        const outcome = asOutcome(payload);
        items.push({
          kind: "outcome",
          key: `outcome-${ev.seq}`,
          outcomeId: asString(payload.outcome_id) || `outcome-${ev.seq}`,
          outcome,
          createdAt: typeof payload.created_at === "number" ? payload.created_at : ev.created_at,
        });
        lastSegmentKind = "";
        break;
      }
      case "delegation.created":
      case "delegation.updated": {
        const childSessionId = asString(payload.child_session_id);
        if (!childSessionId) break;
        const key = `delegation-${childSessionId}`;
        const existingIndex = items.findIndex(item => item.kind === "delegation" && item.key === key);
        const previous = existingIndex >= 0 ? (items[existingIndex] as DelegationTranscriptItem) : null;
        const item: DelegationTranscriptItem = {
          kind: "delegation",
          key,
          childSessionId,
          agentKey: asString(payload.agent_key) || previous?.agentKey || "",
          state: asString(payload.state) || previous?.state || "running",
          task: asString(payload.task) || previous?.task || "",
          resultPreview: asString(payload.result_preview) || previous?.resultPreview || "",
          error: asString(payload.error) || "",
        };
        if (existingIndex >= 0) items[existingIndex] = item;
        else items.push(item);
        lastSegmentKind = "";
        break;
      }
      case "run.finished": {
        const status = asString(payload.status);
        const error = asString(payload.error);
        if (status === "blocked") {
          items.push({ kind: "notice", key: `notice-${ev.seq}`, status: "blocked", title: t("agent.transcript.runStatusBlocked"), detail: asString(payload.terminal_reason) });
        } else if (status === "stalled") {
          items.push({ kind: "notice", key: `notice-${ev.seq}`, status: "stalled", title: t("agent.transcript.runStatusStalled"), detail: error || asString(payload.terminal_reason) });
        } else if (status === "budget_exhausted") {
          items.push({ kind: "notice", key: `notice-${ev.seq}`, status: "budget_exhausted", title: t("agent.transcript.runStatusBudget"), detail: error || asString(payload.terminal_reason) });
        } else if (status === "chat_only") {
          items.push({ kind: "notice", key: `notice-${ev.seq}`, status: "chat_only", title: t("agent.transcript.runStatusChatOnly"), detail: asString(payload.terminal_reason) });
        } else if (status === "cancelled") {
          items.push({ kind: "notice", key: `notice-${ev.seq}`, status: "cancelled", title: t("agent.transcript.cancelledTitle"), detail: asString(payload.terminal_reason) });
        } else if (status === "timeout") {
          items.push({ kind: "notice", key: `notice-${ev.seq}`, status: "timeout", title: t("agent.transcript.runStatusTimeout"), detail: asString(payload.terminal_reason) });
        } else if (status === "max_turns") {
          items.push({ kind: "notice", key: `notice-${ev.seq}`, status: "max_turns", title: t("agent.transcript.runStatusMaxTurns"), detail: asString(payload.terminal_reason) });
        } else if (status === "stopped") {
          items.push({ kind: "notice", key: `notice-${ev.seq}`, status: "stopped", title: t("agent.transcript.runStatusStopped"), detail: asString(payload.terminal_reason) });
        } else if (status === "failed" || error) {
          items.push({ kind: "error", key: `error-${ev.seq}`, status: status || "failed", message: error || asString(payload.terminal_reason) });
        }
        lastSegmentKind = "";
        lastSegmentRun = "";
        break;
      }
      case "run.interrupted":
        items.push({ kind: "notice", key: `notice-${ev.seq}`, status: "interrupted", title: t("agent.transcript.interruptedTitle"), detail: asString(payload.error) || asString(payload.reason) });
        lastSegmentKind = "";
        break;
      case "archive.created":
        items.push({
          kind: "notice", key: `notice-${ev.seq}`, status: "archive",
          title: t("agent.archive.transcriptCreated", { filename: asString(payload.filename) }),
          detail: asString(payload.reason),
        });
        lastSegmentKind = "";
        break;
      case "archive.failed":
        items.push({
          kind: "error", key: `error-${ev.seq}`, status: "archive_failed",
          message: t("agent.archive.transcriptFailed", { error: asString(payload.error) }),
        });
        lastSegmentKind = "";
        break;
      case "prompt.template_error":
        items.push({
          kind: "notice", key: `notice-${ev.seq}`, status: "prompt_error",
          title: t("agent.transcript.promptTemplateError"),
          detail: asString(payload.error),
        });
        lastSegmentKind = "";
        break;
      case "model.fallback":
        items.push({
          kind: "notice", key: `notice-${ev.seq}`, status: "model",
          title: t("agent.transcript.modelFallback", {
            from: asString(payload.from_model) || asString(payload.from_profile_id),
            to: asString(payload.to_model) || asString(payload.to_profile_id),
          }),
          detail: asString(payload.reason),
        });
        lastSegmentKind = "";
        break;
      case "model.attempt_failed":
        items.push({
          kind: "notice", key: `notice-${ev.seq}`, status: "model",
          title: t("agent.transcript.modelAttemptFailed", {
            attempt: typeof payload.attempt === "number" ? payload.attempt : 1,
            reason: asString(payload.reason),
          }),
          detail: asString(payload.model),
        });
        lastSegmentKind = "";
        break;
      case "skill.loaded":
        items.push({
          kind: "notice", key: `notice-${ev.seq}`, status: "skill", title: t("agent.transcript.eventSkill"),
          detail: `${asString(payload.skill)}${Array.isArray(payload.mcps) && payload.mcps.length ? ` · ${(payload.mcps as unknown[]).join(", ")}` : ""}`,
        });
        lastSegmentKind = "";
        break;
      case "browser.action":
        items.push({
          kind: "notice", key: `notice-${ev.seq}`, status: "browser", title: t("agent.transcript.eventBrowser"),
          detail: `${asString(payload.action)} ${asString(payload.url)}${asString(payload.screenshot) ? ` · ${asString(payload.screenshot)}` : ""}`.trim(),
        });
        lastSegmentKind = "";
        break;
      case "mcp.discovered":
        items.push({
          kind: "notice", key: `notice-${ev.seq}`, status: "mcp", title: t("agent.transcript.eventMcp"),
          detail: `${asString(payload.server)} · ${typeof payload.tools === "number" ? payload.tools : 0}`,
        });
        lastSegmentKind = "";
        break;
      case "pty.opened":
      case "pty.closed":
        items.push({
          kind: "notice", key: `notice-${ev.seq}`, status: "pty", title: t("agent.transcript.eventPty"),
          detail: `${asString(payload.pty_session_id)}${asString(payload.command) ? ` · ${asString(payload.command)}` : ""}`,
        });
        lastSegmentKind = "";
        break;
      default:
        break;
    }
  }
  return items;
}

function runEvents(events: AgentEvent[]): boolean {
  let active = false;
  for (const ev of events) {
    if (ev.type === "run.started") active = true;
    else if (ev.type === "run.finished" || ev.type === "run.interrupted") active = false;
  }
  return active;
}

export type TranscriptStepSegment = { kind: "thinking" | "text"; text: string };

export type TranscriptUnit =
  | { kind: "round"; key: string; round: number }
  | { kind: "item"; key: string; item: TranscriptItem }
  | { kind: "answer"; key: string; text: string; createdAt?: number; runId: string }
  | { kind: "step"; key: string; segments: TranscriptStepSegment[]; summary: string; hasReasoning: boolean };

function firstLine(value: string): string {
  const line = value.split("\n").find(item => item.trim().length > 0) ?? "";
  return line.replace(/\s+/g, " ").trim();
}

/**
 * Render-time grouping on top of the persisted transcript:
 * - every run's last text segment is the answer (RESULT, never folded);
 * - adjacent non-answer thinking/text segments become one collapsible step row
 *   (marked "contains reasoning" when it has thinking), matching prtseek's MessageBlock;
 * - users start a new round: a divider is emitted before round 2+.
 * buildTranscript stays unchanged so the transcript still mirrors persisted events.
 */
export function buildRenderUnits(items: TranscriptItem[], roundOffset = 0): TranscriptUnit[] {
  // A run may contain several assistant segments: a natural text end followed by
  // a host-injected research continuation checkpoint keeps the same run id. The
  // last text of every segment is a visible answer; only earlier texts (which
  // are intermediate narration before a tool call) fold into the step row.
  const answerIndexes = new Set<number>();
  let lastTextIndex = -1;
  const closeSegment = () => {
    if (lastTextIndex >= 0) answerIndexes.add(lastTextIndex);
    lastTextIndex = -1;
  };
  items.forEach((item, index) => {
    if (item.kind === "user" || (item.kind === "notice" && item.status === "continuation")) {
      closeSegment();
      return;
    }
    if (item.kind === "text") lastTextIndex = index;
  });
  closeSegment();
  const units: TranscriptUnit[] = [];
  let pending: TranscriptStepSegment[] = [];
  let round = roundOffset;
  const flushSteps = () => {
    if (pending.length === 0) return;
    const segments = pending;
    pending = [];
    const hasReasoning = segments.some(segment => segment.kind === "thinking");
    const preferred = segments.find(segment => segment.kind === "text") ?? segments[0];
    const summary = firstLine(preferred.text).slice(0, 96);
    units.push({ kind: "step", key: `step-${units.length}-${segments.length}`, segments, summary, hasReasoning });
  };
  items.forEach((item, index) => {
    if (item.kind === "user") {
      flushSteps();
      round += 1;
      if (round > 1) units.push({ kind: "round", key: `round-${round}-${item.key}`, round });
      units.push({ kind: "item", key: item.key, item });
      return;
    }
    if (item.kind === "thinking") {
      pending.push({ kind: "thinking", text: item.text });
      return;
    }
    if (item.kind === "text") {
      const isAnswer = answerIndexes.has(index);
      if (isAnswer) {
        flushSteps();
        units.push({ kind: "answer", key: item.key, text: item.text, createdAt: item.createdAt, runId: item.runId });
      } else {
        pending.push({ kind: "text", text: item.text });
      }
      return;
    }
    flushSteps();
    units.push({ kind: "item", key: item.key, item });
  });
  flushSteps();
  return units;
}

function isApprovalExpired(item: { status: string; expiresAt: number }, nowMs: number): boolean {
  return item.status === "pending" && item.expiresAt > 0 && nowMs / 1000 >= item.expiresAt;
}

export function AgentChatView({ sessionId, draftRequest, selectSession }: Props) {
  const [sessions, setSessions] = useState<AgentSession[]>([]);
  const [sessionsLoading, setSessionsLoading] = useState(true);
  const [sessionsError, setSessionsError] = useState<unknown>(null);
  const [search, setSearch] = useState("");
  const [renamingId, setRenamingId] = useState("");
  const [renameDraft, setRenameDraft] = useState("");

  const [models, setModels] = useState<AgentModelProfile[]>([]);
  const [modelsError, setModelsError] = useState<unknown>(null);
  const [draftModel, setDraftModel] = useState("");
  const [roles, setRoles] = useState<AgentRole[]>([]);
  const [rolesError, setRolesError] = useState<unknown>(null);
  const [draftRole, setDraftRole] = useState("triage");
  const [children, setChildren] = useState<AgentChild[]>([]);
  const [childrenError, setChildrenError] = useState<unknown>(null);
  const [cancellingChild, setCancellingChild] = useState<Record<string, boolean>>({});

  const [events, setEvents] = useState<AgentEvent[]>([]);
  const [eventsLoading, setEventsLoading] = useState(false);
  const [eventsError, setEventsError] = useState<unknown>(null);
  const [loadedSessionId, setLoadedSessionId] = useState("");
  const lastSeqRef = useRef(0);

  const [overview, setOverview] = useState<AgentOverview | null>(null);
  const [overviewError, setOverviewError] = useState<unknown>(null);

  const [draft, setDraft] = useState("");
  const [libraryDrafts, setLibraryDrafts] = useState<Array<{ id: string; challengeId: string; title: string; files: string[]; attachments: AgentAttachment[] }>>([]);
  const [libraryOpen, setLibraryOpen] = useState(false);
  const [libraryList, setLibraryList] = useState<LibraryChallenge[]>([]);
  const [librarySearch, setLibrarySearch] = useState("");
  const [libraryBusy, setLibraryBusy] = useState("");
  const [libraryLoading, setLibraryLoading] = useState(false);
  const [libraryNotice, setLibraryNotice] = useState("");
  const [sendKeyMode, setSendKeyModeState] = useState<SendKeyMode>(() => getSendKeyMode());
  const [draftLoadedKey, setDraftLoadedKey] = useState("");
  const draftKey = sessionId || "draft";
  const draftStorageKey = `cobble.composer.draft.${draftKey}`;
  const [files, setFiles] = useState<File[]>([]);
  const [pendingUploads, setPendingUploads] = useState<AgentAttachment[]>([]);
  const [uploadedForSession, setUploadedForSession] = useState<string | null>(null);
  const [sending, setSending] = useState(false);
  const [stopping, setStopping] = useState(false);
  const [actionError, setActionError] = useState<unknown>(null);
  const [dragOver, setDragOver] = useState(false);
  const [mobileList, setMobileList] = useState(false);
  const [visibleCount, setVisibleCount] = useState(TRANSCRIPT_PAGE);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [childExpanded, setChildExpanded] = useState<Record<string, boolean>>({});
  const [btwVisibleCount, setBtwVisibleCount] = useState(BTW_PAGE);

  const [expandedTools, setExpandedTools] = useState<Set<string>>(new Set());
  const [toolDetails, setToolDetails] = useState<Record<string, { loading: boolean; error?: unknown; data?: AgentToolRun }>>({});
  const [deciding, setDeciding] = useState<Record<string, boolean>>({});
  const [approvalNotes, setApprovalNotes] = useState<Record<string, string>>({});
  const [pinBusy, setPinBusy] = useState("");
  const [btwOpen, setBtwOpen] = useState(false);
  const [btwApprovalId, setBtwApprovalId] = useState("");
  const [btwQuestion, setBtwQuestion] = useState("");
  const [btwItems, setBtwItems] = useState<AgentSideQuestion[]>([]);
  const [btwLoading, setBtwLoading] = useState(false);
  const [btwBusy, setBtwBusy] = useState(false);
  const [btwError, setBtwError] = useState<unknown>(null);
  const [btwWidth, setBtwWidth] = useState(() => (typeof window === "undefined" ? 380 : Math.min(620, Math.max(280, Math.round(window.innerWidth * 0.38)))));
  const [btwDragging, setBtwDragging] = useState(false);
  const [archives, setArchives] = useState<AgentArchive[]>([]);
  const [archivesError, setArchivesError] = useState<unknown>(null);
  const [archiveBusy, setArchiveBusy] = useState("");
  const [archiveNotice, setArchiveNotice] = useState("");

  const [filesOpen, setFilesOpen] = useState(false);
  const [filesList, setFilesList] = useState<AgentFile[]>([]);
  const [filesLoading, setFilesLoading] = useState(false);
  const [filesError, setFilesError] = useState<unknown>(null);
  const [previewPath, setPreviewPath] = useState("");
  const [previewSessionId, setPreviewSessionId] = useState("");
  const [preview, setPreview] = useState<AgentFileContent | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState<unknown>(null);

  const [clock, setClock] = useState(Date.now());
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const autoSelectDone = useRef(false);
  const idemRef = useRef("");
  const nearBottomRef = useRef(true);
  const pendingAnchorRef = useRef<{ height: number; top: number } | null>(null);
  const sessionsSeqRef = useRef(0);
  const dragDepthRef = useRef(0);
  const filesDialogRef = useRef<HTMLDivElement | null>(null);
  const libraryDialogRef = useRef<HTMLDivElement | null>(null);

  const openSession = useCallback((id: string) => {
    selectSession(id);
    setMobileList(false);
  }, [selectSession]);

  const closeFiles = useCallback(() => {
    setFilesOpen(false);
    setPreviewPath("");
    setPreviewSessionId("");
    setPreview(null);
    setPreviewError(null);
  }, []);

  useModalFocus(filesOpen, closeFiles, filesDialogRef);
  useModalFocus(libraryOpen, () => setLibraryOpen(false), libraryDialogRef);

  const applyLibraryDraft = useCallback((item: LibraryDraftItem) => {
    const addition = item.text.trim();
    if (addition) {
      setDraft(current => (current.trim() ? `${current}\n\n${addition}` : addition));
    }
    setLibraryDrafts(current => [
      ...current.filter(entry => entry.id !== item.id),
      { id: item.id, challengeId: item.challengeId, title: item.title, files: item.files, attachments: item.attachments ?? [] },
    ]);
    setLibraryNotice(t("agent.composer.libraryPicked", { title: item.title, files: String(item.files.length) }));
    consumeLibraryDraft(item.id);
  }, []);

  useEffect(() => {
    const onChange = () => setSendKeyModeState(getSendKeyMode());
    window.addEventListener(SEND_KEY_EVENT, onChange);
    return () => window.removeEventListener(SEND_KEY_EVENT, onChange);
  }, []);

  // Composer draft persistence: restore when the session (or draft) changes and
  // save only after the restore for that key has happened, so switching sessions
  // never copies one session's draft into another.
  useEffect(() => {
    let saved = "";
    try {
      saved = window.localStorage.getItem(draftStorageKey) ?? "";
    } catch {
      saved = "";
    }
    setDraft(saved);
    setDraftLoadedKey(draftKey);
  }, [draftKey, draftStorageKey]);

  useEffect(() => {
    if (draftLoadedKey !== draftKey) return;
    try {
      if (draft) window.localStorage.setItem(draftStorageKey, draft);
      else window.localStorage.removeItem(draftStorageKey);
    } catch {
      // Storage may be unavailable; the draft still lives in memory.
    }
  }, [draft, draftKey, draftLoadedKey, draftStorageKey]);

  // Library selections belong to the session (or draft) they were queued for;
  // switching sessions must not carry a queued statement/attachments across.
  useEffect(() => {
    setLibraryDrafts([]);
    setLibraryNotice("");
  }, [sessionId]);

  useEffect(() => {
    const applyQueued = () => {
      for (const item of peekLibraryDrafts(sessionId)) applyLibraryDraft(item);
    };
    applyQueued();
    window.addEventListener(LIBRARY_DRAFT_EVENT, applyQueued);
    return () => window.removeEventListener(LIBRARY_DRAFT_EVENT, applyQueued);
  }, [sessionId, applyLibraryDraft]);


  useEffect(() => {
    if (!libraryOpen) return;
    const controller = new AbortController();
    setLibraryLoading(true);
    const timer = window.setTimeout(() => {
      phase4AdminApi
        .listLibrary(librarySearch.trim(), controller.signal)
        .then(setLibraryList)
        .catch((cause: unknown) => {
          if (!controller.signal.aborted) setActionError(cause);
        })
        .finally(() => {
          if (!controller.signal.aborted) setLibraryLoading(false);
        });
    }, 150);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [libraryOpen, librarySearch]);

  const session = useMemo(() => sessions.find(item => item.id === sessionId) ?? null, [sessions, sessionId]);
  const defaultModel = useMemo(() => models.find(item => item.is_default) ?? models[0], [models]);
  const running = useMemo(() => runEvents(events) || overview?.running === true, [events, overview?.running]);
  const transcript = useMemo(() => buildTranscript(events), [events]);
  const hasDelegations = useMemo(() => events.some(ev => ev.type.startsWith("delegation.")) || children.length > 0, [events, children.length]);
  const roleByKey = useMemo(() => new Map(roles.map(role => [role.key, role])), [roles]);
  const roleKey = session?.agent_key || draftRole || "triage";
  const selectedRole = roleByKey.get(roleKey) ?? null;
  const roleLabel = useCallback((key: string) => roleByKey.get(key)?.name ?? key, [roleByKey]);
  const formatRoleBudget = useCallback((seconds: number) => {
    if (seconds >= 3600) return t("agent.role.budgetHours", { hours: Math.round((seconds / 3600) * 10) / 10 });
    return t("agent.role.budgetMinutes", { minutes: Math.round(seconds / 60) });
  }, []);
  const hasResearchPanel = useMemo(() => {
    const research = overview?.research;
    if (!research) return false;
    return Boolean(research.run || research.objective || (research.entries && research.entries.length > 0) || (research.completion_criteria && research.completion_criteria.length > 0));
  }, [overview?.research]);

  // Session list responses are applied only when they belong to the newest
  // request: a poll that started before a delete must not resurrect the row.
  const refreshSessions = useCallback(async (signal?: AbortSignal) => {
    const seq = sessionsSeqRef.current + 1;
    sessionsSeqRef.current = seq;
    try {
      const list = await agentApi.listSessions(signal);
      if (seq !== sessionsSeqRef.current) return;
      setSessions(list);
      setSessionsError(null);
    } catch (cause) {
      if (signal?.aborted || seq !== sessionsSeqRef.current) return;
      setSessionsError(cause);
    } finally {
      if (seq === sessionsSeqRef.current) setSessionsLoading(false);
    }
  }, []);

  const refreshOverview = useCallback(async (sid: string, signal?: AbortSignal) => {
    try {
      const value = await agentApi.getOverview(sid, signal);
      setOverview(value);
      setOverviewError(null);
    } catch (cause) {
      if (signal?.aborted) return;
      setOverviewError(cause);
    }
  }, []);

  const refreshChildren = useCallback(async (sid: string, signal?: AbortSignal) => {
    if (!sid) {
      setChildren([]);
      return;
    }
    try {
      const list = await agentApi.listChildren(sid, signal);
      setChildren(list);
      setChildrenError(null);
    } catch (cause) {
      if (signal?.aborted) return;
      setChildrenError(cause);
    }
  }, []);

  const refreshIncremental = useCallback(async (sid: string, signal?: AbortSignal) => {
    try {
      const result = await agentApi.listEvents(sid, lastSeqRef.current, 1000, signal);
      if (result.events.length > 0) {
        lastSeqRef.current = Math.max(lastSeqRef.current, result.next_seq);
        setEvents(prev => {
          const seen = new Set(prev.map(ev => ev.seq));
          const fresh = result.events.filter(ev => !seen.has(ev.seq));
          return fresh.length > 0 ? [...prev, ...fresh] : prev;
        });
      }
      setEventsError(null);
    } catch (cause) {
      if (signal?.aborted) return;
      setEventsError(cause);
    }
    await refreshOverview(sid, signal);
  }, [refreshOverview]);

  // Sessions and models load once; sessions refresh again after mutations.
  useEffect(() => {
    const controller = new AbortController();
    void refreshSessions(controller.signal);
    void agentApi.listModels(controller.signal).then(list => {
      setModels(list);
      setModelsError(null);
    }).catch(cause => {
      if (!controller.signal.aborted) setModelsError(cause);
    });
    void agentApi.listRoles(controller.signal).then(list => {
      setRoles(list);
      setRolesError(null);
    }).catch(cause => {
      if (!controller.signal.aborted) setRolesError(cause);
    });
    return () => controller.abort();
  }, [refreshSessions]);

  useEffect(() => {
    if (draftModel || !defaultModel) return;
    setDraftModel(defaultModel.id);
  }, [defaultModel, draftModel]);

  // Restore the latest session on first load unless the operator explicitly
  // asked for a new draft (draftRequest > 0) or a session is already in the URL.
  useEffect(() => {
    if (sessionsLoading || autoSelectDone.current) return;
    autoSelectDone.current = true;
    if (!sessionId && draftRequest === 0 && sessions.length > 0) {
      openSession(sessions[0].id);
    }
  }, [sessions, sessionsLoading, sessionId, draftRequest, openSession]);

  // Reset per-session state and load the full event history.
  useEffect(() => {
    let cancelled = false;
    const controller = new AbortController();
    setEvents([]);
    setOverview(null);
    setEventsError(null);
    setOverviewError(null);
    setToolDetails({});
    setExpandedTools(new Set());
    setDeciding({});
    setApprovalNotes({});
    setChildren([]);
    setChildrenError(null);
    setVisibleCount(TRANSCRIPT_PAGE);
    setLoadingOlder(false);
    setChildExpanded({});
    setBtwVisibleCount(BTW_PAGE);
    setBtwOpen(false);
    pendingAnchorRef.current = null;
    nearBottomRef.current = true;
    lastSeqRef.current = 0;
    setLoadedSessionId("");
    if (!sessionId) {
      setLoadedSessionId("");
      return () => controller.abort();
    }
    setEventsLoading(true);
    void (async () => {
      try {
        let after = 0;
        const collected: AgentEvent[] = [];
        for (let page = 0; page < 20; page += 1) {
          const result = await agentApi.listEvents(sessionId, after, 1000, controller.signal);
          if (cancelled) return;
          collected.push(...result.events);
          if (result.events.length === 0 || result.next_seq <= after) break;
          after = result.next_seq;
        }
        if (cancelled) return;
        lastSeqRef.current = after;
        setEvents(collected);
        setEventsError(null);
        setLoadedSessionId(sessionId);
        await refreshOverview(sessionId, controller.signal);
      } catch (cause) {
        if (!cancelled) {
          setEventsError(cause);
          setLoadedSessionId(sessionId);
        }
      } finally {
        if (!cancelled) setEventsLoading(false);
      }
    })();
    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [sessionId, refreshOverview]);

  // Incremental polling by seq: fast while a run is active, slow when idle.
  useEffect(() => {
    if (!sessionId || loadedSessionId !== sessionId) return undefined;
    let cancelled = false;
    let timer: number | undefined;
    const delay = running ? 650 : 2000;
    const tick = async () => {
      if (cancelled) return;
      try {
        const result = await agentApi.listEvents(sessionId, lastSeqRef.current, 1000);
        if (cancelled) return;
        let newEvents: AgentEvent[] = [];
        if (result.events.length > 0) {
          lastSeqRef.current = Math.max(lastSeqRef.current, result.next_seq);
          newEvents = result.events;
          setEvents(prev => {
            const seen = new Set(prev.map(ev => ev.seq));
            const fresh = newEvents.filter(ev => !seen.has(ev.seq));
            return fresh.length > 0 ? [...prev, ...fresh] : prev;
          });
        }
        setEventsError(null);
        await refreshOverview(sessionId);
        if (newEvents.some(ev => ev.type === "run.finished" || ev.type === "run.interrupted" || ev.type === "session.updated" || ev.type === "message.user")) {
          void refreshSessions();
        }
      } catch (cause) {
        if (!cancelled) setEventsError(cause);
      } finally {
        if (!cancelled) timer = window.setTimeout(tick, delay);
      }
    };
    timer = window.setTimeout(tick, delay);
    return () => {
      cancelled = true;
      if (timer !== undefined) window.clearTimeout(timer);
    };
  }, [sessionId, loadedSessionId, running, refreshOverview, refreshSessions]);

  // Child agent rail: poll the core children API while a session is open.
  useEffect(() => {
    if (!sessionId || loadedSessionId !== sessionId) return undefined;
    let cancelled = false;
    const tick = async () => {
      if (cancelled) return;
      await refreshChildren(sessionId);
    };
    void tick();
    const timer = window.setInterval(() => void tick(), 1500);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [sessionId, loadedSessionId, refreshChildren]);

  // Live duration clock while running.
  useEffect(() => {
    if (!running) return undefined;
    const timer = window.setInterval(() => setClock(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [running]);

  // Keep the stop button in sync with the run lifecycle.
  useEffect(() => {
    if (!running && stopping) setStopping(false);
  }, [running, stopping]);

  // Auto-scroll to the newest transcript entry while the operator is near the bottom.
  useEffect(() => {
    const element = scrollRef.current;
    if (!element || !nearBottomRef.current) return;
    element.scrollTop = element.scrollHeight;
  }, [transcript, running]);

  // Loading older records prepends entries: restore the reading offset so the
  // viewport does not jump to a different message.
  useIsomorphicLayoutEffect(() => {
    const element = scrollRef.current;
    const anchor = pendingAnchorRef.current;
    if (!element || !anchor) return;
    element.scrollTop = anchor.top + (element.scrollHeight - anchor.height);
    pendingAnchorRef.current = null;
    setLoadingOlder(false);
    nearBottomRef.current = element.scrollHeight - element.scrollTop - element.clientHeight <= 80;
  }, [visibleCount, transcript.length]);

  useEffect(() => {
    if (loadingOlder && transcript.length <= visibleCount) setLoadingOlder(false);
  }, [loadingOlder, transcript.length, visibleCount]);

  // Auto-resize the composer textarea.
  useEffect(() => {
    const element = textareaRef.current;
    if (!element) return;
    element.style.height = "auto";
    element.style.height = `${Math.min(element.scrollHeight, 200)}px`;
  }, [draft]);

  const startDraft = () => {
    // The operator explicitly asked for a new draft; never let the initial
    // auto-select effect pull an existing session back in while sessions load.
    autoSelectDone.current = true;
    setDraft("");
    setFiles([]);
    setPendingUploads([]);
    setUploadedForSession(null);
    idemRef.current = "";
    setActionError(null);
    setDraftModel(defaultModel?.id ?? "");
    setDraftRole("triage");
    setMobileList(false);
    openSession("");
  };

  const addFiles = (incoming: File[]) => {
    if (incoming.length === 0) return;
    setFiles(prev => {
      const seen = new Set(prev.map(file => `${file.name}:${file.size}:${file.lastModified}`));
      const next = [...prev];
      for (const file of incoming) {
        const key = `${file.name}:${file.size}:${file.lastModified}`;
        if (!seen.has(key)) {
          seen.add(key);
          next.push(file);
        }
      }
      return next;
    });
    setPendingUploads([]);
    setUploadedForSession(null);
    idemRef.current = "";
  };

  const removeFile = (index: number) => {
    setFiles(prev => prev.filter((_, i) => i !== index));
    setPendingUploads([]);
    setUploadedForSession(null);
    idemRef.current = "";
  };

  const onFileInput = (event: ChangeEvent<HTMLInputElement>) => {
    addFiles(Array.from(event.target.files ?? []));
    event.target.value = "";
  };

  const onDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    dragDepthRef.current = 0;
    setDragOver(false);
    addFiles(Array.from(event.dataTransfer.files ?? []));
  };

  const send = async () => {
    const text = draft.trim();
    if ((!text && files.length === 0) || sending) return;
    nearBottomRef.current = true;
    setSending(true);
    setActionError(null);
    let sid = sessionId;
    try {
      if (!sid) {
        const created = await agentApi.createSession({
          model_profile_id: draftModel || defaultModel?.id || "default",
          agent_key: draftRole || "triage",
        });
        sid = created.id;
        setSessions(prev => [created, ...prev.filter(item => item.id !== created.id)]);
        openSession(created.id);
      }
      let attachments: AgentAttachment[] = [];
      if (files.length > 0) {
        if (uploadedForSession === sid && pendingUploads.length === files.length) {
          attachments = pendingUploads;
        } else {
          attachments = await agentApi.uploadFiles(sid, files);
          setPendingUploads(attachments);
          setUploadedForSession(sid);
        }
      }
      // Library materials: attach selected challenge files exactly once. An
      // existing session already attached them when the challenge was picked;
      // a new session attaches them here before the message is sent.
      const libraryAttachments: AgentAttachment[] = [];
      for (const item of libraryDrafts) {
        if (item.attachments.length > 0) {
          libraryAttachments.push(...item.attachments);
        } else if (item.files.length > 0) {
          const attached = await phase4AdminApi.attachLibraryFiles(sid, item.challengeId, item.files);
          libraryAttachments.push(...attached.uploads);
        }
      }
      attachments = [...attachments, ...libraryAttachments];
      if (!idemRef.current) {
        idemRef.current = globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random().toString(16).slice(2)}`;
      }
      await agentApi.sendMessage(sid, {
        content: text,
        idempotency_key: idemRef.current,
        attachments: attachments.map(item => ({ id: item.id, name: item.name })),
        interrupt: running,
        ...(session ? {} : { model_profile_id: draftModel || defaultModel?.id || undefined }),
      });
      setDraft("");
      setFiles([]);
      setLibraryDrafts([]);
      setLibraryNotice("");
      setPendingUploads([]);
      setUploadedForSession(null);
      idemRef.current = "";
      setOverview(prev => (prev ? { ...prev, running: true } : prev));
      await refreshIncremental(sid);
      void refreshSessions();
    } catch (cause) {
      setActionError(cause);
    } finally {
      setSending(false);
    }
  };

  // Stopping is asynchronous: the request does not flip "running"; we keep the
  // button disabled ("stopping...") until polling observes the terminal run, so a
  // second click cannot race the first.
  const stop = async () => {
    if (!sessionId || stopping) return;
    setStopping(true);
    setActionError(null);
    try {
      await agentApi.stopSession(sessionId);
      await refreshIncremental(sessionId);
    } catch (cause) {
      setActionError(cause);
      setStopping(false);
    }
  };

  const onComposerKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return;
    const wantsSend = sendKeyMode === "ctrl"
      ? event.key === "Enter" && (event.ctrlKey || event.metaKey)
      : event.key === "Enter" && !event.shiftKey;
    if (wantsSend) {
      event.preventDefault();
      void send();
    }
  };

  const pickLibrary = async (challenge: LibraryChallenge) => {
    setActionError(null);
    setLibraryBusy(challenge.id);
    try {
      let attachments: AgentAttachment[] = [];
      if (sessionId) {
        const attached = await phase4AdminApi.attachLibraryFiles(sessionId, challenge.id);
        attachments = attached.uploads;
      }
      const meta = [challenge.category, challenge.source, challenge.flag_format].filter(Boolean).join(" · ");
      const text = `# ${challenge.title}${challenge.description.trim() ? `\n\n${challenge.description.trim()}` : ""}${meta ? `\n\n${meta}` : ""}`;
      applyLibraryDraft({
        id: `lib-pick-${Date.now()}`,
        challengeId: challenge.id,
        title: challenge.title,
        text: `\n\n${text}\n`,
        files: challenge.files.map(file => file.name),
        attachments,
        sessionId: sessionId || undefined,
        createdAt: Date.now(),
      });
      setLibraryOpen(false);
    } catch (cause) {
      setActionError(cause);
    } finally {
      setLibraryBusy("");
    }
  };

  const startRename = (item: AgentSession) => {
    setRenamingId(item.id);
    setRenameDraft(item.title);
  };

  const commitRename = async () => {
    const id = renamingId;
    if (!id) return;
    const title = renameDraft.trim();
    setRenamingId("");
    if (!title) return;
    setActionError(null);
    try {
      const updated = await agentApi.updateSession(id, { title });
      setSessions(prev => prev.map(item => (item.id === id ? { ...item, ...updated } : item)));
      if (overview && overview.session.id === id) setOverview({ ...overview, session: { ...overview.session, title: updated.title } });
    } catch (cause) {
      setActionError(cause);
    }
  };

  const changeModel = async (modelId: string) => {
    if (!sessionId || !session) {
      setDraftModel(modelId);
      return;
    }
    setActionError(null);
    try {
      const updated = await agentApi.updateSession(sessionId, { model_profile_id: modelId });
      setSessions(prev => prev.map(item => (item.id === sessionId ? { ...item, ...updated } : item)));
      if (overview) setOverview({ ...overview, session: { ...overview.session, model_profile_id: updated.model_profile_id } });
    } catch (cause) {
      setActionError(cause);
    }
  };

  const togglePin = async (item: AgentSession) => {
    if (pinBusy === item.id) return;
    setPinBusy(item.id);
    setActionError(null);
    try {
      await agentApi.pinSession(item.id, !(item.pinned_at && item.pinned_at > 0));
      await refreshSessions();
    } catch (cause) {
      setActionError(cause);
    } finally {
      setPinBusy("");
    }
  };

  const removeSession = async (item: AgentSession) => {
    if (!window.confirm(t("agent.session.deleteConfirm", { title: item.title || item.id }))) return;
    setActionError(null);
    try {
      await agentApi.deleteSession(item.id);
      const remaining = sessions.filter(entry => entry.id !== item.id);
      setSessions(remaining);
      if (sessionId === item.id) {
        openSession(remaining[0]?.id ?? "");
      }
      setBtwItems(prev => prev.filter(entry => entry.session_id !== item.id));
      // Reconcile with server truth; this also supersedes in-flight list polls.
      await refreshSessions();
    } catch (cause) {
      setActionError(cause);
    }
  };

  const toggleTool = async (toolRunId: string) => {
    const wasExpanded = expandedTools.has(toolRunId);
    setExpandedTools(prev => {
      const next = new Set(prev);
      if (next.has(toolRunId)) next.delete(toolRunId);
      else next.add(toolRunId);
      return next;
    });
    if (wasExpanded || !sessionId || !toolRunId) return;
    if (toolDetails[toolRunId]?.data || toolDetails[toolRunId]?.loading) return;
    setToolDetails(prev => ({ ...prev, [toolRunId]: { loading: true } }));
    try {
      const data = await agentApi.getToolRun(sessionId, toolRunId);
      setToolDetails(prev => ({ ...prev, [toolRunId]: { loading: false, data } }));
    } catch (cause) {
      setToolDetails(prev => ({ ...prev, [toolRunId]: { loading: false, error: cause } }));
    }
  };

  const retryToolDetail = async (toolRunId: string) => {
    if (!sessionId) return;
    setToolDetails(prev => ({ ...prev, [toolRunId]: { loading: true } }));
    try {
      const data = await agentApi.getToolRun(sessionId, toolRunId);
      setToolDetails(prev => ({ ...prev, [toolRunId]: { loading: false, data } }));
    } catch (cause) {
      setToolDetails(prev => ({ ...prev, [toolRunId]: { loading: false, error: cause } }));
    }
  };

  const decideApproval = async (approvalId: string, decision: "approve" | "reject") => {
    if (!sessionId || !approvalId || deciding[approvalId]) return;
    setDeciding(prev => ({ ...prev, [approvalId]: true }));
    setActionError(null);
    try {
      await agentApi.decideApproval(approvalId, decision, approvalNotes[approvalId] ?? "");
      await refreshIncremental(sessionId);
    } catch (cause) {
      setActionError(cause);
    } finally {
      setDeciding(prev => ({ ...prev, [approvalId]: false }));
    }
  };

  const cancelChild = async (childId: string) => {
    if (!sessionId || !childId || cancellingChild[childId]) return;
    setCancellingChild(prev => ({ ...prev, [childId]: true }));
    setActionError(null);
    try {
      await agentApi.cancelChild(sessionId, childId);
      await refreshChildren(sessionId);
      await refreshIncremental(sessionId);
    } catch (cause) {
      setActionError(cause);
    } finally {
      setCancellingChild(prev => {
        const next = { ...prev };
        delete next[childId];
        return next;
      });
    }
  };

  const loadFiles = useCallback(async () => {
    if (!sessionId) return;
    setFilesLoading(true);
    setFilesError(null);
    try {
      const list = await agentApi.listFiles(sessionId, true);
      setFilesList(list);
    } catch (cause) {
      setFilesError(cause);
    } finally {
      setFilesLoading(false);
    }
  }, [sessionId]);

  const loadArchives = useCallback(async () => {
    if (!sessionId) {
      setArchives([]);
      return;
    }
    setArchivesError(null);
    try {
      setArchives(await agentApi.listArchives(sessionId));
    } catch (cause) {
      setArchivesError(cause);
    }
  }, [sessionId]);

  const openFiles = () => {
    setFilesOpen(true);
    setPreviewPath("");
    setPreviewSessionId("");
    setPreview(null);
    setPreviewError(null);
    void loadFiles();
    void loadArchives();
  };

  const createArchiveNow = async () => {
    if (!sessionId || archiveBusy) return;
    setArchiveBusy("create");
    setArchiveNotice("");
    setArchivesError(null);
    try {
      const archive = await agentApi.createArchive(sessionId, "explicit");
      setArchiveNotice(t("agent.archive.created", { id: archive.id, count: String(archive.item_count) }));
      await loadArchives();
    } catch (cause) {
      setActionError(cause);
    } finally {
      setArchiveBusy("");
    }
  };

  const deleteArchiveNow = async (archiveId: string) => {
    if (!window.confirm(t("agent.archive.deleteConfirm"))) return;
    setArchiveBusy(archiveId);
    setArchivesError(null);
    try {
      await agentApi.deleteArchive(archiveId);
      await loadArchives();
    } catch (cause) {
      setArchivesError(cause);
    } finally {
      setArchiveBusy("");
    }
  };

  const restoreArchiveNow = async (archiveId: string) => {
    if (archiveBusy) return;
    setArchiveBusy(`restore:${archiveId}`);
    setArchiveNotice("");
    setArchivesError(null);
    try {
      const result = await agentApi.restoreAgentArchive(archiveId);
      setArchiveNotice(t("agent.archive.restored", {
        id: result.session.id,
        messages: String(result.restore.messages_restored),
        files: String(result.restore.files_restored),
      }));
      await refreshSessions();
      openSession(result.session.id);
      setFilesOpen(false);
    } catch (cause) {
      setArchivesError(cause);
    } finally {
      setArchiveBusy("");
    }
  };

  const refreshSideQuestions = useCallback(async (signal?: AbortSignal) => {
    if (!sessionId) {
      setBtwItems([]);
      return;
    }
    setBtwLoading(true);
    try {
      setBtwItems(await agentApi.listSideQuestions(sessionId, signal));
      setBtwError(null);
    } catch (cause) {
      if (!signal?.aborted) setBtwError(cause);
    } finally {
      if (!signal?.aborted) setBtwLoading(false);
    }
  }, [sessionId]);

  useEffect(() => {
    if (!btwOpen || !sessionId) return undefined;
    const controller = new AbortController();
    void refreshSideQuestions(controller.signal);
    const timer = window.setInterval(() => { void refreshSideQuestions(controller.signal); }, 2000);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [btwOpen, sessionId, refreshSideQuestions]);

  // Esc closes the side-question panel (unless a modal dialog is on top), and the
  // draggable width is kept within 280px..65% of the viewport on resize.
  useEffect(() => {
    if (!btwOpen) return undefined;
    const onKey = (event: globalThis.KeyboardEvent) => {
      if (event.key !== "Escape") return;
      if (document.querySelector('[role="dialog"][aria-modal="true"]')) return;
      setBtwOpen(false);
    };
    const onResize = () => setBtwWidth(current => Math.min(Math.round(window.innerWidth * 0.65), Math.max(280, current)));
    window.addEventListener("keydown", onKey);
    window.addEventListener("resize", onResize);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("resize", onResize);
    };
  }, [btwOpen]);

  const openBtw = (approvalId = "") => {
    setBtwApprovalId(approvalId);
    setBtwOpen(true);
    setBtwError(null);
    setBtwVisibleCount(BTW_PAGE);
    if (sessionId) {
      const controller = new AbortController();
      void refreshSideQuestions(controller.signal);
    }
  };

  const askBtw = async () => {
    if (!sessionId || !btwQuestion.trim() || btwBusy) return;
    setBtwBusy(true);
    setBtwError(null);
    try {
      await agentApi.askSideQuestion(sessionId, { question: btwQuestion.trim(), approval_id: btwApprovalId || undefined });
      setBtwQuestion("");
      await refreshSideQuestions();
    } catch (cause) {
      setBtwError(cause);
    } finally {
      setBtwBusy(false);
    }
  };

  const cancelBtw = async (questionId: string) => {
    setBtwError(null);
    try {
      await agentApi.cancelSideQuestion(questionId);
      await refreshSideQuestions();
    } catch (cause) {
      setBtwError(cause);
    }
  };

  const clearBtw = async () => {
    if (!sessionId || !window.confirm(t("agent.btw.clearConfirm"))) return;
    setBtwError(null);
    try {
      await agentApi.clearSideQuestions(sessionId);
      setBtwItems([]);
    } catch (cause) {
      setBtwError(cause);
    }
  };

  const previewFile = async (path: string, sourceSessionId?: string) => {
    const sid = sourceSessionId || sessionId;
    if (!sid) return;
    setPreviewPath(path);
    setPreviewSessionId(sid);
    setPreview(null);
    setPreviewError(null);
    setPreviewLoading(true);
    try {
      const content = await agentApi.getFileContent(sid, path);
      setPreview(content);
    } catch (cause) {
      setPreviewError(cause);
    } finally {
      setPreviewLoading(false);
    }
  };

  const filteredSessions = sessions.filter(item => {
    const term = search.trim().toLowerCase();
    if (!term) return true;
    return item.title.toLowerCase().includes(term)
      || item.id.toLowerCase().includes(term)
      || (item.model_profile_id ?? "").toLowerCase().includes(term)
      || (item.agent_key ?? "").toLowerCase().includes(term)
      || roleLabel(item.agent_key || "triage").toLowerCase().includes(term);
  });

  const visibleTranscript = useMemo(() => transcript.slice(Math.max(0, transcript.length - visibleCount)), [transcript, visibleCount]);
  const hiddenCount = Math.max(0, transcript.length - visibleCount);
  const hiddenUserCount = useMemo(() => transcript.slice(0, Math.max(0, transcript.length - visibleCount)).filter(item => item.kind === "user").length, [transcript, visibleCount]);
  const renderUnits = useMemo(() => buildRenderUnits(visibleTranscript, hiddenUserCount), [visibleTranscript, hiddenUserCount]);
  const activity = useMemo(() => latestActivity(events), [events]);
  const approvalItems = useMemo(() => transcript.filter((item): item is ApprovalTranscriptItem => item.kind === "approval"), [transcript]);
  const toolByRunId = useMemo(() => {
    const map = new Map<string, ToolTranscriptItem>();
    for (const item of transcript) if (item.kind === "tool") map.set(item.toolRunId, item);
    return map;
  }, [transcript]);
  const btwSnapshot = useMemo(() => approvalItems.find(item => item.approvalId === btwApprovalId) ?? null, [approvalItems, btwApprovalId]);
  const visibleBtw = btwItems.slice(0, btwVisibleCount);
  const hiddenBtwCount = Math.max(0, btwItems.length - visibleBtw.length);

  const loadOlder = () => {
    if (hiddenCount === 0 || loadingOlder) return;
    const element = scrollRef.current;
    if (element) pendingAnchorRef.current = { height: element.scrollHeight, top: element.scrollTop };
    setLoadingOlder(true);
    setVisibleCount(current => Math.min(transcript.length, current + TRANSCRIPT_PAGE));
  };

  const modelValue = session ? session.model_profile_id || defaultModel?.id || "" : draftModel || defaultModel?.id || "";
  const canSend = !sending && (draft.trim().length > 0 || files.length > 0);
  const durationMs = useMemo(() => {
    if (overview?.latest_run && overview.running && overview.latest_run.started_at > 0) {
      return Math.max(0, clock - overview.latest_run.started_at * 1000);
    }
    return overview?.duration_ms ?? 0;
  }, [overview, clock]);

  const statusLabel = running ? t("agent.status.running") : overview?.session.status === "error" ? t("agent.status.error") : t("agent.status.idle");
  const statusClass = running ? "warn" : overview?.session.status === "error" ? "bad" : "ok";
  const executionState = running ? "running" : (overview?.latest_run?.status || "idle");
  const latestOutcome = overview?.latest_outcome ?? null;
  const latestReason = running ? "" : (overview?.latest_run ? (overview.latest_run.terminal_reason || overview.latest_run.status) : "");
  const cacheReadTokens = overview?.usage.cache_read_tokens ?? 0;
  const totalTokens = (overview?.usage.input_tokens ?? 0) + (overview?.usage.output_tokens ?? 0);
  const callsUsed = overview?.workflow?.model_calls_used ?? 0;
  const callsBudget = overview?.workflow?.model_call_budget ?? 0;
  const activeChildren = overview?.workflow?.active_children ?? overview?.workflow?.active_direct_children ?? 0;
  const hasOutcomeContent = Boolean(latestOutcome && (latestOutcome.summary || latestOutcome.criterion || latestOutcome.verification || (latestOutcome.evidence?.length ?? 0) > 0 || (latestOutcome.artifacts?.length ?? 0) > 0));
  const composerPlaceholder = session
    ? (sendKeyMode === "ctrl" ? t("agent.composer.placeholderCtrl") : t("agent.composer.placeholder"))
    : t("agent.draft.placeholder");
  const activeChildCount = children.filter(child => child.state === "running").length;

  return (
    <div className={cn("agent-chat-shell", mobileList && "mobile-list")} data-testid="page-agent-chat">
      <aside className="agent-session-column" data-testid="agent-session-column">
        <div className="agent-session-head">
          <span className="agent-mono-label">{t("agent.session.manage")}</span>
          <div className="agent-session-actions">
            <Button variant="ghost" size="icon-sm" className="agent-mobile-back" aria-label={t("agent.session.backToChat")} title={t("agent.session.backToChat")} onClick={() => setMobileList(false)} data-testid="agent-mobile-back">
              <ArrowLeft size={15} />
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label={t("agent.overview.refresh")} title={t("agent.overview.refresh")} onClick={() => void refreshSessions()} data-testid="agent-sessions-refresh">
              <RefreshCw size={15} />
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label={t("agent.session.new")} title={t("agent.session.new")} onClick={startDraft} data-testid="agent-session-new">
              <Plus size={16} />
            </Button>
          </div>
        </div>
        <div className="agent-session-new-row">
          <Button className="agent-new-button" onClick={startDraft} data-testid="agent-session-new-full">
            <Plus size={15} />
            {t("agent.session.new")}
          </Button>
        </div>
        <label className="agent-session-search">
          <Search size={14} aria-hidden="true" />
          <input
            data-testid="agent-session-search"
            aria-label={t("agent.session.searchLabel")}
            placeholder={t("agent.session.searchPlaceholder")}
            value={search}
            onChange={event => setSearch(event.target.value)}
          />
        </label>
        <div className="agent-session-list" data-testid="agent-session-list" role="list" aria-label={t("agent.session.listAria")}>
          {sessionsLoading && <div className="agent-state-line" role="status"><Loader2 className="animate-spin" size={14} aria-hidden="true" />{t("agent.loading")}</div>}
          {sessionsError !== null && <ErrorNotice error={sessionsError} retry={() => void refreshSessions()} testId="agent-sessions-error" />}
          {!sessionsLoading && sessions.length === 0 && (
            <div className="agent-empty-block">
              <strong>{t("agent.session.empty")}</strong>
              <p>{t("agent.session.emptyDetail")}</p>
            </div>
          )}
          {!sessionsLoading && sessions.length > 0 && filteredSessions.length === 0 && (
            <div className="agent-empty-block" data-testid="agent-session-no-match">
              <strong>{t("agent.session.noMatch")}</strong>
              <p>{t("agent.session.noMatchDetail")}</p>
            </div>
          )}
          {filteredSessions.map(item => {
            const active = item.id === sessionId;
            const updated = formatMonthDayTime(item.updated_at);
            const title = item.title || t("agent.session.titleFallback");
            return (
              <div
                key={item.id}
                role="listitem"
                className={cn("agent-session-item", active && "selected")}
                data-testid={`agent-session-${item.id}`}
                onClick={() => { if (renamingId !== item.id) openSession(item.id); }}
              >
                {renamingId === item.id ? (
                  <input
                    autoFocus
                    className="agent-session-rename"
                    data-testid={`agent-session-rename-${item.id}`}
                    aria-label={t("agent.session.renamePlaceholder")}
                    placeholder={t("agent.session.renamePlaceholder")}
                    value={renameDraft}
                    onClick={event => event.stopPropagation()}
                    onChange={event => setRenameDraft(event.target.value)}
                    onBlur={() => void commitRename()}
                    onKeyDown={event => {
                      event.stopPropagation();
                      if (event.key === "Enter") {
                        event.preventDefault();
                        void commitRename();
                      }
                      if (event.key === "Escape") setRenamingId("");
                    }}
                  />
                ) : (
                  <>
                    <div className="agent-session-title-row">
                      <button
                        type="button"
                        className="agent-session-open"
                        data-testid={`agent-session-open-${item.id}`}
                        aria-current={active ? "true" : undefined}
                        aria-label={t("agent.session.openAria", { title })}
                        onClick={event => { event.stopPropagation(); openSession(item.id); }}
                      >
                        <strong className="agent-session-title">{title}</strong>
                      </button>
                      <button
                        type="button"
                        className="agent-icon-button"
                        aria-label={t("agent.session.rename")}
                        title={t("agent.session.rename")}
                        data-testid={`agent-session-rename-button-${item.id}`}
                        onClick={event => {
                          event.stopPropagation();
                          startRename(item);
                        }}
                      >
                        <Pencil size={13} />
                      </button>
                      <button
                        type="button"
                        className="agent-icon-button"
                        aria-label={item.pinned_at && item.pinned_at > 0 ? t("agent.session.unpin") : t("agent.session.pin")}
                        aria-pressed={Boolean(item.pinned_at && item.pinned_at > 0)}
                        title={item.pinned_at && item.pinned_at > 0 ? t("agent.session.unpin") : t("agent.session.pin")}
                        data-testid={`agent-session-pin-button-${item.id}`}
                        disabled={pinBusy === item.id}
                        onClick={event => { event.stopPropagation(); void togglePin(item); }}
                      >
                        {item.pinned_at && item.pinned_at > 0 ? <PinOff size={13} /> : <Pin size={13} />}
                      </button>
                      <button
                        type="button"
                        className="agent-icon-button"
                        aria-label={t("agent.session.delete")}
                        title={t("agent.session.delete")}
                        data-testid={`agent-session-delete-button-${item.id}`}
                        onClick={event => { event.stopPropagation(); void removeSession(item); }}
                      >
                        <Trash2 size={13} />
                      </button>
                    </div>
                    <div className="agent-session-meta">
                      <span className="agent-role-mini" data-testid={`agent-session-role-${item.id}`}>{roleLabel(item.agent_key || "triage")}</span>
                      <span>{item.model_profile_id || t("agent.session.modelFallback")}</span>
                      {item.pinned_at && item.pinned_at > 0 && <span className="agent-pill ok" data-testid={`agent-session-pinned-${item.id}`}>{t("agent.session.pinned")}</span>}
                      {item.parent_session_id && <span className="agent-pill">{t("agent.session.child")}</span>}
                      {item.id === sessionId && running && <span className="agent-pill warn">{t("agent.session.busy")}</span>}
                      {typeof item.tokens === "number" && item.tokens > 0 && <span>{formatTokens(item.tokens)}</span>}
                      {updated && <time dateTime={new Date(item.updated_at * 1000).toISOString()} title={t("agent.session.updatedAt", { time: new Date(item.updated_at * 1000).toLocaleString() })}>{updated}</time>}
                    </div>
                  </>
                )}
              </div>
            );
          })}
        </div>
      </aside>

      <section className="agent-main-column">
        <header className="agent-mission-bar" data-testid="agent-mission-bar">
          <div className="agent-mission-title">
            <Button variant="ghost" size="icon-sm" className="agent-mobile-sessions" aria-label={t("agent.session.manage")} title={t("agent.session.manage")} onClick={() => setMobileList(true)} data-testid="agent-mobile-sessions">
              <MessageSquare size={15} />
            </Button>
            <span className="agent-mono-label agent-mission-label" data-testid="agent-mission-label">
              {t("agent.mission")} <span className="agent-mission-sep" aria-hidden="true">/</span>{" "}
              <span data-testid="agent-mission-session">{session ? `SESSION #${shortId(session.id)}` : t("agent.mission.draftLabel")}</span>
            </span>
            <span className="agent-pill role" data-testid="agent-mission-role"><Bot size={11} aria-hidden="true" />{roleLabel(roleKey)}</span>
            {session?.parent_session_id && (
              <Button variant="ghost" size="sm" data-testid="agent-back-parent" onClick={() => openSession(session.parent_session_id)}>
                <ArrowLeft size={13} />
                {t("agent.backParent")}
              </Button>
            )}
          </div>
          <div className="agent-mission-status" role="status" aria-live="polite" data-testid="agent-mission-status" data-live={running ? "true" : "false"}>
            <span className={cn("agent-status-dot", statusClass)} aria-hidden="true" />
            <span data-testid="agent-mission-state">{statusLabel}</span>
            {session && <span className="agent-mission-model">{modelValue || t("agent.session.modelFallback")}</span>}
          </div>
        </header>

        {session && (
          <div className="agent-overview-bar" data-testid="agent-overview">
            <div className="agent-overview-cell">
              <span className="agent-mono-label">{t("agent.overview.execution")}</span>
              <strong data-testid="agent-overview-status" data-state={executionState} title={executionLabel(executionState, running)}>{executionLabel(executionState, running)}</strong>
            </div>
            <div className="agent-overview-cell">
              <span className="agent-mono-label">{t("agent.overview.outcomeShort")}</span>
              <strong data-testid="agent-overview-outcome" data-state={latestOutcome?.state ?? "unverified"} title={outcomeLabel(latestOutcome?.state)}>{outcomeLabel(latestOutcome?.state)}</strong>
            </div>
            <div className="agent-overview-cell">
              <span className="agent-mono-label">{t("agent.overview.elapsed")}</span>
              <strong data-testid="agent-overview-duration">{formatElapsed(durationMs)}</strong>
            </div>
            <div className="agent-overview-cell">
              <span className="agent-mono-label">{t("agent.overview.totalTokens")}</span>
              <strong data-testid="agent-overview-tokens" title={t("agent.overview.totalTokensTitle")}>{formatTokens(totalTokens)}</strong>
            </div>
            {cacheReadTokens > 0 && (
              <div className="agent-overview-cell">
                <span className="agent-mono-label">{t("agent.overview.cache")}</span>
                <strong data-testid="agent-overview-cache" title={t("agent.overview.cacheTitle")}>{formatTokens(cacheReadTokens)}</strong>
              </div>
            )}
            {latestReason && (
              <div className="agent-overview-cell">
                <span className="agent-mono-label">{t("agent.overview.terminal")}</span>
                <strong data-testid="agent-overview-terminal" data-state={latestReason} title={endReasonLabel(latestReason)}>
                  <span className={cn("agent-overview-dot", `tone-${endReasonTone(latestReason)}`)} aria-hidden="true" />
                  {endReasonLabel(latestReason)}
                </strong>
              </div>
            )}
            <div className="agent-overview-cell">
              <span className="agent-mono-label">{t("agent.overview.calls")}</span>
              <strong data-testid="agent-overview-budget" title={t("agent.overview.callsTitle")}>{callsUsed}/{callsBudget}</strong>
            </div>
            {activeChildren > 0 && (
              <div className="agent-overview-cell">
                <span className="agent-mono-label">{t("agent.overview.children")}</span>
                <strong data-testid="agent-overview-children">{t("agent.overview.activeChildren", { count: activeChildren })}</strong>
              </div>
            )}
            <div className="agent-overview-actions">
              {running && (
                <Button variant="destructive" size="sm" data-testid="agent-overview-stop" disabled={stopping} onClick={() => void stop()}>
                  {stopping ? <Loader2 size={13} className="animate-spin" aria-hidden="true" /> : <Square size={13} aria-hidden="true" />}
                  {stopping ? t("agent.composer.stopping") : t("agent.composer.stop")}
                </Button>
              )}
              <Button variant="outline" size="sm" onClick={openFiles} data-testid="agent-open-files">
                <FolderOpen size={14} aria-hidden="true" />
                {t("agent.overview.files")}
              </Button>
              <Button variant="outline" size="sm" onClick={() => void createArchiveNow()} disabled={archiveBusy === "create"} data-testid="agent-create-archive">
                <Download size={14} aria-hidden="true" />
                {archiveBusy === "create" ? t("agent.archive.creating") : t("agent.archive.create")}
              </Button>
              <Button variant="outline" size="sm" onClick={() => openBtw("")} data-testid="agent-open-btw">
                <MessageSquare size={14} aria-hidden="true" />
                {t("agent.btw.open")}
              </Button>
              <Button variant="ghost" size="icon-sm" aria-label={t("agent.overview.refresh")} title={t("agent.overview.refresh")} onClick={() => void refreshIncremental(sessionId)} data-testid="agent-overview-refresh">
                <RefreshCw size={14} />
              </Button>
            </div>
          </div>
        )}
        {session && (
          <div className="agent-activity-line" data-testid="agent-latest-activity" title={activity ? (activity.detail ? `${activity.label} · ${activity.detail}` : activity.label) : t("agent.overview.noActivity")}>
            <span className="agent-mono-label">{t("agent.overview.latestActivity")}</span>
            <span className="agent-activity-text">{activity ? `${activity.label}${activity.detail ? ` · ${activity.detail}` : ""}` : t("agent.overview.noActivity")}</span>
          </div>
        )}
        {archiveNotice && <div className="agent-inline-warn" role="status" data-testid="agent-archive-notice">{archiveNotice}</div>}
        {overviewError !== null && (
          <div className="agent-inline-error">
            <ErrorNotice error={overviewError} retry={() => (sessionId ? void refreshOverview(sessionId) : undefined)} testId="agent-overview-error" />
          </div>
        )}
        {session && hasResearchPanel && overview?.research && (
          <details className="agent-research-panel" data-testid="agent-research-panel" open>
            <summary>
              <Target size={14} aria-hidden="true" />
              <span className="agent-mono-label">{t("agent.research.title")}</span>
              <span className="sr-only" aria-hidden="true" data-testid="agent-research-status">{overview.research.run?.status || "active"}</span>
              <span className={`agent-pill ${executionTone(overview.research.run?.status || "active")}`} data-state={overview.research.run?.status || "active"} data-testid="agent-research-state-label">{researchStatusLabel(overview.research.run?.status || "active")}</span>
              <span className="agent-research-meta">{t("agent.research.records", { count: overview.research.records ?? 0 })}</span>
            </summary>
            <div className="agent-research-body">
              {overview.research.run?.summary && <p className="agent-research-summary">{overview.research.run.summary}</p>}
              {overview.research.objective && (
                <div className="agent-detail-row">
                  <span className="agent-mono-label">{t("agent.research.objective")}</span>
                  <span>{overview.research.objective}</span>
                </div>
              )}
              {overview.research.run?.blocker && (
                <div className="agent-detail-row">
                  <span className="agent-mono-label">{t("agent.research.blocker")}</span>
                  <span>{overview.research.run.blocker}{overview.research.run.resume_when ? ` · ${overview.research.run.resume_when}` : ""}</span>
                </div>
              )}
              {overview.research.completion_criteria && overview.research.completion_criteria.length > 0 && (
                <div className="agent-detail-row">
                  <span className="agent-mono-label">{t("agent.research.criteria")}</span>
                  <ul className="agent-research-list">
                    {overview.research.completion_criteria.map((item, index) => <li key={`criteria-${index}`}>{item}</li>)}
                  </ul>
                </div>
              )}
              {overview.research.next_steps && overview.research.next_steps.length > 0 && (
                <div className="agent-detail-row">
                  <span className="agent-mono-label">{t("agent.research.nextSteps")}</span>
                  <ul className="agent-research-list">
                    {overview.research.next_steps.map((item, index) => <li key={`next-${index}`}>{item}</li>)}
                  </ul>
                </div>
              )}
              <div className="agent-detail-row">
                <span className="agent-mono-label">{t("agent.research.entries")}</span>
                {overview.research.entries && overview.research.entries.length > 0 ? (
                  <div className="agent-research-entries">
                    {overview.research.entries.map((entry: AgentResearchEntry) => (
                      <div key={entry.id} className="agent-research-entry" data-testid={`agent-research-entry-${entry.id}`}>
                        <code>{entry.id}</code>
                        <span className="agent-pill">{enumLabel(entry.kind)}</span>
                        <span className="agent-research-entry-text">{entry.summary}</span>
                        {entry.evidence_ids && entry.evidence_ids.length > 0 && <span className="agent-research-evidence">{entry.evidence_ids.join(", ")}</span>}
                      </div>
                    ))}
                  </div>
                ) : (
                  <span className="agent-empty-hint">{t("agent.research.noEntries")}</span>
                )}
              </div>
            </div>
          </details>
        )}
        {session && hasOutcomeContent && latestOutcome && (
          <details className="agent-outcome-panel" data-testid="agent-outcome-panel">
            <summary className="agent-outcome-summary-row">
              <Target size={14} aria-hidden="true" />
              <span className="agent-mono-label">{t("agent.outcome.title")}</span>
              <span className="sr-only" aria-hidden="true" data-testid="agent-outcome-state">{latestOutcome.state}</span>
              <span className={`agent-pill ${outcomeTone(latestOutcome.state)}`} data-state={latestOutcome.state} data-testid="agent-outcome-state-label">{outcomeLabel(latestOutcome.state)}</span>
              <span className="agent-pill" data-testid="agent-outcome-level-label">{verificationLevelLabel(latestOutcome.verification_level)}</span>
              {latestOutcome.experiment_id && <code>{latestOutcome.experiment_id}</code>}
              <ChevronDown size={13} className="agent-summary-chevron" aria-hidden="true" />
            </summary>
            <div className="agent-outcome-body">
              {latestOutcome.summary && <p className="agent-outcome-summary">{latestOutcome.summary}</p>}
              <div className="agent-detail-grid agent-outcome-grid">
                <span><em>{t("agent.outcome.criterion")}</em><span>{latestOutcome.criterion || t("common.notRecorded")}</span></span>
                <span><em>{t("agent.outcome.verificationLevel")}</em><span>{verificationLevelLabel(latestOutcome.verification_level)}</span></span>
                <span><em>{t("agent.outcome.verificationRecord")}</em><span>{latestOutcome.verification || t("common.notRecorded")}</span></span>
                <span><em>{t("agent.outcome.evidence")}</em><span>{formatOutcomeEvidence(latestOutcome.evidence, t)}</span></span>
                {latestOutcome.artifacts.length > 0 && <span><em>{t("agent.outcome.artifacts")}</em><span>{latestOutcome.artifacts.join(", ")}</span></span>}
                {latestOutcome.baseline_evidence && <span><em>{t("agent.outcome.baseline")}</em><code>{latestOutcome.baseline_evidence.id}</code></span>}
                {latestOutcome.result_evidence && <span><em>{t("agent.outcome.result")}</em><code>{latestOutcome.result_evidence.id}</code></span>}
                {latestOutcome.acceptance_evidence && <span><em>{t("agent.outcome.acceptance")}</em><code>{latestOutcome.acceptance_evidence.id}</code></span>}
              </div>
            </div>
          </details>
        )}

        <div
          className="agent-transcript"
          ref={scrollRef}
          data-testid="agent-transcript"
          role="log"
          aria-label={t("agent.transcript.logAria")}
          onScroll={event => {
            const element = event.currentTarget;
            nearBottomRef.current = element.scrollHeight - element.scrollTop - element.clientHeight <= 80;
          }}
        >
          <div className="agent-transcript-inner">
            {!session && (
              <div className="agent-draft-hero">
                <div className="agent-brand-mark" aria-hidden="true"><span /><span /><span /></div>
                <h2>{t("agent.draft.title")}</h2>
                <p>{t("agent.draft.hint")}</p>
                {defaultModel && <small>{t("agent.draft.modelHint", { model: defaultModel.name || defaultModel.model })}</small>}
              </div>
            )}
            {session && eventsLoading && (
              <div className="agent-state-line" role="status"><Loader2 className="animate-spin" size={14} aria-hidden="true" />{t("agent.events.loading")}</div>
            )}
            {session && eventsError !== null && (
              <ErrorNotice error={eventsError} retry={() => void refreshIncremental(sessionId)} testId="agent-events-error" />
            )}
            {session && !eventsLoading && transcript.length === 0 && eventsError === null && (
              <div className="agent-empty-block"><p>{t("agent.transcript.empty")}</p></div>
            )}
            {session && hiddenCount > 0 && (
              <div className="agent-load-older" data-testid="agent-load-older-row">
                <Button variant="outline" size="sm" data-testid="agent-load-older" disabled={loadingOlder} onClick={loadOlder}>
                  {loadingOlder ? <Loader2 size={13} className="animate-spin" aria-hidden="true" /> : <ChevronUp size={13} aria-hidden="true" />}
                  {loadingOlder ? t("agent.transcript.loadingOlder") : t("agent.transcript.loadOlder")}
                </Button>
                <span className="agent-load-older-hint">{t("agent.transcript.olderHint", { count: hiddenCount })}</span>
              </div>
            )}
            {session && hiddenCount === 0 && transcript.length > 0 && (
              <div className="agent-loaded-all" data-testid="agent-transcript-loaded-all">{t("agent.transcript.allLoaded", { count: transcript.length })}</div>
            )}
            {renderUnits.map(unit => {
              if (unit.kind === "round") {
                return (
                  <div key={unit.key} className="agent-round-divider" role="separator" aria-label={t("agent.transcript.roundAria", { round: unit.round })} data-testid="agent-round-divider">
                    <span>{t("agent.transcript.round", { round: unit.round })}</span>
                  </div>
                );
              }
              if (unit.kind === "answer") {
                return (
                  <article key={unit.key} className="agent-msg agent-msg-assistant" data-testid="agent-assistant-text">
                    <div className="agent-msg-role">
                      <span className="agent-mono-label">{t("agent.transcript.result")}</span>
                      {unit.createdAt ? <time dateTime={new Date(unit.createdAt * 1000).toISOString()} title={new Date(unit.createdAt * 1000).toLocaleString()}>{formatMonthDayTime(unit.createdAt)}</time> : null}
                    </div>
                    <div className="agent-markdown">
                      <Markdown text={unit.text} />
                    </div>
                  </article>
                );
              }
              if (unit.kind === "step") {
                return (
                  <details key={unit.key} className="agent-step" data-testid={`agent-step-${unit.key}`}>
                    <summary>
                      <ChevronRight size={13} className="agent-summary-chevron" aria-hidden="true" />
                      <MessageSquare size={13} aria-hidden="true" />
                      <span className="agent-mono-label">{t("agent.transcript.step")}</span>
                      <span className="agent-step-summary">{unit.summary || t("agent.transcript.step")}</span>
                      {unit.hasReasoning && <span className="agent-step-reasoning" data-testid="agent-step-reasoning">· {t("agent.transcript.containsReasoning")}</span>}
                    </summary>
                    <div className="agent-step-body">
                      {unit.segments.map((segment, idx) => (
                        <div className="agent-step-section" key={`${unit.key}-${idx}`}>
                          <span className="agent-mono-label">{segment.kind === "thinking" ? t("agent.transcript.sectionThinking") : t("agent.transcript.sectionExplain")}</span>
                          <pre>{segment.text}</pre>
                        </div>
                      ))}
                    </div>
                  </details>
                );
              }
              const item = unit.item;
              switch (item.kind) {
                case "user":
                  return (
                    <article key={item.key} className="agent-msg agent-msg-user" data-testid="agent-user-message">
                      <div className="agent-msg-role">
                        <span className="agent-mono-label">{t("agent.transcript.user")}</span>
                        {item.createdAt > 0 && <time dateTime={new Date(item.createdAt * 1000).toISOString()} title={new Date(item.createdAt * 1000).toLocaleString()}>{formatMonthDayTime(item.createdAt)}</time>}
                      </div>
                      {item.attachments.length > 0 && (
                        <div className="agent-attachment-list">
                          {item.attachments.map(att => (
                            <span key={`${item.key}-${att.id}`} className="agent-attachment-chip" title={att.path || att.name}>
                              <Paperclip size={12} aria-hidden="true" />
                              {t("agent.transcript.attachment", { name: att.name, size: formatBytes(att.size) })}
                            </span>
                          ))}
                        </div>
                      )}
                      {item.text && <div className="agent-msg-body">{item.text}</div>}
                    </article>
                  );
                case "thinking":
                case "text":
                  return null;
                case "tool": {
                  const expanded = expandedTools.has(item.toolRunId);
                  const detail = toolDetails[item.toolRunId];
                  const labelKey = TOOL_LABELS[item.status] ?? "agent.transcript.toolPending";
                  const tone = statusTone(item.status);
                  const statusText = t(labelKey);
                  const glyph = item.status === "completed" ? "✓" : item.status === "failed" || item.status === "denied" ? "✕" : "";
                  const spinning = item.status === "running" || item.status === "pending" || item.status === "awaiting_approval";
                  const commandText = toolPreview(item.input, item.toolName);
                  return (
                    <div key={item.key} className={cn("agent-tool-card", `tone-${tone}`)} data-testid={`agent-tool-card-${item.toolRunId}`} data-status={item.status}>
                      <button type="button" className="agent-tool-head" onClick={() => void toggleTool(item.toolRunId)} aria-expanded={expanded} aria-controls={`agent-tool-detail-${item.toolRunId}`} aria-label={t("agent.transcript.toolStatusAria", { name: item.toolName, status: statusText })}>
                        {expanded ? <ChevronDown size={14} aria-hidden="true" /> : <ChevronRight size={14} aria-hidden="true" />}
                        {item.toolName === "Shell" ? <Terminal size={14} aria-hidden="true" /> : item.toolName === "WebFetch" ? <FolderOpen size={14} aria-hidden="true" /> : <FileCode size={14} aria-hidden="true" />}
                        <span className="agent-tool-name">{item.toolName}</span>
                        <code className="agent-tool-preview" title={commandText}>{commandText}</code>
                        <span className={`agent-tool-status ${tone}`} data-testid={`agent-tool-status-${item.toolRunId}`}>
                          {spinning ? <Loader2 size={12} className="animate-spin" aria-hidden="true" /> : glyph ? <span className="agent-tool-glyph" aria-hidden="true">{glyph}</span> : null}
                          {statusText}
                        </span>
                      </button>
                      {!expanded && item.outputPreview && (
                        <div className="agent-tool-preview-line">{item.outputPreview.split("\n")[0].slice(0, 160)}</div>
                      )}
                      {expanded && (
                        <div className="agent-tool-detail" id={`agent-tool-detail-${item.toolRunId}`} data-testid={`agent-tool-detail-${item.toolRunId}`}>
                          {detail?.loading && <div className="agent-state-line" role="status"><Loader2 size={13} className="animate-spin" aria-hidden="true" />{t("agent.transcript.toolLoading")}</div>}
                          {detail?.error !== undefined && (
                            <ErrorNotice error={detail.error} retry={() => void retryToolDetail(item.toolRunId)} testId="agent-tool-detail-error" />
                          )}
                          {!detail?.loading && detail?.error === undefined && (
                            <>
                              <div className="agent-detail-row">
                                <span className="agent-mono-label">{t("agent.transcript.tool")}</span>
                                <code>{item.toolRunId}</code>
                              </div>
                              <div className="agent-detail-row">
                                <span className="agent-mono-label">{t("agent.transcript.toolCommand")}</span>
                                <pre className="agent-code-block">{prettyInput(item.input)}</pre>
                              </div>
                              {detail?.data?.error && (
                                <div className="agent-detail-row">
                                  <span className="agent-mono-label">{t("agent.transcript.toolErrorLabel")}</span>
                                  <pre className="agent-code-block agent-code-block-error">{detail.data.error}</pre>
                                </div>
                              )}
                              <div className="agent-detail-row">
                                <span className="agent-mono-label">{t("agent.transcript.toolOutputLabel")}</span>
                                <pre className="agent-code-block">{detail?.data?.output || item.outputPreview || t("agent.transcript.toolEmptyOutput")}</pre>
                              </div>
                              <div className="agent-detail-grid">
                                {item.exitCode !== null && (
                                  <span><em>{t("agent.transcript.toolExitCode")}</em><code>{item.exitCode}</code></span>
                                )}
                                {item.durationMs !== null && (
                                  <span><em>{t("agent.transcript.toolDuration")}</em><code>{item.durationMs} ms</code></span>
                                )}
                                {item.sha256 && <span><em>{t("agent.transcript.toolSha")}</em><code>{item.sha256.slice(0, 16)}…</code></span>}
                                {item.artifactId && <span><em>{t("agent.transcript.toolArtifact")}</em><code>{item.artifactId}</code></span>}
                                {item.evidenceId && <span><em>{t("agent.transcript.toolEvidence")}</em><code>{item.evidenceId}</code></span>}
                              </div>
                            </>
                          )}
                        </div>
                      )}
                    </div>
                  );
                }
                case "approval": {
                  const expired = isApprovalExpired(item, Date.now());
                  const tone = expired ? "bad" : statusTone(item.status);
                  const pending = item.status === "pending" && !expired;
                  const readonly = !pending;
                  const busy = deciding[item.approvalId] === true;
                  const labelKey = APPROVAL_LABELS[item.status] ?? "agent.approval.pending";
                  const statusLabel = expired ? t("agent.approval.expired") : t(labelKey);
                  const linkedTool = toolByRunId.get(item.toolRunId) ?? null;
                  const detail = asRecord(item.detail);
                  const snapshot = asRecord(detail.script_snapshot);
                  const hasScript = Object.keys(snapshot).length > 0;
                  const judge = item.judge || asString(detail.judge);
                  return (
                    <div key={item.key} className={cn("agent-approval-card", `tone-${tone}`)} data-testid={`agent-approval-${item.approvalId}`} data-status={expired ? "expired" : item.status}>
                      <div className="agent-approval-head">
                        <ShieldAlert size={15} aria-hidden="true" />
                        <span className="agent-mono-label">{t("agent.approval.title")}</span>
                        <code>{item.toolName}</code>
                        <span className="agent-approval-id">#{shortId(item.approvalId)}</span>
                        <span className={`agent-pill ${tone}`} data-state={expired ? "expired" : item.status} data-testid={`agent-approval-status-${item.approvalId}`}>{statusLabel}</span>
                        {readonly && <span className="agent-pill" data-testid={`agent-approval-readonly-${item.approvalId}`}>{t("agent.approval.readonly")}</span>}
                      </div>
                      <p className="agent-approval-summary">{item.summary}</p>
                      {(item.risk || item.rule || Boolean(detail.source) || judge) && (
                        <div className="agent-approval-meta">
                          {item.risk && <span className="agent-pill warn" data-testid="agent-approval-risk">{t("agent.approval.risk")}: {riskLabel(item.risk)}（{item.risk}）</span>}
                          {item.rule && <span className="agent-pill" data-testid="agent-approval-rule">{t("agent.approval.rule")}: {item.rule}</span>}
                          {Boolean(detail.source) && (
                            <span className="agent-pill" data-testid="agent-approval-source">{t("agent.approval.source")}: {String(detail.source)}</span>
                          )}
                          {judge && <span className="agent-pill" data-testid="agent-approval-judge">{t("agent.approval.reviewJudge")}: {judge}</span>}
                        </div>
                      )}
                      {item.approvalId && (
                        <details className="agent-approval-details agent-approval-expand" data-testid={`agent-approval-details-${item.approvalId}`}>
                          <summary>{t("agent.approval.details")}</summary>
                          <div className="agent-approval-detail-body">
                            <section className="agent-approval-section" data-testid="agent-approval-context">
                              <span className="agent-mono-label">{t("agent.approval.context")}</span>
                              <div className="agent-detail-grid">
                                <span><em>{t("admin.tools.colName")}</em><code>{item.toolName}</code></span>
                                {Boolean(detail.policy) && <span><em>{t("agent.approval.reviewPolicy")}</em><code>{String(detail.policy)}</code></span>}
                                {Boolean(detail.source) && <span><em>{t("agent.approval.reviewSource")}</em><code>{String(detail.source)}</code></span>}
                                {Boolean(detail.reason) && <span><em>{t("agent.approval.reviewReason")}</em><span>{String(detail.reason)}</span></span>}
                              </div>
                              <pre className="agent-code-block">{prettyInput(detail.args ?? item.input)}</pre>
                            </section>
                            <section className="agent-approval-section" data-testid="agent-approval-review">
                              <span className="agent-mono-label">{t("agent.approval.review")}</span>
                              <div className="agent-detail-grid">
                                <span><em>{t("agent.approval.risk")}</em><span>{riskLabel(item.risk)}（{item.risk || t("common.unknown")}）</span></span>
                                <span><em>{t("agent.approval.rule")}</em><code>{item.rule || t("common.notRecorded")}</code></span>
                                <span><em>{t("agent.approval.reviewSource")}</em><code>{asString(detail.source) || t("common.notRecorded")}</code></span>
                                <span><em>{t("agent.approval.reviewJudge")}</em><code>{judge || t("common.notRecorded")}</code></span>
                              </div>
                              {!judge && <p className="agent-approval-missing" data-testid="agent-approval-model-input-missing">{t("agent.approval.modelInputMissing")}</p>}
                            </section>
                            <section className="agent-approval-section" data-testid="agent-approval-execution">
                              <span className="agent-mono-label">{t("agent.approval.execution")}</span>
                              {linkedTool ? (
                                linkedTool.status === "pending" || linkedTool.status === "awaiting_approval" || linkedTool.status === "running" ? (
                                  <p className="agent-approval-missing">{t("agent.approval.executionPending")}</p>
                                ) : (
                                  <div className="agent-detail-row">
                                    <span className="agent-approval-exec-state">
                                      <span className={`agent-tool-status ${statusTone(linkedTool.status)}`}>{linkedTool.status === "completed" ? "✓ " : linkedTool.status === "failed" || linkedTool.status === "denied" ? "✕ " : ""}{t(TOOL_LABELS[linkedTool.status] ?? "agent.transcript.toolPending")}</span>
                                    </span>
                                    <pre className="agent-code-block">{linkedTool.outputPreview || t("agent.transcript.toolEmptyOutput")}</pre>
                                  </div>
                                )
                              ) : (
                                <p className="agent-approval-missing">{t("agent.approval.executionNone")}</p>
                              )}
                            </section>
                            <section className="agent-approval-section" data-testid="agent-approval-audit">
                              <span className="agent-mono-label">{t("agent.approval.audit")}</span>
                              <p className="agent-approval-missing" data-testid="agent-approval-audit-missing">{t("agent.approval.auditMissing")}</p>
                            </section>
                            <section className="agent-approval-section" data-testid="agent-approval-fingerprint">
                              <span className="agent-mono-label">{t("agent.approval.fingerprint")}</span>
                              <div className="agent-detail-grid">
                                <span><em>{t("agent.approval.inputSha")}</em><code>{item.inputSha256 || t("common.notRecorded")}</code></span>
                                <span><em>{t("agent.transcript.tool")}</em><code>{item.toolRunId || t("common.notRecorded")}</code></span>
                                <span><em>run</em><code>{item.runId || t("common.notRecorded")}</code></span>
                                {item.expiresAt > 0 && <span><em>{t("agent.approval.expiresAt")}</em><code>{formatMonthDayTime(item.expiresAt)}</code></span>}
                              </div>
                            </section>
                          </div>
                        </details>
                      )}
                      {hasScript && (
                        <details className="agent-approval-details" data-testid="agent-approval-script">
                          <summary>{t("agent.approval.script")}{Boolean(detail.incomplete) ? ` · ${t("agent.approval.incomplete")}` : ""}</summary>
                          {Boolean(snapshot.command) && (
                            <div className="agent-detail-row">
                              <span className="agent-mono-label">{t("agent.approval.command")}</span>
                              <pre className="agent-code-block">{String(snapshot.command)}</pre>
                            </div>
                          )}
                          {Boolean(snapshot.heredoc_body) && (
                            <div className="agent-detail-row">
                              <span className="agent-mono-label">{t("agent.approval.heredoc")}</span>
                              <pre className="agent-code-block">{String(snapshot.heredoc_body)}</pre>
                            </div>
                          )}
                          {Array.isArray(snapshot.referenced_files) && (
                            <div className="agent-detail-row">
                              <span className="agent-mono-label">{t("agent.approval.files")}</span>
                              <pre className="agent-code-block">{JSON.stringify(snapshot.referenced_files, null, 2)}</pre>
                            </div>
                          )}
                        </details>
                      )}
                      <div className="agent-approval-actions">
                        <Button variant="outline" size="sm" data-testid={`agent-approval-btw-${item.approvalId}`} onClick={() => openBtw(item.approvalId)}>
                          <MessageSquare size={13} aria-hidden="true" />
                          {t("agent.btw.open")}
                        </Button>
                      </div>
                      {pending ? (
                        <div className="agent-approval-actions" role="group" aria-label={t("agent.approval.title")}>
                          <input
                            className="agent-approval-note"
                            aria-label={t("agent.approval.note")}
                            placeholder={t("agent.approval.note")}
                            value={approvalNotes[item.approvalId] ?? ""}
                            onChange={event => setApprovalNotes(prev => ({ ...prev, [item.approvalId]: event.target.value }))}
                            disabled={busy || !item.approvalId}
                          />
                          <Button size="sm" data-testid="agent-approval-allow" disabled={busy || !item.approvalId} aria-busy={busy} onClick={() => void decideApproval(item.approvalId, "approve")}>
                            <CheckCircle2 size={14} aria-hidden="true" />
                            {busy ? t("agent.approval.deciding") : t("agent.approval.allow")}
                          </Button>
                          <Button size="sm" variant="destructive" data-testid="agent-approval-reject" disabled={busy || !item.approvalId} aria-busy={busy} onClick={() => void decideApproval(item.approvalId, "reject")}>
                            <XCircle size={14} aria-hidden="true" />
                            {t("agent.approval.reject")}
                          </Button>
                          {!item.approvalId && <span className="agent-inline-warn">{t("agent.approval.noId")}</span>}
                        </div>
                      ) : (
                        <div className="agent-approval-decided">
                          {expired && <span>{t("agent.approval.expiredHint")}</span>}
                          {item.decidedBy && <span>{t("agent.approval.decidedBy", { actor: item.decidedBy })}</span>}
                          {item.decisionNote && <span>{item.decisionNote}</span>}
                        </div>
                      )}
                    </div>
                  );
                }
                case "research": {
                  const tone = statusTone(item.status);
                  return (
                    <div key={item.key} className={cn("agent-research-card", `tone-${tone}`)} data-testid={`agent-research-card-${item.key}`} data-state={item.status}>
                      <div className="agent-research-head">
                        <Target size={14} aria-hidden="true" />
                        <span className="agent-mono-label">{t("agent.research.statusLabel")}</span>
                        <span className={`agent-pill ${tone}`} data-testid={`agent-research-card-status-${item.key}`}>{researchStatusLabel(item.status)}</span>
                        {(item.continuations > 0 || item.requests > 0) && (
                          <span className="agent-research-meta">
                            {t("agent.research.progress", { continuations: item.continuations, requests: item.requests, idle: item.idleStops })}
                          </span>
                        )}
                      </div>
                      {item.summary && <p className="agent-research-summary">{item.summary}</p>}
                      {item.objective && (
                        <div className="agent-detail-row">
                          <span className="agent-mono-label">{t("agent.research.objective")}</span>
                          <span>{item.objective}</span>
                        </div>
                      )}
                      {item.blocker && (
                        <div className="agent-detail-row">
                          <span className="agent-mono-label">{t("agent.research.blocker")}</span>
                          <span>{item.blocker}{item.resumeWhen ? ` · ${item.resumeWhen}` : ""}</span>
                        </div>
                      )}
                      {item.evidenceIds.length > 0 && (
                        <div className="agent-detail-row">
                          <span className="agent-mono-label">{t("agent.outcome.evidence")}</span>
                          <code>{item.evidenceIds.join(", ")}</code>
                        </div>
                      )}
                    </div>
                  );
                }
                case "experiment":
                  return (
                    <div key={item.key} className="agent-experiment-card" data-testid={`agent-experiment-${item.experimentId}`}>
                      <div className="agent-experiment-head">
                        <FlaskConical size={14} aria-hidden="true" />
                        <span className="agent-mono-label">{t("agent.transcript.experimentTitle")}</span>
                        <code data-testid={`agent-experiment-id-${item.experimentId}`}>{item.experimentId}</code>
                      </div>
                      <div className="agent-detail-row">
                        <span className="agent-mono-label">{t("agent.experiment.hypothesis")}</span>
                        <span>{item.hypothesis}</span>
                      </div>
                      <div className="agent-detail-row">
                        <span className="agent-mono-label">{t("agent.experiment.changedVariable")}</span>
                        <span>{item.changedVariable}</span>
                      </div>
                      <div className="agent-detail-row">
                        <span className="agent-mono-label">{t("agent.experiment.prediction")}</span>
                        <span>{item.prediction}</span>
                      </div>
                    </div>
                  );
                case "outcome": {
                  const o = item.outcome;
                  return (
                    <div key={item.key} className={cn("agent-outcome-card", `tone-${outcomeTone(o.state)}`)} data-testid={`agent-outcome-card-${item.outcomeId}`} data-state={o.state}>
                      <div className="agent-outcome-head">
                        <Target size={14} aria-hidden="true" />
                        <span className="agent-mono-label">{t("agent.outcome.title")}</span>
                        <span className={`agent-pill ${outcomeTone(o.state)}`} data-testid={`agent-outcome-card-state-${item.outcomeId}`}>{outcomeLabel(o.state)}</span>
                        <span className="agent-pill">{verificationLevelLabel(o.verification_level)}</span>
                        {o.experiment_id && <code>{o.experiment_id}</code>}
                      </div>
                      {o.summary && <p className="agent-outcome-summary">{o.summary}</p>}
                      <div className="agent-detail-grid">
                        {o.criterion && <span><em>{t("agent.outcome.criterion")}</em><span>{o.criterion}</span></span>}
                        {o.verification && <span><em>{t("agent.outcome.verificationRecord")}</em><span>{o.verification}</span></span>}
                        <span><em>{t("agent.outcome.evidence")}</em><span>{formatOutcomeEvidence(o.evidence, t)}</span></span>
                        {o.artifacts.length > 0 && <span><em>{t("agent.outcome.artifacts")}</em><span>{o.artifacts.join(", ")}</span></span>}
                        {o.baseline_evidence && <span><em>{t("agent.outcome.baseline")}</em><code>{o.baseline_evidence.id}</code></span>}
                        {o.result_evidence && <span><em>{t("agent.outcome.result")}</em><code>{o.result_evidence.id}</code></span>}
                        {o.acceptance_evidence && <span><em>{t("agent.outcome.acceptance")}</em><code>{o.acceptance_evidence.id}</code></span>}
                      </div>
                    </div>
                  );
                }
                case "delegation":
                  return (
                    <button
                      type="button"
                      key={item.key}
                      className={`agent-delegation-card tone-${statusTone(item.state)}`}
                      data-testid={`agent-delegation-card-${item.childSessionId}`}
                      data-state={item.state}
                      onClick={() => openSession(item.childSessionId)}
                      title={t("agent.rail.open")}
                    >
                      <div className="agent-delegation-head">
                        <Bot size={14} aria-hidden="true" />
                        <span className="agent-mono-label">{t("agent.transcript.delegationTitle")}</span>
                        <span className={`agent-pill ${statusTone(item.state)}`}>{executionLabel(item.state, item.state === "running")}</span>
                        <span className="agent-delegation-role">{roleLabel(item.agentKey)}</span>
                        <code>{shortId(item.childSessionId)}</code>
                      </div>
                      {item.task && <div className="agent-delegation-task">{item.task.split("\n")[0].slice(0, 160)}</div>}
                      {item.resultPreview && <div className="agent-delegation-result">{item.resultPreview.slice(0, 160)}</div>}
                      {item.error && <div className="agent-delegation-error">{item.error.slice(0, 160)}</div>}
                    </button>
                  );
                case "error":
                  return (
                    <div key={item.key} className="agent-run-error" role="alert" data-testid="agent-run-error">
                      <AlertTriangle size={15} aria-hidden="true" />
                      <div>
                        <strong>{t("agent.transcript.errorTitle")}</strong>
                        <span>{item.message || item.status}</span>
                      </div>
                    </div>
                  );
                case "notice":
                  return (
                    <div key={item.key} className="agent-run-notice" data-testid="agent-run-notice" data-kind={item.status}>
                      {item.status === "archive" ? <Download size={14} aria-hidden="true" /> : <Clock size={14} aria-hidden="true" />}
                      <div>
                        <strong>{item.title}</strong>
                        {item.detail && <span>{item.detail}</span>}
                      </div>
                    </div>
                  );
                default:
                  return null;
              }
            })}
            {running && (
              <div className="agent-receiving" data-testid="agent-receiving" role="status" aria-live="polite">
                <span className="agent-status-dot warn" aria-hidden="true" />
                {t("agent.transcript.receiving")}
              </div>
            )}
          </div>
        </div>
        {actionError !== null && (
          <div className="agent-action-error">
            <ErrorNotice error={actionError} dismiss={() => setActionError(null)} testId="agent-action-error" />
          </div>
        )}

        <div
          className={cn("agent-composer-wrap", dragOver && "drag-over")}
          data-testid="agent-composer-wrap"
          onDragEnter={event => { event.preventDefault(); dragDepthRef.current += 1; setDragOver(true); }}
          onDragOver={event => { event.preventDefault(); if (!dragOver) setDragOver(true); }}
          onDragLeave={event => { event.preventDefault(); dragDepthRef.current = Math.max(0, dragDepthRef.current - 1); if (dragDepthRef.current === 0) setDragOver(false); }}
          onDrop={onDrop}
        >
          {dragOver && <div className="agent-drop-hint" role="status" data-testid="agent-drop-hint">{t("agent.composer.dragHint")}</div>}
          <div className="agent-composer" data-testid="agent-composer">
            {(libraryDrafts.length > 0 || libraryNotice) && (
              <div className="agent-composer-files">
                {libraryDrafts.map(item => (
                  <span key={item.id} className="agent-attachment-chip" data-testid={`agent-library-chip-${item.id}`} title={item.files.join(", ")}>
                    <BookOpen size={12} aria-hidden="true" />
                    {t("agent.composer.libraryChip", { title: item.title, count: String(item.files.length) })}
                    <button type="button" aria-label={t("agent.composer.removeAttachment")} title={t("agent.composer.removeAttachment")} onClick={() => setLibraryDrafts(current => current.filter(entry => entry.id !== item.id))}>
                      <X size={12} aria-hidden="true" />
                    </button>
                  </span>
                ))}
                {libraryNotice && <span className="agent-composer-hint" data-testid="agent-library-notice" role="status">{libraryNotice}</span>}
              </div>
            )}
            {files.length > 0 && (
              <div className="agent-composer-files">
                {files.map((file, index) => (
                  <span key={`${file.name}-${file.size}-${file.lastModified}-${index}`} className="agent-attachment-chip" data-testid={`agent-file-chip-${index}`} title={file.name}>
                    <Paperclip size={12} aria-hidden="true" />
                    {t("agent.transcript.attachment", { name: file.name, size: formatBytes(file.size) })}
                    <button type="button" aria-label={t("agent.composer.removeAttachment")} title={t("agent.composer.removeAttachment")} onClick={() => removeFile(index)}>
                      <X size={12} aria-hidden="true" />
                    </button>
                  </span>
                ))}
              </div>
            )}
            <textarea
              ref={textareaRef}
              data-testid="agent-composer-input"
              data-send-mode={sendKeyMode}
              aria-label={composerPlaceholder}
              placeholder={composerPlaceholder}
              value={draft}
              rows={1}
              onChange={event => {
                setDraft(event.target.value);
                if (idemRef.current) idemRef.current = "";
              }}
              onKeyDown={onComposerKeyDown}
            />
            <div className="agent-composer-toolbar">
              <div className="agent-composer-left">
                <input ref={fileInputRef} type="file" multiple hidden data-testid="agent-file-input" onChange={onFileInput} />
                <Button variant="ghost" size="icon-sm" aria-label={t("agent.composer.library")} title={t("agent.composer.library")} disabled={sending} onClick={() => setLibraryOpen(true)} data-testid="agent-library-button">
                  <BookOpen size={16} />
                </Button>
                <Button variant="ghost" size="icon-sm" aria-label={t("agent.composer.attach")} title={t("agent.composer.attach")} disabled={sending} onClick={() => fileInputRef.current?.click()} data-testid="agent-attach-button">
                  <Paperclip size={16} />
                </Button>
                {!session ? (
                  <label className="agent-model-picker agent-role-picker">
                    <Bot size={14} aria-hidden="true" />
                    <span className="sr-only">{t("agent.composer.role")}</span>
                    <select
                      data-testid="agent-role-select"
                      aria-label={t("agent.composer.role")}
                      value={draftRole}
                      disabled={sending || roles.length === 0}
                      onChange={event => setDraftRole(event.target.value)}
                    >
                      {roles.length === 0 && <option value="triage">{t("agent.role.fallback")}</option>}
                      {roles.map(role => (
                        <option key={role.key} value={role.key}>
                          {role.name} · {formatRoleBudget(role.run_seconds)}
                        </option>
                      ))}
                    </select>
                  </label>
                ) : (
                  <span className="agent-role-chip" data-testid="agent-role-chip" title={`${t("agent.role.chipTitle")}${selectedRole?.description ? ` · ${selectedRole.description}` : ""}`}>
                    <Bot size={14} aria-hidden="true" />
                    {roleLabel(roleKey)}
                  </span>
                )}
                <label className="agent-model-picker">
                  <MessageSquare size={14} aria-hidden="true" />
                  <span className="sr-only">{t("agent.composer.model")}</span>
                  <select
                    data-testid="agent-model-select"
                    aria-label={t("agent.composer.model")}
                    value={modelValue}
                    disabled={sending || running || models.length === 0}
                    onChange={event => void changeModel(event.target.value)}
                  >
                    {models.length === 0 && <option value="">{t("agent.models.none")}</option>}
                    {models.map(model => (
                      <option key={model.id} value={model.id}>
                        {model.name} · {model.model}{model.configured ? "" : " (" + t("agent.models.unconfigured") + ")"}
                      </option>
                    ))}
                  </select>
                </label>
                {modelsError !== null && <span className="agent-inline-warn" role="alert">{errorMessage("agent.errors.loadModels")}</span>}
                {files.length > 0 && <span className="agent-composer-hint">{t("agent.composer.filesHint")}</span>}
              </div>
              <div className="agent-composer-right">
                {running && (
                  <>
                    <span className="agent-composer-hint">{t("agent.composer.runningHint")}</span>
                    <Button variant="destructive" size="sm" data-testid="agent-composer-stop" disabled={stopping} aria-label={t("agent.composer.stopAria")} title={t("agent.composer.stopAria")} onClick={() => void stop()}>
                      {stopping ? <Loader2 size={14} className="animate-spin" aria-hidden="true" /> : <Square size={14} aria-hidden="true" />}
                      {stopping ? t("agent.composer.stopping") : t("agent.composer.stop")}
                    </Button>
                  </>
                )}
                <Button className="agent-send-button" data-testid="agent-composer-send" disabled={!canSend} aria-busy={sending} onClick={() => void send()} aria-label={running ? t("agent.composer.interruptSend") : t("agent.composer.send")} title={running ? t("agent.composer.interruptSend") : t("agent.composer.send")}>
                  {sending ? <Loader2 size={15} className="animate-spin" aria-hidden="true" /> : <Send size={15} aria-hidden="true" />}
                  {sending ? t("agent.composer.sending") : t("agent.composer.send")}
                </Button>
              </div>
            </div>
          </div>
          <div className="agent-composer-foot">
            <span className="agent-mono-label">{t("agent.subtitle")}</span>
            {!session && selectedRole ? (
              <span className="agent-composer-hint agent-role-hint" data-testid="agent-role-hint">
                {t("agent.role.draftHint", { name: selectedRole.name, description: selectedRole.description, budget: formatRoleBudget(selectedRole.run_seconds) })}
              </span>
            ) : (
              <span className="agent-composer-hint">{running ? t("agent.stopHint") : composerPlaceholder}</span>
            )}
          </div>
        </div>
      </section>

      {hasDelegations && (
        <aside className="agent-subagent-rail" data-testid="agent-subagent-rail" aria-label={t("agent.agentRail.title")}>
          <div className="agent-rail-head">
            <span className="agent-mono-label">{t("agent.agentRail.title")}</span>
            <span className="agent-rail-counts" data-testid="agent-rail-counts">
              {activeChildCount > 0 ? (
                <span className="agent-pill warn" data-testid="agent-rail-active-count">{t("agent.rail.runningCount", { count: activeChildCount })}</span>
              ) : (
                <span className="agent-pill" data-testid="agent-rail-recorded-count">{t("agent.rail.recordedCount", { count: children.length })}</span>
              )}
            </span>
          </div>
          {childrenError !== null && (
            <ErrorNotice error={childrenError} retry={() => { if (sessionId) void refreshChildren(sessionId); }} testId="agent-rail-error" />
          )}
          {children.length === 0 && (
            <div className="agent-empty-block">
              <p>{t("agent.rail.empty")}</p>
            </div>
          )}
          <div className="agent-rail-list">
            {children.map(child => {
              const tone = executionTone(child.state, child.state === "running");
              const expanded = childExpanded[child.session_id] ?? child.state === "running";
              const activityLabel = child.last_activity ? eventLabel(child.last_activity) : "";
              const roleName = roleLabel(child.agent_key);
              return (
                <div key={child.session_id} className={cn("agent-rail-card", `tone-${tone}`, expanded && "open")} data-testid={`agent-rail-child-${child.session_id}`} data-state={child.state}>
                  <button
                    type="button"
                    className="agent-rail-card-toggle"
                    aria-expanded={expanded}
                    aria-controls={`agent-rail-body-${child.session_id}`}
                    data-testid={`agent-rail-toggle-${child.session_id}`}
                    onClick={() => setChildExpanded(prev => ({ ...prev, [child.session_id]: !expanded }))}
                  >
                    <span className={cn("agent-status-dot", tone)} aria-hidden="true" />
                    <Bot size={13} aria-hidden="true" />
                    <strong>{roleName}</strong>
                    <span className="sr-only" aria-hidden="true" data-testid={`agent-rail-state-${child.session_id}`}>{child.state}</span>
                    <span className={`agent-pill ${tone}`} data-state={child.state} data-testid={`agent-rail-state-label-${child.session_id}`}>{executionLabel(child.state, child.state === "running")}</span>
                    <ChevronRight size={13} className="agent-summary-chevron" aria-hidden="true" />
                  </button>
                  {expanded && (
                    <div className="agent-rail-body" id={`agent-rail-body-${child.session_id}`}>
                      <div className="agent-rail-meta">SESSION #{shortId(child.session_id)} · {t("agent.agentRail.title")}</div>
                      <div className="agent-rail-task" title={child.task || child.title}>
                        {(child.task || child.title || "").split("\n")[0].slice(0, 140)}
                      </div>
                      {child.outcome && (
                        <div className="agent-rail-outcome" data-testid={`agent-rail-outcome-${child.session_id}`}>
                          {t("agent.rail.outcome", { state: outcomeLabel(child.outcome.state), level: verificationLevelLabel(child.outcome.verification_level) })}
                        </div>
                      )}
                      {child.result && <div className="agent-rail-result" title={child.result}>{child.result.slice(0, 160)}</div>}
                      {child.error && <div className="agent-rail-error-text" role="alert" data-testid={`agent-rail-error-${child.session_id}`}>{child.error.slice(0, 160)}</div>}
                      {child.pending_approvals > 0 && (
                        <button
                          type="button"
                          className="agent-rail-approval"
                          data-testid={`agent-rail-approval-${child.session_id}`}
                          onClick={() => openSession(child.session_id)}
                        >
                          <ShieldAlert size={12} aria-hidden="true" />
                          {t("agent.rail.pendingApprovals", { count: child.pending_approvals })}
                        </button>
                      )}
                      <div className="agent-rail-activity" data-testid={`agent-rail-activity-${child.session_id}`} title={t("agent.rail.activityNote")}>
                        <span className="agent-mono-label">{t("agent.rail.activities")}</span>
                        {activityLabel ? (
                          <span className="agent-rail-activity-item">
                            <span className="agent-rail-activity-dot" aria-hidden="true" />
                            {activityLabel}
                          </span>
                        ) : (
                          <span className="agent-rail-activity-empty">{t("agent.rail.noActivity")}</span>
                        )}
                      </div>
                      <div className="agent-rail-actions">
                        <Button variant="outline" size="sm" data-testid={`agent-rail-open-${child.session_id}`} onClick={() => openSession(child.session_id)}>
                          {t("agent.rail.open")}
                        </Button>
                        <a
                          className="agent-rail-newtab"
                          href={`#conversations/${encodeURIComponent(child.session_id)}`}
                          target="_blank"
                          rel="noreferrer"
                          data-testid={`agent-rail-open-newtab-${child.session_id}`}
                        >
                          {t("agent.rail.openNewTab")}
                        </a>
                        {child.state === "running" && (
                          <Button
                            variant="destructive"
                            size="sm"
                            data-testid={`agent-rail-cancel-${child.session_id}`}
                            disabled={cancellingChild[child.session_id] === true}
                            onClick={() => void cancelChild(child.session_id)}
                          >
                            {cancellingChild[child.session_id] ? <Loader2 size={12} className="animate-spin" aria-hidden="true" /> : <Square size={12} aria-hidden="true" />}
                            {cancellingChild[child.session_id] ? t("agent.rail.cancelling") : t("agent.rail.cancel")}
                          </Button>
                        )}
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </aside>
      )}

      {libraryOpen && (
        <div className="agent-modal-layer" role="dialog" aria-modal="true" aria-label={t("agent.composer.libraryTitle")} data-testid="agent-library-dialog">
          <button type="button" className="agent-modal-scrim" aria-label={t("common.close")} onClick={() => setLibraryOpen(false)} />
          <div className="agent-modal" ref={libraryDialogRef} tabIndex={-1}>
            <header className="agent-modal-head">
              <div>
                <span className="agent-mono-label">{t("agent.composer.libraryTitle")}</span>
                <small>{libraryDrafts.length > 0 ? libraryDrafts.map(item => item.title).join(" · ") : ""}</small>
              </div>
              <div className="agent-modal-actions">
                <Button variant="ghost" size="icon-sm" aria-label={t("common.close")} title={t("common.close")} onClick={() => setLibraryOpen(false)}>
                  <X size={16} />
                </Button>
              </div>
            </header>
            <div className="agent-modal-body">
              <div className="agent-library-picker">
                <label className="roles-search">
                  <Search size={15} aria-hidden="true" />
                  <input
                    data-testid="agent-library-search"
                    aria-label={t("agent.composer.librarySearch")}
                    placeholder={t("agent.composer.librarySearch")}
                    value={librarySearch}
                    onChange={event => setLibrarySearch(event.target.value)}
                  />
                </label>
                {libraryLoading && <div className="agent-state-line" role="status"><Loader2 size={14} className="animate-spin" aria-hidden="true" />{t("common.loading")}</div>}
                {!libraryLoading && libraryList.length === 0 && <div className="agent-empty-block"><p>{t("agent.composer.libraryEmpty")}</p></div>}
                {libraryList.map(challenge => (
                  <div key={challenge.id} className="agent-library-row" data-testid={`agent-library-row-${challenge.id}`}>
                    <div>
                      <strong>{challenge.title}</strong>
                      <small>{[challenge.category, t("library.filesCount", { count: challenge.files.length })].filter(Boolean).join(" · ")}</small>
                    </div>
                    <Button size="sm" data-testid={`agent-library-pick-${challenge.id}`} disabled={libraryBusy === challenge.id} onClick={() => void pickLibrary(challenge)}>
                      {t("agent.composer.libraryPick")}
                    </Button>
                  </div>
                ))}
              </div>
            </div>
          </div>
        </div>
      )}

      {btwOpen && (
        <aside className="agent-btw-panel" style={{ width: btwWidth }} data-testid="agent-btw-panel" role="complementary" aria-label={t("agent.btw.title")}>
          <div
            className="agent-btw-resize"
            role="separator"
            aria-orientation="vertical"
            aria-label={t("agent.btw.resize")}
            aria-valuemin={280}
            aria-valuemax={Math.round((typeof window === "undefined" ? 1280 : window.innerWidth) * 0.65)}
            aria-valuenow={btwWidth}
            tabIndex={0}
            title={t("agent.btw.resize")}
            onPointerDown={event => { event.currentTarget.setPointerCapture(event.pointerId); setBtwDragging(true); }}
            onPointerMove={event => { if (btwDragging) setBtwWidth(Math.min(Math.round(window.innerWidth * 0.65), Math.max(280, window.innerWidth - event.clientX))); }}
            onPointerUp={() => setBtwDragging(false)}
            onPointerCancel={() => setBtwDragging(false)}
            onKeyDown={event => {
              if (event.key === "ArrowLeft") { event.preventDefault(); setBtwWidth(current => Math.min(Math.round(window.innerWidth * 0.65), current + 16)); }
              if (event.key === "ArrowRight") { event.preventDefault(); setBtwWidth(current => Math.max(280, current - 16)); }
            }}
          />
          <header className="agent-btw-head">
            <div>
              <span className="agent-mono-label">{t("agent.btw.title")}</span>
              {btwApprovalId && <code>#{shortId(btwApprovalId)}</code>}
            </div>
            <div className="agent-modal-actions">
              <Button variant="ghost" size="sm" data-testid="agent-btw-clear" disabled={btwItems.length === 0 || btwBusy} onClick={() => void clearBtw()}>{t("agent.btw.clear")}</Button>
              <Button variant="ghost" size="icon-sm" aria-label={t("agent.btw.close")} title={t("agent.btw.close")} onClick={() => setBtwOpen(false)} data-testid="agent-btw-close">
                <X size={16} />
              </Button>
            </div>
          </header>
          <div className="agent-btw-snapshot" data-testid="agent-btw-snapshot">
            <ShieldAlert size={12} aria-hidden="true" />
            {btwSnapshot ? (
              <span>
                {t("agent.btw.snapshot")} · {btwSnapshot.toolName} #{shortId(btwSnapshot.approvalId)} ·{" "}
                {isApprovalExpired(btwSnapshot, Date.now()) ? t("agent.approval.expired") : approvalStatusLabel(btwSnapshot.status)}
              </span>
            ) : (
              <span>{t("agent.btw.snapshotNone")}</span>
            )}
          </div>
          <p className="muted-copy agent-btw-note">{t("agent.btw.note")}</p>
          {btwError !== null && <ErrorNotice error={btwError} retry={() => void refreshSideQuestions()} testId="agent-btw-error" />}
          <div className="agent-btw-list" data-testid="agent-btw-list" aria-label={t("agent.btw.listAria")}>
            {btwLoading && btwItems.length === 0 && <div className="agent-state-line" role="status"><Loader2 size={14} className="animate-spin" aria-hidden="true" />{t("agent.btw.loading")}</div>}
            {!btwLoading && btwItems.length === 0 && <p className="agent-empty-hint">{t("agent.btw.empty")}</p>}
            {visibleBtw.map(item => (
              <div key={item.id} className="agent-btw-item" data-testid={`agent-btw-item-${item.id}`} data-status={item.status}>
                <div className="agent-btw-item-head">
                  <span className="sr-only" aria-hidden="true" data-testid={`agent-btw-raw-status-${item.id}`}>{item.status}</span>
                  <span className={`agent-pill ${btwStatusTone(item.status)}`} data-testid={`agent-btw-status-${item.id}`}>{btwStatusLabel(item.status)}</span>
                  <small title={new Date(item.created_at * 1000).toLocaleString()}>{formatClockTime(item.created_at, true)}</small>
                  {(item.status === "queued" || item.status === "running") && (
                    <Button variant="ghost" size="sm" data-testid={`agent-btw-cancel-${item.id}`} onClick={() => void cancelBtw(item.id)}>{t("agent.btw.cancel")}</Button>
                  )}
                </div>
                <p className="agent-btw-question">{item.question}</p>
                {item.status === "queued" || item.status === "running" ? (
                  <div className="agent-state-line" role="status"><Loader2 size={13} className="animate-spin" aria-hidden="true" />{t("agent.btw.thinking")}</div>
                ) : item.answer ? (
                  <div className="agent-btw-answer"><Markdown text={item.answer} /></div>
                ) : item.error ? (
                  <div className="agent-inline-warn" role="alert">{item.error}</div>
                ) : (
                  <p className="agent-empty-hint">{t("agent.btw.emptyAnswer")}</p>
                )}
                {item.model && <small className="agent-btw-meta">{item.model}</small>}
              </div>
            ))}
            {hiddenBtwCount > 0 && (
              <div className="agent-btw-more">
                <Button variant="outline" size="sm" data-testid="agent-btw-load-older" onClick={() => setBtwVisibleCount(current => current + BTW_PAGE)}>
                  {t("agent.btw.loadOlder")}
                </Button>
                <span className="muted-copy">{t("agent.btw.olderHint", { count: hiddenBtwCount })}</span>
              </div>
            )}
          </div>
          <div className="agent-btw-compose">
            <textarea
              data-testid="agent-btw-input"
              rows={3}
              maxLength={4000}
              value={btwQuestion}
              aria-label={t("agent.btw.placeholder")}
              placeholder={t("agent.btw.placeholder")}
              onChange={event => setBtwQuestion(event.target.value)}
              onKeyDown={event => {
                if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing && event.nativeEvent.keyCode !== 229) {
                  event.preventDefault();
                  void askBtw();
                }
              }}
            />
            <div className="agent-btw-compose-foot">
              <span className="muted-copy">{t("agent.btw.maxLengthHint", { count: btwQuestion.length })}</span>
              <span className="muted-copy">{t("agent.btw.independent")}</span>
            </div>
            <Button data-testid="agent-btw-ask" size="sm" disabled={btwBusy || !btwQuestion.trim() || !sessionId} onClick={() => void askBtw()}>
              {btwBusy ? <Loader2 size={13} className="animate-spin" aria-hidden="true" /> : <Send size={13} aria-hidden="true" />}
              {t("agent.btw.ask")}
            </Button>
          </div>
        </aside>
      )}

      {filesOpen && (
        <div className="agent-modal-layer" role="dialog" aria-modal="true" aria-label={t("agent.files.title")} data-testid="agent-files-dialog">
          <button type="button" className="agent-modal-scrim" aria-label={t("agent.files.close")} onClick={closeFiles} />
          <div className="agent-modal" ref={filesDialogRef} tabIndex={-1}>
            <header className="agent-modal-head">
              <div>
                <span className="agent-mono-label">{t("agent.files.title")}</span>
                <small>{session?.title}</small>
              </div>
              <div className="agent-modal-actions">
                <Button variant="outline" size="sm" data-testid="agent-open-workspace" onClick={() => { closeFiles(); window.location.hash = "workspace"; }}>
                  <FolderOpen size={13} aria-hidden="true" />
                  {t("agent.files.openWorkspace")}
                </Button>
                <Button variant="ghost" size="icon-sm" aria-label={t("agent.files.refresh")} title={t("agent.files.refresh")} onClick={() => void loadFiles()} data-testid="agent-files-refresh">
                  <RefreshCw size={15} />
                </Button>
                <Button variant="ghost" size="icon-sm" aria-label={t("agent.files.close")} title={t("agent.files.close")} onClick={closeFiles} data-testid="agent-files-close">
                  <X size={16} />
                </Button>
              </div>
            </header>
            <div className="agent-modal-body">
              <div className="agent-files-list" aria-label={t("agent.files.listAria")}>
                <div className="agent-archives-block" data-testid="agent-archives-block">
                  <div className="agent-preview-head">
                    <span className="agent-mono-label">{t("agent.archive.title")}</span>
                    <Button variant="ghost" size="icon-sm" aria-label={t("common.refresh")} title={t("common.refresh")} onClick={() => void loadArchives()}>
                      <RefreshCw size={13} />
                    </Button>
                  </div>
                  {archivesError !== null && <ErrorNotice error={archivesError} retry={() => void loadArchives()} testId="agent-archives-error" />}
                  {archives.length === 0 && <p className="agent-empty-hint">{t("agent.archive.empty")}</p>}
                  {archives.map(archive => (
                    <div key={archive.id} className="agent-file-row" data-testid={`agent-archive-${archive.id}`}>
                      <span className="agent-file-path">{archive.filename}</span>
                      <span className="agent-file-size">{formatBytes(archive.size_bytes)}</span>
                      <a className="agent-icon-button" href={agentApi.archiveDownloadUrl(archive.id)} download={archive.filename} aria-label={`${t("agent.files.download")} ${archive.filename}`} title={t("agent.files.download")}>
                        <Download size={14} />
                      </a>
                      <button type="button" className="agent-icon-button" data-testid={`agent-archive-restore-${archive.id}`} title={t("agent.archive.restoreAria", { filename: archive.filename })} aria-label={t("agent.archive.restoreAria", { filename: archive.filename })} disabled={archiveBusy === `restore:${archive.id}`} onClick={() => void restoreArchiveNow(archive.id)}>
                        <RotateCcw size={13} />
                      </button>
                      <button type="button" className="agent-icon-button" title={t("agent.archive.deleteAria", { filename: archive.filename })} aria-label={t("agent.archive.deleteAria", { filename: archive.filename })} disabled={archiveBusy === archive.id} onClick={() => void deleteArchiveNow(archive.id)}>
                        <Trash2 size={13} />
                      </button>
                    </div>
                  ))}
                </div>
                {filesLoading && <div className="agent-state-line" role="status"><Loader2 size={14} className="animate-spin" aria-hidden="true" />{t("agent.files.loading")}</div>}
                {filesError !== null && <ErrorNotice error={filesError} retry={() => void loadFiles()} testId="agent-files-error" />}
                {!filesLoading && filesError === null && filesList.length === 0 && (
                  <div className="agent-empty-block"><p>{t("agent.files.empty")}</p></div>
                )}
                {filesList.map(file => {
                  const fileSession = file.session_id || sessionId;
                  const selected = previewPath === file.path && previewSessionId === fileSession;
                  return (
                    <div
                      key={`${file.session_id || "self"}-${file.path}`}
                      className={cn("agent-file-row", selected && "selected")}
                      data-testid={file.session_id ? `agent-file-child-${file.session_id}-${file.path}` : `agent-file-${file.path}`}
                    >
                      <button type="button" className="agent-file-main" onClick={() => void previewFile(file.path, fileSession)} title={file.path} aria-pressed={selected}>
                        <FileText size={14} aria-hidden="true" />
                        <span className="agent-file-path">{file.path}</span>
                        {file.session_id && (
                          <span className="agent-file-child" data-testid={`agent-file-child-label-${file.session_id}`}>
                            {t("agent.files.childSession", { role: file.session_role || "", id: shortId(file.session_id) })}
                          </span>
                        )}
                        <span className="agent-file-kind">{t(FILE_KIND_KEYS[file.kind] ?? "agent.files.kind.other")}</span>
                        <span className="agent-file-size">{formatBytes(file.size)}</span>
                      </button>
                      <a
                        className="agent-icon-button"
                        href={fileSession ? agentApi.fileDownloadUrl(fileSession, file.path) : "#"}
                        download={file.path.split("/").pop()}
                        aria-label={`${t("agent.files.download")} ${file.path}`}
                        title={t("agent.files.download")}
                      >
                        <Download size={14} />
                      </a>
                    </div>
                  );
                })}
              </div>
              <div className="agent-file-preview" data-testid="agent-file-preview">
                <div className="agent-preview-head">
                  <span className="agent-mono-label">{t("agent.files.previewTitle")}</span>
                  {previewPath && <code>{previewPath}</code>}
                </div>
                {!previewPath && <p className="agent-empty-hint">{t("agent.files.previewEmpty")}</p>}
                {previewLoading && <div className="agent-state-line" role="status"><Loader2 size={14} className="animate-spin" aria-hidden="true" />{t("agent.files.previewLoading")}</div>}
                {previewError !== null && <ErrorNotice error={previewError} retry={() => void previewFile(previewPath, previewSessionId || sessionId)} testId="agent-file-preview-error" />}
                {preview && (
                  <>
                    {preview.truncated && <div className="agent-inline-warn">{t("agent.files.truncated")}</div>}
                    {preview.binary ? (
                      <p className="agent-empty-hint">{t("agent.files.binary")}</p>
                    ) : (
                      <pre className="agent-code-block agent-preview-content">{preview.content}</pre>
                    )}
                  </>
                )}
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

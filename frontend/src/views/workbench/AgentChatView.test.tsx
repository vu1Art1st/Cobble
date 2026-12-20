import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { AgentChatView, buildTranscript } from "./AgentChatView";
import type { AgentEvent } from "@/lib/agent-api";

const base = { session_id: "s-1", created_at: 100 };

function ev(seq: number, type: string, payload: Record<string, unknown>, runId = "r-1"): AgentEvent {
  return { ...base, seq, type, run_id: runId, turn_id: "t-1", payload };
}

describe("AgentChatView transcript builder", () => {
  it("merges deltas and pairs tool calls, results and approvals", () => {
    const events: AgentEvent[] = [
      ev(1, "message.user", { text: "solve it", attachments: [{ id: "a", name: "a.txt", size: 3, path: "/x" }] }),
      ev(2, "run.started", {}),
      ev(3, "assistant.thinking_delta", { text: "think " }),
      ev(4, "assistant.thinking_delta", { text: "more" }),
      ev(5, "assistant.text_delta", { text: "hel" }),
      ev(6, "assistant.text_delta", { text: "lo" }),
      ev(7, "tool.requested", { tool_run_id: "tr-1", tool_use_id: "u-1", tool_name: "Shell", input: { command: "echo hi" }, approval_required: true }),
      ev(8, "approval.requested", { approval_id: "ap-1", tool_run_id: "tr-1", tool_use_id: "u-1", tool_name: "Shell", input: { command: "echo hi" }, summary: "run shell" }),
      ev(9, "approval.resolved", { approval_id: "ap-1", status: "approved", decided_by: "operator" }),
      ev(10, "tool.started", { tool_run_id: "tr-1", tool_name: "Shell" }),
      ev(11, "tool.result", { tool_run_id: "tr-1", tool_use_id: "u-1", tool_name: "Shell", status: "completed", is_error: false, output: "hi", exit_code: 0, duration_ms: 12, artifact_id: "agt-1", evidence_id: "ev-1", sha256: "abc" }),
      ev(12, "run.finished", { status: "completed", terminal_reason: "completed" }),
    ];
    const items = buildTranscript(events);
    expect(items.map(item => item.kind)).toEqual(["user", "thinking", "text", "tool", "approval"]);
    const thinking = items[1];
    const text = items[2];
    const tool = items[3];
    const approval = items[4];
    expect(thinking.kind === "thinking" && thinking.text).toBe("think more");
    expect(text.kind === "text" && text.text).toBe("hello");
    expect(tool.kind === "tool" && tool.status).toBe("completed");
    expect(tool.kind === "tool" && tool.exitCode).toBe(0);
    expect(approval.kind === "approval" && approval.status).toBe("approved");
    expect(approval.kind === "approval" && approval.decidedBy).toBe("operator");
  });

  it("renders research, experiment, outcome and delegation events", () => {
    const events: AgentEvent[] = [
      ev(1, "message.user", { text: "solve", attachments: [] }),
      ev(2, "run.started", {}),
      ev(3, "research.state", { status: "active", objective: "find flag", summary: "started", continuations: 0, requests: 1 }),
      ev(4, "research.state", { status: "completed", objective: "find flag", summary: "goal met", evidence_ids: ["t000001"], continuations: 0, requests: 2 }),
      ev(5, "research.continuation", { continuation: 1, idle_stops: 0 }),
      ev(6, "research.experiment", { experiment_id: "exp-abc", hypothesis: "h", changed_variable: "v", prediction: "p" }),
      ev(7, "outcome.updated", {
        outcome_id: "out-1",
        state: "verified",
        verification_level: "observed",
        summary: "flag verified",
        criterion: "flag",
        verification: "reproduced with the checker",
        evidence: [{ session_id: "s-1", id: "t000001" }],
        artifacts: ["workspace/WRITEUP.md"],
      }),
      ev(8, "delegation.created", { child_session_id: "s-child", agent_key: "solver", state: "running", task: "solve A" }),
      ev(9, "delegation.updated", { child_session_id: "s-child", agent_key: "solver", state: "completed", result_preview: "A done" }),
      ev(10, "run.finished", { status: "stalled", terminal_reason: "stalled" }),
    ];
    const items = buildTranscript(events);
    const research = items.filter(item => item.kind === "research");
    expect(research.length).toBe(1);
    expect(research[0].kind === "research" && research[0].status).toBe("completed");
    expect(research[0].kind === "research" && research[0].evidenceIds).toEqual(["t000001"]);
    expect(items.filter(item => item.kind === "notice" && item.status === "continuation").length).toBe(1);
    const experiment = items.find(item => item.kind === "experiment");
    expect(experiment?.kind === "experiment" && experiment?.experimentId).toBe("exp-abc");
    const outcome = items.find(item => item.kind === "outcome");
    expect(outcome?.kind === "outcome" && outcome?.outcome.state).toBe("verified");
    expect(outcome?.kind === "outcome" && outcome?.outcome.artifacts).toEqual(["workspace/WRITEUP.md"]);
    const delegation = items.filter(item => item.kind === "delegation");
    expect(delegation.length).toBe(1);
    expect(delegation[0].kind === "delegation" && delegation[0].state).toBe("completed");
    expect(delegation[0].kind === "delegation" && delegation[0].resultPreview).toBe("A done");
    expect(items.some(item => item.kind === "notice" && item.status === "stalled")).toBe(true);
  });

  it("surfaces failed and cancelled runs without inventing success", () => {
    const failed = buildTranscript([
      ev(1, "message.user", { text: "x" }),
      ev(2, "run.started", {}),
      ev(3, "run.finished", { status: "failed", error: "model unavailable" }),
    ]);
    expect(failed.some(item => item.kind === "error" && item.message === "model unavailable")).toBe(true);
    const cancelled = buildTranscript([
      ev(1, "message.user", { text: "x" }),
      ev(2, "run.started", {}),
      ev(3, "run.finished", { status: "cancelled", terminal_reason: "cancelled_by_operator" }),
    ]);
    expect(cancelled.some(item => item.kind === "notice" && item.status === "cancelled")).toBe(true);
  });
});

describe("AgentChatView shell", () => {
  it("renders the four-column skeleton with draft composer and no fake approval buttons", () => {
    const html = renderToStaticMarkup(<AgentChatView sessionId="" draftRequest={1} selectSession={() => undefined} />);
    expect(html).toContain('data-testid="page-agent-chat"');
    expect(html).toContain('data-testid="agent-session-list"');
    expect(html).toContain('data-testid="agent-composer-input"');
    expect(html).toContain('data-testid="agent-session-new"');
    expect(html).toContain('data-testid="agent-role-select"');
    expect(html).not.toContain('data-testid="agent-approval-allow"');
  });
});

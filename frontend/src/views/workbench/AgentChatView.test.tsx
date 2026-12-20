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
    expect(html).not.toContain('data-testid="agent-approval-allow"');
  });
});

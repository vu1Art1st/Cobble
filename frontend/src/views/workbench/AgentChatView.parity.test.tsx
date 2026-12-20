import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { AgentChatView, buildRenderUnits, buildTranscript } from "./AgentChatView";
import {
  btwStatusLabel,
  endReasonLabel,
  endReasonTone,
  eventLabel,
  executionLabel,
  executionTone,
  formatMonthDayTime,
  outcomeLabel,
  outcomeTone,
  researchStatusLabel,
  riskLabel,
  toolStatusLabel,
  verificationLevelLabel,
} from "@/components/workbench/agent-status";
import type { AgentEvent } from "@/lib/agent-api";

const base = { session_id: "s-1", created_at: 1_700_000_000, turn_id: "t-1" };
function ev(seq: number, type: string, payload: Record<string, unknown>, runId = "r-1"): AgentEvent {
  return { ...base, seq, type, run_id: runId, payload };
}

describe("agent status dictionary", () => {
  it("translates every execution / outcome / verification / end-reason value without leaking enums", () => {
    expect(executionLabel("running")).toBe("执行中");
    expect(executionLabel("chat_only")).toBe("仅文字问答");
    expect(executionLabel("budget_exhausted")).toBe("预算用尽");
    expect(executionLabel("stalled")).toBe("进展停滞");
    expect(executionLabel("completed")).toBe("运行结束");
    expect(executionLabel("cancelled")).toBe("已取消");
    expect(executionLabel("timed_out")).toBe("已超时");
    expect(executionLabel("failed")).toBe("执行失败");
    expect(executionLabel("idle")).toBe("待命");
    expect(executionLabel("something_new")).toBe("状态未知");
    expect(executionLabel("idle", true)).toBe("执行中");
    expect(outcomeLabel("verified")).toBe("已验证 · Agent 报告");
    expect(outcomeLabel("partial")).toBe("部分进展");
    expect(outcomeLabel("blocked")).toBe("目标受阻");
    expect(outcomeLabel("unverified")).toBe("目标待验证");
    expect(outcomeLabel("weird")).toBe("目标待验证");
    expect(verificationLevelLabel("inference")).toBe("推断");
    expect(verificationLevelLabel("observed")).toBe("实际观察");
    expect(verificationLevelLabel("reproduced")).toBe("隔离实验复现");
    expect(verificationLevelLabel("accepted")).toBe("平台接受");
    expect(verificationLevelLabel("weird")).toBe("未分级");
    expect(endReasonLabel("research_memory_unavailable")).toBe("研究记录暂不可读");
    expect(endReasonLabel("budget_exhausted")).toBe("研究预算用尽");
    expect(endReasonLabel("stalled")).toBe("连续检查没有新增证据");
    expect(endReasonLabel("completed")).toBe("正常结束");
    expect(endReasonLabel("cancelled_by_operator")).toBe("已取消（操作员）");
    expect(endReasonLabel("mystery")).toBe("未知原因");
    expect(researchStatusLabel("completed")).toBe("研究完成");
    expect(btwStatusLabel("completed")).toBe("已完成");
    expect(toolStatusLabel("failed")).toBe("失败");
    expect(riskLabel("high")).toBe("高");
    expect(eventLabel("tool.result")).toBe("工具结果");
    expect(eventLabel("unknown.event")).toBe("事件");
  });

  it("assigns tones for execution / outcome / end reasons", () => {
    expect(executionTone("completed")).toBe("ok");
    expect(executionTone("running")).toBe("warn");
    expect(executionTone("failed")).toBe("bad");
    expect(executionTone("idle")).toBe("idle");
    expect(outcomeTone("verified")).toBe("ok");
    expect(outcomeTone("blocked")).toBe("warn");
    expect(outcomeTone("unverified")).toBe("idle");
    expect(endReasonTone("completed")).toBe("ok");
    expect(endReasonTone("cancelled_by_operator")).toBe("warn");
    expect(endReasonTone("model_error")).toBe("bad");
    expect(formatMonthDayTime(1_700_000_000)).toMatch(/^\d{2}\/\d{2} \d{2}:\d{2}$/);
  });
});

describe("transcript grouping for prtseek parity", () => {
  it("folds non-answer thinking/text into one step with 含推理 and keeps the final text as the answer", () => {
    const items = buildTranscript([
      ev(1, "message.user", { text: "solve", attachments: [] }),
      ev(2, "run.started", {}),
      ev(3, "assistant.thinking_delta", { text: "plan the tool call" }),
      ev(4, "assistant.text_delta", { text: "I will inspect the file first." }),
      ev(5, "tool.requested", { tool_run_id: "tr-1", tool_use_id: "u-1", tool_name: "Shell", input: { command: "echo hi" } }),
      ev(6, "tool.started", { tool_run_id: "tr-1", tool_name: "Shell" }),
      ev(7, "tool.result", { tool_run_id: "tr-1", tool_use_id: "u-1", tool_name: "Shell", status: "completed", output: "hi" }),
      ev(8, "assistant.thinking_delta", { text: "summarize" }),
      ev(9, "assistant.text_delta", { text: "Final answer **here**." }),
      ev(10, "run.finished", { status: "completed", terminal_reason: "completed" }),
    ]);
    const units = buildRenderUnits(items);
    expect(units.map(unit => unit.kind)).toEqual(["item", "step", "item", "step", "answer"]);
    const step = units[1];
    expect(step.kind === "step" && step.hasReasoning).toBe(true);
    expect(step.kind === "step" && step.segments.map(segment => segment.kind)).toEqual(["thinking", "text"]);
    const secondStep = units[3];
    expect(secondStep.kind === "step" && secondStep.hasReasoning).toBe(true);
    expect(secondStep.kind === "step" && secondStep.segments).toEqual([{ kind: "thinking", text: "summarize" }]);
    const answer = units[4];
    expect(answer.kind === "answer" && answer.text).toBe("Final answer **here**.");
    expect(answer.kind === "answer" && answer.createdAt).toBe(1_700_000_000);
  });

  it("keeps each answer visible across host research continuation segments", () => {
    const items = buildTranscript([
      ev(1, "message.user", { text: "solve", attachments: [] }),
      ev(2, "run.started", {}),
      ev(3, "assistant.thinking_delta", { text: "finalize" }),
      ev(4, "assistant.text_delta", { text: "First natural answer with tools done." }),
      ev(5, "research.continuation", { continuation: 1, idle_stops: 0 }),
      ev(6, "assistant.thinking_delta", { text: "checkpoint" }),
      ev(7, "assistant.text_delta", { text: "Checkpoint note." }),
      ev(8, "run.finished", { status: "stalled", terminal_reason: "stalled" }),
    ]);
    const units = buildRenderUnits(items);
    expect(units.map(unit => unit.kind)).toEqual(["item", "step", "answer", "item", "step", "answer", "item"]);
    const answers = units.filter(unit => unit.kind === "answer");
    expect(answers.map(unit => (unit.kind === "answer" ? unit.text : ""))).toEqual(["First natural answer with tools done.", "Checkpoint note."]);
  });

  it("inserts a round divider before every user message after the first and respects the hidden round offset", () => {
    const items = buildTranscript([
      ev(1, "message.user", { text: "one", attachments: [] }, "r-1"),
      ev(2, "run.started", {}, "r-1"),
      ev(3, "assistant.text_delta", { text: "first answer" }, "r-1"),
      ev(4, "run.finished", { status: "completed" }, "r-1"),
      ev(5, "message.user", { text: "two", attachments: [] }, "r-2"),
      ev(6, "run.started", {}, "r-2"),
      ev(7, "assistant.text_delta", { text: "second answer" }, "r-2"),
      ev(8, "run.finished", { status: "completed" }, "r-2"),
    ]);
    const units = buildRenderUnits(items);
    expect(units.map(unit => unit.kind)).toEqual(["item", "answer", "round", "item", "answer"]);
    const round = units[2];
    expect(round.kind === "round" && round.round).toBe(2);
    const paged = buildRenderUnits(items.slice(2), 1);
    expect(paged[0].kind === "round" && paged[0].round).toBe(2);
  });

  it("renders archive creation / failure, prompt fallback and model fallback events", () => {
    const items = buildTranscript([
      ev(1, "message.user", { text: "x", attachments: [] }),
      ev(2, "run.started", {}),
      ev(3, "archive.created", { filename: "turn-archive-t1-abc.zip", reason: "timeout" }),
      ev(4, "archive.failed", { reason: "timeout", error: "disk full" }),
      ev(5, "prompt.template_error", { role: "solver", error: "bad template" }),
      ev(6, "model.fallback", { from_model: "m-a", to_model: "m-b", reason: "timeout" }),
      ev(7, "run.finished", { status: "completed", terminal_reason: "completed" }),
    ]);
    const notice = items.find(item => item.kind === "notice" && item.status === "archive");
    expect(notice && notice.kind === "notice" && notice.title).toBe("本轮已留档：turn-archive-t1-abc.zip");
    const failed = items.find(item => item.kind === "error" && item.status === "archive_failed");
    expect(failed && failed.kind === "error" && failed.message).toContain("disk full");
    expect(items.some(item => item.kind === "notice" && item.status === "prompt_error")).toBe(true);
    const fallback = items.find(item => item.kind === "notice" && item.status === "model");
    expect(fallback && fallback.kind === "notice" && fallback.title).toContain("m-a → m-b");
  });

  it("keeps approval fingerprints and expiry from approval.requested", () => {
    const items = buildTranscript([
      ev(1, "message.user", { text: "x", attachments: [] }),
      ev(2, "run.started", {}),
      ev(3, "approval.requested", {
        approval_id: "ap-1", tool_run_id: "tr-1", tool_name: "Shell", input: { command: "id" }, summary: "run id",
        input_sha256: "deadbeef", expires_at: 1_700_000_120, risk: "high", rule: "r1", detail: { judge: "deepseek", source: "policy" },
      }),
    ]);
    const approval = items.find(item => item.kind === "approval");
    expect(approval && approval.kind === "approval" && approval.inputSha256).toBe("deadbeef");
    expect(approval && approval.kind === "approval" && approval.expiresAt).toBe(1_700_000_120);
    expect(approval && approval.kind === "approval" && approval.judge).toBe("deepseek");
  });
});

describe("AgentChatView parity shell", () => {
  it("renders the mission bar, status-pill testids and a11y labels in the draft state", () => {
    const html = renderToStaticMarkup(<AgentChatView sessionId="" draftRequest={1} selectSession={() => undefined} />);
    expect(html).toContain("CTF CONTROL");
    expect(html).toContain("DRAFT");
    expect(html).toContain('data-testid="agent-mission-bar"');
    expect(html).toContain('data-testid="agent-mobile-sessions"');
    expect(html).toContain('aria-label="会话列表"');
    expect(html).toContain('data-testid="agent-composer-input"');
    expect(html).toContain("例如：分析附件");
    expect(html).not.toContain('data-testid="agent-approval-allow"');
  });
});

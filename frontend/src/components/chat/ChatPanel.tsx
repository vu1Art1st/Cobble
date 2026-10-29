import { FormEvent, useEffect, useMemo, useState } from "react";
import {
  AlertCircle,
  CheckSquare2,
  CornerDownLeft,
  Loader2,
  PlayCircle,
  RotateCcw,
  Send,
  StopCircle,
} from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { ApprovalCard } from "@/components/chat/ApprovalCard";
import { TimelineEvent } from "@/components/chat/TimelineEvent";
import { ToolRunCard } from "@/components/chat/ToolRunCard";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
import { useTaskEvents } from "@/hooks/useTaskEvents";
import {
  cancelHarness,
  createTask,
  listApprovals,
  listTimeline,
  listToolRuns,
  recoverTask,
  runAgentTurn,
  wrapUpTask,
} from "@/lib/api";
import { cn } from "@/lib/utils";
import { useWorkspaceStore } from "@/stores/workspace";
import type { TaskEvent } from "@/types/domain";

interface ChatPanelProps {
  caseId: string | null;
  taskId: string | null;
}

export function ChatPanel({ caseId, taskId }: ChatPanelProps): JSX.Element {
  const queryClient = useQueryClient();
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);
  const setActiveTask = useWorkspaceStore((state) => state.setActiveTask);
  const lastTurn = useWorkspaceStore((state) =>
    taskId === null ? undefined : state.lastTurnByTask[taskId],
  );
  const setLastTurn = useWorkspaceStore((state) => state.setLastTurn);
  const [draft, setDraft] = useState("");
  const [turnError, setTurnError] = useState<string | null>(null);

  const timeline = useQuery({
    queryKey: ["timeline", taskId],
    queryFn: () => listTimeline(taskId ?? ""),
    enabled: taskId !== null,
  });
  const initialSeq = timeline.data?.events.at(-1)?.seq ?? 0;
  const live = useTaskEvents(taskId, initialSeq);

  const approvals = useQuery({
    queryKey: ["approvals", caseId],
    queryFn: () => listApprovals(caseId ?? ""),
    enabled: caseId !== null,
  });
  const toolRuns = useQuery({
    queryKey: ["tool-runs", caseId],
    queryFn: () => listToolRuns(caseId ?? ""),
    enabled: caseId !== null,
  });

  const pendingApprovals = (approvals.data?.approvals ?? []).filter(
    (approval) => approval.status === "pending",
  );
  const runs = taskId
    ? (toolRuns.data?.tool_runs ?? []).filter((run) => run.task_id === taskId)
    : (toolRuns.data?.tool_runs ?? []);

  const events = useMemo(() => mergeEvents(timeline.data?.events ?? [], live.events), [
    live.events,
    timeline.data?.events,
  ]);
  const lastEvent = events.at(-1);

  useEffect(() => {
    if (lastTurn !== undefined) {
      void queryClient.invalidateQueries({ queryKey: ["timeline", lastTurn.task_id] });
      void queryClient.invalidateQueries({ queryKey: ["evidence", lastTurn.case_id] });
    }
  }, [lastTurn, queryClient]);

  const sendTurn = useMutation({
    mutationFn: async (userRequest: string) => {
      if (caseId === null) {
        throw new Error("请先选择或创建案件");
      }
      const activeTaskId =
        taskId ??
        (
          await createTask(caseId, {
            goal: userRequest,
          })
        ).id;
      if (taskId === null) {
        setActiveTask(caseId, activeTaskId);
      }
      return runAgentTurn(activeTaskId, {
        role: "planner",
        user_request: userRequest,
      });
    },
    onMutate: () => setTurnError(null),
    onSuccess: (turn) => {
      setLastTurn(turn);
      setDraft("");
      void queryClient.invalidateQueries({ queryKey: ["timeline", turn.task_id] });
      void queryClient.invalidateQueries({ queryKey: ["checkpoints", turn.task_id] });
      void queryClient.invalidateQueries({ queryKey: ["summaries", turn.task_id] });
      void queryClient.invalidateQueries({ queryKey: ["tool-runs", turn.case_id] });
      void queryClient.invalidateQueries({ queryKey: ["approvals", turn.case_id] });
      void queryClient.invalidateQueries({ queryKey: ["evidence", turn.case_id] });
    },
    onError: (error) => setTurnError(error instanceof Error ? error.message : "Agent turn 失败"),
  });

  const cancel = useMutation({
    mutationFn: cancelHarness,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["harness"] }),
  });
  const recover = useMutation({
    mutationFn: recoverTask,
    onSuccess: () => {
      if (taskId !== null) {
        void queryClient.invalidateQueries({ queryKey: ["timeline", taskId] });
        void queryClient.invalidateQueries({ queryKey: ["checkpoints", taskId] });
      }
    },
  });
  const wrapUp = useMutation({
    mutationFn: () => {
      if (taskId === null) {
        throw new Error("没有可 wrap-up 的任务");
      }
      return wrapUpTask(taskId, "请汇总当前证据、结论和未验证风险，生成本地报告草稿。");
    },
    onSuccess: (turn) => {
      setLastTurn(turn);
      void queryClient.invalidateQueries({ queryKey: ["timeline", turn.task_id] });
      void queryClient.invalidateQueries({ queryKey: ["checkpoints", turn.task_id] });
    },
  });

  const onSend = (event: FormEvent<HTMLFormElement>): void => {
    event.preventDefault();
    const value = draft.trim();
    if (value.length === 0 || sendTurn.isPending) {
      return;
    }
    sendTurn.mutate(value);
  };

  if (caseId === null) {
    return (
      <div className="grid-noise flex min-h-0 flex-1 place-items-center bg-background">
        <EmptyState
          icon={AlertCircle}
          title="选择案件后开始分析"
          description="Cobble 将先建立本地授权边界，再创建任务、执行 Agent turn，并把工具调用和证据放入同一条可审计时间线。"
          action={
            <Button onClick={() => setActiveView("cases")}>
              <CheckSquare2 className="h-3.5 w-3.5" />
              创建案件
            </Button>
          }
        />
      </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-background">
      <div className="flex min-h-0 flex-1 flex-col xl:flex-row">
        <section className="flex min-h-0 min-w-0 flex-1 flex-col border-border xl:border-r">
          <div className="flex min-h-9 shrink-0 items-center gap-2 border-b border-border px-3 py-1.5">
            <span className="min-w-0 flex-1 truncate text-sm font-semibold">Agent 会话</span>
            <StatusPill tone={live.state === "open" ? "success" : live.state === "error" ? "danger" : "warning"}>
              事件流 {live.state}
            </StatusPill>
            {lastTurn ? (
              <StatusPill tone={lastTurn.state === "blocked" ? "danger" : "primary"}>
                {lastTurn.estimated_tokens}/{lastTurn.input_budget_tokens} tokens
              </StatusPill>
            ) : null}
          </div>

          <div className="thin-scrollbar min-h-0 flex-1 overflow-auto">
            {events.length === 0 ? (
              <EmptyState
                icon={PlayCircle}
                title={timeline.isLoading ? "正在恢复时间线" : "等待分析目标"}
                description="输入目标后，Cobble 会创建任务并展示 intent、checkpoint、工具调用和证据摘要。"
              />
            ) : (
              events.map((event) => <TimelineEvent key={event.event_id} event={event} />)
            )}

            {runs.length > 0 ? (
              <div className="flex flex-col gap-2 p-3">
                <div className="text-xs font-semibold text-muted-foreground">Tool Runs</div>
                {runs.slice(0, 8).map((run) => (
                  <ToolRunCard key={run.id} run={run} />
                ))}
              </div>
            ) : null}
          </div>
        </section>

        <section className="flex min-h-0 w-full shrink-0 flex-col border-t border-border xl:w-80 xl:border-t-0">
          <div className="flex min-h-9 shrink-0 items-center gap-2 border-b border-border px-3 py-1.5">
            <span className="min-w-0 flex-1 truncate text-sm font-semibold">任务控制</span>
            <StatusPill tone={taskId ? "primary" : "neutral"}>{taskId ?? "未创建任务"}</StatusPill>
          </div>
          <div className="thin-scrollbar flex min-h-0 flex-1 flex-col gap-3 overflow-auto p-3">
            {pendingApprovals.length > 0 ? (
              <div className="flex flex-col gap-2">
                <div className="text-xs font-semibold text-muted-foreground">待审批动作</div>
                {pendingApprovals.map((approval) => (
                  <ApprovalCard key={approval.id} approval={approval} />
                ))}
              </div>
            ) : (
              <div className="rounded-lg border border-border bg-card p-3 text-xs text-muted-foreground">
                当前没有待审批动作。高危设备、Frida、重打包和网络变更会在这里出现。
              </div>
            )}

            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                variant="outline"
                disabled={cancel.isPending}
                onClick={() => cancel.mutate()}
              >
                <StopCircle className="h-3.5 w-3.5" />
                取消运行
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={taskId === null || recover.isPending}
                onClick={() => {
                  if (taskId !== null) {
                    recover.mutate(taskId);
                  }
                }}
              >
                <RotateCcw className="h-3.5 w-3.5" />
                恢复任务
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={taskId === null || wrapUp.isPending}
                onClick={() => wrapUp.mutate()}
              >
                <CheckSquare2 className="h-3.5 w-3.5" />
                生成报告
              </Button>
            </div>
            {recover.error ? <ErrorText message={recover.error.message} /> : null}
            {wrapUp.error ? <ErrorText message={wrapUp.error.message} /> : null}
          </div>
        </section>
      </div>

      <form onSubmit={onSend} className="shrink-0 border-t border-border bg-card p-2">
        <div
          className={cn(
            "rounded-lg border bg-background transition-colors focus-within:ring-2 focus-within:ring-ring/40",
            turnError ? "border-destructive" : "border-input",
          )}
        >
          <textarea
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
                event.currentTarget.form?.requestSubmit();
              }
            }}
            placeholder="输入 CTF 样本目标、授权范围约束或需要审阅的假设…"
            className="thin-scrollbar min-h-20 w-full resize-none bg-transparent px-3 py-2 text-sm outline-none placeholder:text-muted-foreground"
            disabled={caseId === null}
          />
          <div className="flex items-center gap-2 border-t border-border px-2 py-1.5">
            <span className="hidden items-center gap-1 text-[11px] text-muted-foreground sm:flex">
              <CornerDownLeft className="h-3 w-3" />
              Ctrl+Enter 发送
            </span>
            <span className="min-w-0 flex-1 truncate text-[11px] text-muted-foreground">
              {caseId}
            </span>
            {turnError ? <ErrorText message={turnError} /> : null}
            <Button type="submit" size="sm" disabled={sendTurn.isPending || draft.trim().length === 0}>
              {sendTurn.isPending ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Send className="h-3.5 w-3.5" />
              )}
              发送
            </Button>
          </div>
        </div>
      </form>
      {lastEvent ? <span className="sr-only">最新事件 {lastEvent.kind}</span> : null}
    </div>
  );
}

function mergeEvents(base: TaskEvent[], live: TaskEvent[]): TaskEvent[] {
  const events = new Map<string, TaskEvent>();
  for (const event of [...base, ...live]) {
    events.set(event.event_id, event);
  }
  return [...events.values()].sort((left, right) => left.seq - right.seq);
}

function ErrorText({ message }: { message: string }): JSX.Element {
  return <span className="truncate text-[11px] text-destructive">{message}</span>;
}

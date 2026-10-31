import { FormEvent, useEffect, useMemo, useState } from "react";
import {
  FolderOpen,
  CheckSquare2,
  MessageSquare,
  Loader2,
  PlayCircle,
  RotateCcw,
  ArrowUp,
  Flag,
  CheckCircle2,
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
  runCobbleTurn,
  saveTaskFlagEvidence,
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
  const draftGoal = useWorkspaceStore((state) => state.draftGoal);
  const setDraftGoal = useWorkspaceStore((state) => state.setDraftGoal);
  const [draft, setDraft] = useState(draftGoal);
  const [flagDraft, setFlagDraft] = useState("");
  const [flagEvidenceId, setFlagEvidenceId] = useState<string | null>(null);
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
    if (draftGoal.length > 0) { setDraft(draftGoal); setDraftGoal(""); }
  }, [draftGoal, setDraftGoal]);

  useEffect(() => {
    if (lastTurn !== undefined) {
      void queryClient.invalidateQueries({ queryKey: ["timeline", lastTurn.task_id] });
      void queryClient.invalidateQueries({ queryKey: ["evidence", lastTurn.case_id] });
    }
  }, [lastTurn, queryClient]);

  const sendTurn = useMutation({
    mutationFn: async (userRequest: string) => {
      if (caseId === null) {
        throw new Error("请先选择或创建题目");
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
      return runCobbleTurn(activeTaskId, {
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
    onError: (error) => setTurnError(error instanceof Error ? error.message : "解题轮次 失败"),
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
        throw new Error("没有可汇总的题目");
      }
      return wrapUpTask(taskId, "请汇总 Flag当前证据、结论和未验证风险，生成本地报告草稿。");
    },
    onSuccess: (turn) => {
      setLastTurn(turn);
      void queryClient.invalidateQueries({ queryKey: ["timeline", turn.task_id] });
      void queryClient.invalidateQueries({ queryKey: ["checkpoints", turn.task_id] });
      void queryClient.invalidateQueries({ queryKey: ["cases"] });
    },
  });
  const saveFlag = useMutation({
    mutationFn: () => {
      if (taskId === null) {
        throw new Error("没有可关联的解题任务");
      }
      const value = flagDraft.trim();
      if (value.length === 0) {
        throw new Error("请输入已确认的 Flag");
      }
      return saveTaskFlagEvidence(taskId, { flag: value });
    },
    onSuccess: (record) => {
      setFlagDraft("");
      setFlagEvidenceId(record.id);
      void queryClient.invalidateQueries({ queryKey: ["evidence", record.case_id] });
      void queryClient.invalidateQueries({ queryKey: ["cases"] });
    },
    onError: () => setFlagEvidenceId(null),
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
          icon={FolderOpen}
          title="开始解题"
          description="选择题目的附件与 Flag 格式，开始分析。"
          action={
            <Button onClick={() => setActiveView("cases")}>
              <CheckSquare2 className="h-3.5 w-3.5" />
              创建题目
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
            <span className="min-w-0 flex-1 truncate text-sm font-semibold">解题会话</span>
            <StatusPill tone={live.state === "open" ? "success" : live.state === "error" ? "danger" : "warning"}>
              实时记录
            </StatusPill>
            {lastTurn ? (
              <StatusPill tone={lastTurn.state === "blocked" ? "danger" : "primary"}>
                上下文 {Math.round(lastTurn.estimated_tokens / lastTurn.input_budget_tokens * 100)}%
              </StatusPill>
            ) : null}
          </div>

          <div className="thin-scrollbar min-h-0 flex-1 overflow-auto">
            {events.length === 0 ? (
              <EmptyState
                icon={PlayCircle}
                title={timeline.isLoading ? "正在恢复时间线" : "等待解题目标"}
                description="在下方输入解题目标。"
              />
            ) : (
              events.map((event) => <TimelineEvent key={event.event_id} event={event} />)
            )}

            {lastTurn?.final_response ? (
              <div className="mx-3 mt-3 rounded-lg border border-border bg-card p-3">
                <div className="mb-2 flex items-center gap-2 text-xs font-semibold">
                  <MessageSquare className="h-3.5 w-3.5 text-primary" />
                  模型结论
                </div>
                <pre className="whitespace-pre-wrap break-words font-sans text-sm leading-relaxed">
                  {lastTurn.final_response}
                </pre>
              </div>
            ) : null}

            {runs.length > 0 ? (
              <div className="flex flex-col gap-2 p-3">
                <div className="text-xs font-semibold text-muted-foreground">工具执行</div>
                {runs.slice(0, 8).map((run) => (
                  <ToolRunCard key={run.id} run={run} />
                ))}
              </div>
            ) : null}
          </div>
        </section>

        <section className="flex min-h-0 w-full shrink-0 flex-col border-t border-border xl:w-80 xl:border-t-0">
          <div className="flex min-h-9 shrink-0 items-center gap-2 border-b border-border px-3 py-1.5">
            <span className="min-w-0 flex-1 truncate text-sm font-semibold">解题控制</span>
            <StatusPill tone={taskId ? "primary" : "neutral"}>{taskId ?? "未开始解题"}</StatusPill>
          </div>
          <div className="thin-scrollbar flex min-h-0 flex-1 flex-col gap-3 overflow-auto p-3">
            {pendingApprovals.length > 0 ? (
              <div className="flex flex-col gap-2">
                <div className="text-xs font-semibold text-muted-foreground">待确认</div>
                {pendingApprovals.map((approval) => (
                  <ApprovalCard key={approval.id} approval={approval} />
                ))}
              </div>
            ) : (
              <div className="rounded-lg border border-border bg-card p-3 text-xs text-muted-foreground">
                暂无待确认命令。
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
                停止解题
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
                恢复解题
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={taskId === null || wrapUp.isPending}
                onClick={() => wrapUp.mutate()}
              >
                <CheckSquare2 className="h-3.5 w-3.5" />
                汇总 Flag
              </Button>
            </div>
            {recover.error ? <ErrorText message={recover.error.message} /> : null}
            {wrapUp.error ? <ErrorText message={wrapUp.error.message} /> : null}

            <form
              onSubmit={(event) => {
                event.preventDefault();
                saveFlag.mutate();
              }}
              className="rounded-lg border border-border bg-background p-3"
            >
              <label htmlFor="flag-evidence" className="flex items-center gap-2 text-xs font-semibold">
                <Flag className="h-3.5 w-3.5 text-primary" />
                确认 Flag 证据
              </label>
              <input
                id="flag-evidence"
                value={flagDraft}
                onChange={(event) => {
                  setFlagDraft(event.target.value);
                  setFlagEvidenceId(null);
                }}
                placeholder="粘贴已确认的 Flag"
                maxLength={512}
                className="mt-2 h-9 w-full rounded-md border border-input bg-card px-3 font-mono text-xs outline-none focus:border-ring"
              />
              <Button
                type="submit"
                size="sm"
                className="mt-2 w-full"
                disabled={taskId === null || flagDraft.trim().length === 0 || saveFlag.isPending}
              >
                {saveFlag.isPending ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <CheckCircle2 className="h-3.5 w-3.5" />
                )}
                保存证据
              </Button>
              {flagEvidenceId ? (
                <p className="mt-2 break-all text-xs text-primary">已保存证据 {flagEvidenceId}</p>
              ) : null}
              {saveFlag.error ? <ErrorText message={saveFlag.error.message} /> : null}
            </form>
          </div>
        </section>
      </div>

      <form onSubmit={onSend} className="shrink-0 border-t border-border bg-card p-2">
        <div
          className={cn(
            "rounded-lg border bg-background transition-colors focus-within:border-ring",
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
            placeholder="输入解题目标或需要验证的问题"
            className="thin-scrollbar min-h-20 w-full resize-none bg-transparent px-3 py-2 text-sm outline-none placeholder:text-muted-foreground"
            disabled={caseId === null}
          />
          <div className="flex items-center gap-2 border-t border-border px-2 py-1.5">
            <span className="hidden items-center gap-1 text-xs text-muted-foreground sm:flex">
              <MessageSquare className="h-3 w-3" />
              Ctrl+Enter 发送
            </span>
            <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">
              {caseId}
            </span>
            {turnError ? <ErrorText message={turnError} /> : null}
            <Button type="submit" size="sm" disabled={sendTurn.isPending || draft.trim().length === 0}>
              {sendTurn.isPending ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <ArrowUp className="h-3.5 w-3.5" />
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
  return <span className="truncate text-xs text-destructive">{message}</span>;
}

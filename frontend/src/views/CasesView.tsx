import { FormEvent, useMemo, useState } from "react";
import { Boxes, CheckSquare2, FolderOpen, Loader2, Plus, Smartphone } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
import { createCase, createTask, listCases } from "@/lib/api";
import { formatTime, humanStatus } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useWorkspaceStore } from "@/stores/workspace";

export function CasesView(): JSX.Element {
  const queryClient = useQueryClient();
  const selectedCaseId = useWorkspaceStore((state) => state.selectedCaseId);
  const selectCase = useWorkspaceStore((state) => state.selectCase);
  const setActiveTask = useWorkspaceStore((state) => state.setActiveTask);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);
  const activeTaskByCase = useWorkspaceStore((state) => state.activeTaskByCase);
  const [caseName, setCaseName] = useState("");
  const [caseScope, setCaseScope] = useState("CTF 本地授权样本，仅用于隔离环境分析");
  const [goal, setGoal] = useState("");

  const cases = useQuery({ queryKey: ["cases"], queryFn: listCases });
  const selectedCase = useMemo(
    () => cases.data?.cases.find((item) => item.id === selectedCaseId) ?? null,
    [cases.data?.cases, selectedCaseId],
  );

  const createCaseMutation = useMutation({
    mutationFn: () => createCase({ name: caseName.trim(), scope: caseScope.trim() }),
    onSuccess: (record) => {
      selectCase(record.id);
      setCaseName("");
      void queryClient.invalidateQueries({ queryKey: ["cases"] });
    },
  });
  const createTaskMutation = useMutation({
    mutationFn: () => {
      if (selectedCaseId === null) {
        throw new Error("请先选择案件");
      }
      return createTask(selectedCaseId, { goal: goal.trim() });
    },
    onSuccess: (record) => {
      setActiveTask(record.case_id, record.id);
      setGoal("");
      setActiveView("chat");
    },
  });

  const onCreateCase = (event: FormEvent<HTMLFormElement>): void => {
    event.preventDefault();
    if (caseName.trim().length > 0 && caseScope.trim().length > 0) {
      createCaseMutation.mutate();
    }
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-background">
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-3">
        <Boxes className="h-4 w-4 text-primary" />
        <span className="text-sm font-semibold">案件与任务</span>
        <StatusPill tone={cases.isError ? "danger" : "neutral"}>
          {cases.isLoading ? "读取中" : `${cases.data?.cases.length ?? 0} 个案件`}
        </StatusPill>
      </div>

      <div className="grid min-h-0 flex-1 grid-cols-1 overflow-hidden lg:grid-cols-[360px_minmax(0,1fr)]">
        <section className="thin-scrollbar min-h-0 overflow-auto border-b border-border p-3 lg:border-b-0 lg:border-r">
          <form onSubmit={onCreateCase} className="flex flex-col gap-2 rounded-lg border border-border bg-card p-3">
            <div className="text-sm font-semibold">新建授权案件</div>
            <label className="flex flex-col gap-1 text-xs text-muted-foreground">
              名称
              <input
                value={caseName}
                onChange={(event) => setCaseName(event.target.value)}
                className="h-8 rounded-md border border-input bg-background px-2 text-sm text-foreground outline-none focus:ring-2 focus:ring-ring/40"
                placeholder="例如：CTF Mobile 01"
                maxLength={120}
              />
            </label>
            <label className="flex flex-col gap-1 text-xs text-muted-foreground">
              授权范围
              <textarea
                value={caseScope}
                onChange={(event) => setCaseScope(event.target.value)}
                className="min-h-20 resize-none rounded-md border border-input bg-background px-2 py-1.5 text-sm text-foreground outline-none focus:ring-2 focus:ring-ring/40"
                maxLength={4000}
              />
            </label>
            <Button
              type="submit"
              size="sm"
              disabled={createCaseMutation.isPending || caseName.trim().length === 0}
            >
              {createCaseMutation.isPending ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Plus className="h-3.5 w-3.5" />
              )}
              创建案件
            </Button>
            {createCaseMutation.error ? (
              <ErrorText message={createCaseMutation.error.message} />
            ) : null}
          </form>

          <div className="mt-3 flex flex-col gap-2">
            {cases.isError ? (
              <ErrorText message={cases.error.message} />
            ) : cases.data?.cases.length ? (
              cases.data.cases.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => selectCase(item.id)}
                  className={cn(
                    "rounded-lg border p-3 text-left transition-colors",
                    item.id === selectedCaseId
                      ? "border-primary/60 bg-primary/10"
                      : "border-border bg-card hover:bg-accent",
                  )}
                >
                  <div className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate text-sm font-medium">{item.name}</span>
                    <StatusPill tone="primary">{humanStatus(item.status)}</StatusPill>
                  </div>
                  <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">{item.scope}</p>
                  <div className="mt-2 flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                    <span className="truncate font-mono">{item.id}</span>
                    <span>{formatTime(item.updated_at)}</span>
                  </div>
                </button>
              ))
            ) : (
              <EmptyState
                icon={FolderOpen}
                title={cases.isLoading ? "读取案件" : "尚无案件"}
                description="创建本地授权案件后，Agent turn、工具调用和证据会按 case 隔离。"
              />
            )}
          </div>
        </section>

        <section className="thin-scrollbar min-h-0 overflow-auto p-3">
          {selectedCase ? (
            <div className="flex flex-col gap-3">
              <div className="rounded-lg border border-border bg-card p-3">
                <div className="flex flex-wrap items-center gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-base font-semibold">{selectedCase.name}</div>
                    <div className="mt-1 truncate font-mono text-xs text-muted-foreground">
                      {selectedCase.id}
                    </div>
                  </div>
                  <StatusPill tone="primary">{humanStatus(selectedCase.status)}</StatusPill>
                </div>
                <dl className="mt-3 grid grid-cols-1 gap-2 text-xs md:grid-cols-3">
                  <Info label="Created" value={formatTime(selectedCase.created_at)} />
                  <Info label="Updated" value={formatTime(selectedCase.updated_at)} />
                  <Info label="Schema" value={selectedCase.schema_version} />
                </dl>
                <p className="mt-3 whitespace-pre-wrap text-xs leading-relaxed text-muted-foreground">
                  {selectedCase.scope}
                </p>
              </div>

              <form
                onSubmit={(event) => {
                  event.preventDefault();
                  if (goal.trim().length > 0) {
                    createTaskMutation.mutate();
                  }
                }}
                className="flex flex-col gap-2 rounded-lg border border-border bg-card p-3"
              >
                <div className="text-sm font-semibold">创建分析任务</div>
                <textarea
                  value={goal}
                  onChange={(event) => setGoal(event.target.value)}
                  className="min-h-24 resize-none rounded-md border border-input bg-background px-2 py-1.5 text-sm text-foreground outline-none focus:ring-2 focus:ring-ring/40"
                  placeholder="例如：识别登录校验、定位敏感字符串、验证是否存在硬编码密钥。"
                  maxLength={4000}
                />
                <div className="flex items-center gap-2">
                  <Button type="submit" size="sm" disabled={createTaskMutation.isPending || goal.trim().length === 0}>
                    {createTaskMutation.isPending ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <CheckSquare2 className="h-3.5 w-3.5" />
                    )}
                    创建并打开会话
                  </Button>
                  {activeTaskByCase[selectedCase.id] ? (
                    <span className="truncate font-mono text-[11px] text-muted-foreground">
                      active task {activeTaskByCase[selectedCase.id]}
                    </span>
                  ) : null}
                </div>
                {createTaskMutation.error ? (
                  <ErrorText message={createTaskMutation.error.message} />
                ) : null}
              </form>

              <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                <Capability icon={Smartphone} title="APK 导入" value="等待文件 ingest handler" />
                <Capability icon={FolderOpen} title="Artifact" value="内容寻址本地存储" />
                <Capability icon={CheckSquare2} title="审计" value="哈希链可 verify/export" />
              </div>
            </div>
          ) : (
            <EmptyState
              icon={FolderOpen}
              title="未选择案件"
              description="从左侧选择案件，或在左侧创建新的本地授权案件。"
            />
          )}
        </section>
      </div>
    </div>
  );
}

function Info({ label, value }: { label: string; value: string }): JSX.Element {
  return (
    <div className="min-w-0 rounded-md border border-border bg-background/45 p-2">
      <dt className="text-[11px] text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 truncate font-mono text-[11px]">{value}</dd>
    </div>
  );
}

function Capability({
  icon: Icon,
  title,
  value,
}: {
  icon: typeof Smartphone;
  title: string;
  value: string;
}): JSX.Element {
  return (
    <div className="rounded-lg border border-border bg-card p-3">
      <Icon className="h-4 w-4 text-primary" />
      <div className="mt-2 text-xs font-medium">{title}</div>
      <div className="mt-1 text-[11px] text-muted-foreground">{value}</div>
    </div>
  );
}

function ErrorText({ message }: { message: string }): JSX.Element {
  return <p className="text-xs text-destructive">{message}</p>;
}

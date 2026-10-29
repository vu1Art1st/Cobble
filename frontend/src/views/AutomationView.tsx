import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Bot, Globe2, ShieldCheck, TerminalSquare } from "lucide-react";

import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
import { invokeTool } from "@/lib/api";
import { cn } from "@/lib/utils";
import { useWorkspaceStore } from "@/stores/workspace";
import type { ToolCallInvokeRequest, ToolCallResult, ToolName } from "@/types/domain";

type Capability = "shell" | "web" | "subagent";

const tabs: Array<{ id: Capability; label: string; icon: typeof TerminalSquare }> = [
  { id: "shell", label: "Shell", icon: TerminalSquare },
  { id: "web", label: "Web", icon: Globe2 },
  { id: "subagent", label: "SubAgent", icon: Bot },
];

function request(
  capability: Capability,
  caseId: string,
  value: string,
): ToolCallInvokeRequest {
  const base = {
    case_id: caseId,
    idempotency_key: crypto.randomUUID(),
  };
  if (capability === "shell") {
    return {
      ...base,
      tool: "shell" as ToolName,
      action: "run",
      arguments: { command: value },
      timeout_ms: 30_000,
    };
  }
  if (capability === "web") {
    return {
      ...base,
      tool: "web" as ToolName,
      action: "fetch",
      arguments: { url: value, method: "GET" },
      timeout_ms: 30_000,
    };
  }
  return {
    ...base,
    tool: "subagent" as ToolName,
    action: "spawn",
    arguments: { goal: value },
    timeout_ms: 15_000,
  };
}

export function AutomationView(): JSX.Element {
  const selectedCaseId = useWorkspaceStore((state) => state.selectedCaseId);
  const queryClient = useQueryClient();
  const [capability, setCapability] = useState<Capability>("shell");
  const [value, setValue] = useState("");
  const mutation = useMutation({
    mutationFn: (input: ToolCallInvokeRequest) => invokeTool(input),
    onSuccess: () => {
      if (selectedCaseId !== null) {
        void queryClient.invalidateQueries({ queryKey: ["approvals", selectedCaseId] });
        void queryClient.invalidateQueries({ queryKey: ["tool-runs", selectedCaseId] });
        void queryClient.invalidateQueries({ queryKey: ["cases"] });
      }
    },
  });

  if (selectedCaseId === null) {
    return (
      <EmptyState
        icon={ShieldCheck}
        title="先选择案件"
        description="原生能力只允许在已授权的 Case 工作区内执行。"
      />
    );
  }

  const submit = (): void => {
    if (value.trim().length > 0) {
      mutation.mutate(request(capability, selectedCaseId, value.trim()));
    }
  };
  const placeholder =
    capability === "shell"
      ? "例如：file ./attachments/sample.bin"
      : capability === "web"
        ? "例如：http://127.0.0.1:8080/"
        : "例如：分析附件字符串并汇总可能的校验路径";

  return (
    <div className="thin-scrollbar min-h-0 flex-1 overflow-auto bg-background p-3">
      <div className="mx-auto flex w-full max-w-4xl flex-col gap-3">
        <header className="flex flex-wrap items-center gap-2 border-b border-border pb-3">
          <ShieldCheck className="h-4 w-4 text-primary" />
          <div className="min-w-0 flex-1">
            <h2 className="text-sm font-semibold">受控执行</h2>
            <p className="text-xs text-muted-foreground">所有动作进入审批、Case 边界、Artifact 和审计。</p>
          </div>
          <StatusPill tone="warning">Full profile</StatusPill>
        </header>

        <div className="flex flex-wrap gap-1">
          {tabs.map((tab) => {
            const Icon = tab.icon;
            return (
              <Button
                key={tab.id}
                size="sm"
                variant={capability === tab.id ? "secondary" : "ghost"}
                onClick={() => {
                  setCapability(tab.id);
                  setValue("");
                  mutation.reset();
                }}
                className={cn(capability === tab.id && "text-foreground")}
              >
                <Icon className="h-3.5 w-3.5" />
                {tab.label}
              </Button>
            );
          })}
        </div>

        <section className="rounded-lg border border-border bg-card p-3">
          <label className="text-xs text-muted-foreground" htmlFor="automation-input">
            {capability === "shell" ? "命令" : capability === "web" ? "URL" : "子任务目标"}
          </label>
          <textarea
            id="automation-input"
            value={value}
            onChange={(event) => setValue(event.target.value)}
            placeholder={placeholder}
            spellCheck={false}
            className="mt-1 min-h-32 w-full resize-y rounded-md border border-input bg-background px-2 py-2 font-mono text-xs text-foreground outline-none focus:ring-2 focus:ring-ring/40"
          />
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <Button
              onClick={submit}
              disabled={mutation.isPending || value.trim().length === 0}
            >
              {mutation.isPending ? "提交中" : "提交执行"}
            </Button>
            <span className="text-xs text-muted-foreground">
              {capability === "shell"
                ? "R3 审批，独占 process lane"
                : capability === "web"
                  ? "R2 审批，默认仅允许私网"
                  : "R2 审批，受并发配额限制"}
            </span>
          </div>
        </section>

        {mutation.isError ? (
          <section className="rounded-lg border border-destructive/50 bg-destructive/5 p-3 text-xs text-destructive">
            {mutation.error instanceof Error ? mutation.error.message : "执行请求失败"}
          </section>
        ) : null}
        {mutation.data ? <ResultPanel result={mutation.data} /> : null}
      </div>
    </div>
  );
}

function ResultPanel({ result }: { result: ToolCallResult }): JSX.Element {
  const tone = result.status === "awaiting_approval" ? "warning" : result.ok ? "success" : "danger";
  return (
    <section className="rounded-lg border border-border bg-card">
      <header className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2">
        <StatusPill tone={tone}>{result.status}</StatusPill>
        <div className="min-w-0 flex-1 truncate text-sm font-semibold">{result.summary}</div>
        <span className="font-mono text-[11px] text-muted-foreground">{result.run_id}</span>
      </header>
      {result.approval_id ? (
        <p className="border-b border-border px-3 py-2 text-xs text-warning">
          已创建审批 {result.approval_id}，批准或拒绝后可从运行详情继续。
        </p>
      ) : null}
      <div className="grid gap-3 p-3 lg:grid-cols-2">
        <div>
          <div className="text-xs font-medium text-muted-foreground">Facts</div>
          <pre className="mt-1 max-h-64 overflow-auto whitespace-pre-wrap break-all rounded-md bg-background p-2 text-[11px]">
            {JSON.stringify(result.facts, null, 2)}
          </pre>
        </div>
        <div>
          <div className="text-xs font-medium text-muted-foreground">Preview</div>
          <pre className="mt-1 max-h-64 overflow-auto whitespace-pre-wrap break-all rounded-md bg-background p-2 text-[11px]">
            {result.preview.join("\n")}
          </pre>
        </div>
      </div>
      {result.artifacts.length > 0 ? (
        <footer className="border-t border-border px-3 py-2 text-xs text-muted-foreground">
          已保存 {result.artifacts.length} 个 Artifact，原始输出可按 Case 回放。
        </footer>
      ) : null}
    </section>
  );
}

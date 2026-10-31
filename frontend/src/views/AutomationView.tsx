import { useState } from "react";
import * as Tabs from "@radix-ui/react-tabs";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Bot, Globe2, Play, ShieldCheck, TerminalSquare } from "lucide-react";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
import { invokeTool } from "@/lib/api";
import { humanStatus } from "@/lib/format";
import { useWorkspaceStore } from "@/stores/workspace";
import type { ToolCallInvokeRequest, ToolCallResult, ToolName } from "@/types/domain";
type Capability = "shell" | "web" | "subagent";
const tabs = [{ id: "shell", label: "终端命令", icon: TerminalSquare }, { id: "web", label: "网络请求", icon: Globe2 }, { id: "subagent", label: "分析任务", icon: Bot }] satisfies Array<{ id: Capability; label: string; icon: typeof Bot }>;
function request(capability: Capability, caseId: string, value: string): ToolCallInvokeRequest {
  const base = { case_id: caseId, idempotency_key: crypto.randomUUID() };
  if (capability === "shell") return { ...base, tool: "shell" as ToolName, action: "run", arguments: { command: value }, timeout_ms: 30_000 };
  if (capability === "web") return { ...base, tool: "web" as ToolName, action: "fetch", arguments: { url: value, method: "GET" }, timeout_ms: 30_000 };
  return { ...base, tool: "subagent" as ToolName, action: "spawn", arguments: { goal: value }, timeout_ms: 15_000 };
}
export function AutomationView(): JSX.Element {
  const selectedCaseId = useWorkspaceStore((state) => state.selectedCaseId);
  const queryClient = useQueryClient();
  const [value, setValue] = useState("");
  const mutation = useMutation({ mutationFn: (input: ToolCallInvokeRequest) => invokeTool(input), onSuccess: () => { if (selectedCaseId !== null) { void queryClient.invalidateQueries({ queryKey: ["approvals", selectedCaseId] }); void queryClient.invalidateQueries({ queryKey: ["tool-runs", selectedCaseId] }); void queryClient.invalidateQueries({ queryKey: ["cases"] }); } } });
  if (selectedCaseId === null) return <EmptyState icon={ShieldCheck} title="选择题目后执行" />;
  return <div className="thin-scrollbar min-h-0 flex-1 overflow-auto"><div className="mx-auto max-w-5xl p-6 max-md:p-4"><header className="flex items-center gap-3 border-b border-border pb-5"><ShieldCheck className="h-5 w-5 text-primary" /><h1 className="text-xl font-bold">受控执行</h1></header><Tabs.Root defaultValue="shell" onValueChange={() => { setValue(""); mutation.reset(); }}><Tabs.List className="mt-6 flex gap-1 border-b border-border" aria-label="执行类型">{tabs.map((tab) => { const Icon = tab.icon; return <Tabs.Trigger key={tab.id} value={tab.id} className="flex h-10 items-center gap-2 border-b-2 border-transparent px-4 text-sm text-muted-foreground data-[state=active]:border-primary data-[state=active]:font-semibold data-[state=active]:text-primary"><Icon className="h-4 w-4" />{tab.label}</Tabs.Trigger>; })}</Tabs.List>{tabs.map((tab) => <Tabs.Content key={tab.id} value={tab.id} className="pt-5"><label htmlFor={`automation-${tab.id}`} className="text-sm font-semibold">{tab.id === "shell" ? "命令" : tab.id === "web" ? "请求地址" : "任务目标"}</label><textarea id={`automation-${tab.id}`} value={value} onChange={(event) => setValue(event.target.value)} placeholder={tab.id === "shell" ? "输入要执行的命令" : tab.id === "web" ? "输入请求地址" : "输入分析任务目标"} spellCheck={false} className="mt-3 min-h-40 w-full resize-y rounded-md border border-input bg-card p-4 font-mono text-sm outline-none focus:border-ring" /><div className="mt-4 flex items-center justify-between gap-4"><StatusPill tone="warning">{tab.id === "shell" ? "高风险" : "需要确认"}</StatusPill><Button onClick={() => { if (value.trim()) mutation.mutate(request(tab.id, selectedCaseId, value.trim())); }} disabled={mutation.isPending || !value.trim()}><Play className="h-4 w-4" />提交执行</Button></div></Tabs.Content>)}</Tabs.Root>{mutation.isError ? <p role="alert" className="mt-4 border-l-2 border-destructive pl-3 text-xs text-destructive">{mutation.error instanceof Error ? mutation.error.message : "执行请求失败"}</p> : null}{mutation.data ? <ResultPanel result={mutation.data} /> : null}</div></div>;
}
function ResultPanel({ result }: { result: ToolCallResult }): JSX.Element {
  return <section className="mt-6 rounded-lg border border-border bg-card"><header className="flex items-center gap-3 border-b border-border p-4"><StatusPill tone={result.status === "awaiting_approval" ? "warning" : result.ok ? "success" : "danger"}>{humanStatus(result.status)}</StatusPill><div className="min-w-0 flex-1 truncate text-sm font-semibold">{result.summary}</div></header><div className="grid gap-4 p-4 lg:grid-cols-2"><div><div className="text-xs font-medium text-muted-foreground">工具结果</div><pre className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-all rounded-md bg-background p-3 text-xs">{JSON.stringify(result.facts, null, 2)}</pre></div><div><div className="text-xs font-medium text-muted-foreground">输出预览</div><pre className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-all rounded-md bg-background p-3 text-xs">{result.preview.join("\n")}</pre></div></div></section>;
}
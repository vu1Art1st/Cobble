import { FormEvent, useMemo, useState } from "react";
import { ArrowUpRight, Boxes, Check, FilePlus2, FolderOpen, Loader2, Plus, ShieldCheck } from "lucide-react";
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
  const setDraftGoal = useWorkspaceStore((state) => state.setDraftGoal);
  const activeTaskByCase = useWorkspaceStore((state) => state.activeTaskByCase);
  const [creating, setCreating] = useState(false);
  const [caseName, setCaseName] = useState("");
  const [challengeFormat, setCaseScope] = useState("flag{...}");
  const [goal, setGoal] = useState("");
  const cases = useQuery({ queryKey: ["cases"], queryFn: listCases });
  const selectedCase = useMemo(() => cases.data?.cases.find((item) => item.id === selectedCaseId) ?? null, [cases.data?.cases, selectedCaseId]);
  const createCaseMutation = useMutation({ mutationFn: () => createCase({ name: caseName.trim(), scope: challengeFormat.trim() }), onSuccess: (record) => { selectCase(record.id); setCaseName(""); setCreating(false); void queryClient.invalidateQueries({ queryKey: ["cases"] }); } });
  const createTaskMutation = useMutation({ mutationFn: () => { if (selectedCaseId === null) throw new Error("请先选择题目"); return createTask(selectedCaseId, { goal: goal.trim() }); }, onSuccess: (record) => { setDraftGoal(goal.trim()); setActiveTask(record.case_id, record.id); setGoal(""); setActiveView("chat"); } });
  const onCreateCase = (event: FormEvent<HTMLFormElement>): void => { event.preventDefault(); if (caseName.trim() && challengeFormat.trim()) createCaseMutation.mutate(); };

  return <div className="thin-scrollbar min-h-0 flex-1 overflow-auto"><div className="mx-auto max-w-[1400px] p-6 max-md:p-4">
    <header className="flex items-end justify-between gap-4 border-b border-border pb-5"><div><div className="mb-2 flex items-center gap-2 text-xs font-medium text-primary"><ShieldCheck className="h-4 w-4" />CTF 题目工作区</div><h1 className="text-xl font-bold">题目管理</h1></div><Button onClick={() => setCreating(!creating)}><Plus className="h-4 w-4" />新建题目</Button></header>
    {creating ? <form onSubmit={onCreateCase} className="mt-5 grid gap-4 border-b border-border pb-5 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]"><label className="text-xs font-medium">题目名称<input autoFocus value={caseName} onChange={(event) => setCaseName(event.target.value)} className="mt-2 h-10 w-full rounded-md border border-input bg-card px-3 text-sm outline-none focus:border-ring" placeholder="输入题目名称" maxLength={120} /></label><label className="text-xs font-medium">Flag 格式<input value={challengeFormat} onChange={(event) => setCaseScope(event.target.value)} className="mt-2 h-10 w-full rounded-md border border-input bg-card px-3 text-sm outline-none focus:border-ring" maxLength={4000} /></label><Button type="submit" className="self-end" disabled={createCaseMutation.isPending || !caseName.trim()}>{createCaseMutation.isPending ? <Loader2 className="h-4 w-4 animate-spin" /> : <Check className="h-4 w-4" />}创建</Button>{createCaseMutation.error ? <p className="text-xs text-destructive md:col-span-3">{createCaseMutation.error.message}</p> : null}</form> : null}
    <div className="mt-6 grid gap-6 lg:grid-cols-[minmax(300px,0.8fr)_minmax(0,1.2fr)]">
      <section><div className="mb-3 flex items-center gap-2"><Boxes className="h-4 w-4 text-primary" /><h2 className="text-sm font-semibold">题目列表</h2><span className="text-xs text-muted-foreground">{cases.data?.cases.length ?? 0}</span></div><div className="overflow-hidden rounded-lg border border-border bg-card">{cases.isError ? <p className="p-4 text-xs text-destructive">{cases.error.message}</p> : cases.data?.cases.length ? cases.data.cases.map((item) => <button key={item.id} type="button" onClick={() => selectCase(item.id)} className={cn("flex w-full items-center gap-3 border-b border-border p-4 text-left last:border-0 hover:bg-accent/50", item.id === selectedCaseId && "bg-accent")}><span className={cn("grid h-9 w-9 shrink-0 place-items-center rounded-md", item.id === selectedCaseId ? "bg-highlight text-highlight-foreground" : "bg-secondary text-muted-foreground")}><FolderOpen className="h-4 w-4" /></span><span className="min-w-0 flex-1"><span className="block truncate text-sm font-semibold">{item.name}</span><span className="mt-1 block text-xs text-muted-foreground">{formatTime(item.updated_at)}</span></span><StatusPill tone={item.status === "completed" ? "success" : item.status === "archived" ? "neutral" : item.id === selectedCaseId ? "primary" : "neutral"}>{humanStatus(item.status)}</StatusPill></button>) : <EmptyState icon={FolderOpen} title={cases.isLoading ? "正在读取题目" : "暂无题目"} />}</div></section>
      <section>{selectedCase ? <div><div className="flex items-start gap-3"><div className="min-w-0 flex-1"><h2 className="truncate text-base font-semibold">{selectedCase.name}</h2><p className="mt-2 text-xs text-muted-foreground">{selectedCase.scope}</p></div>{activeTaskByCase[selectedCase.id] ? <Button variant="outline" size="sm" onClick={() => setActiveView("chat")}>继续解题<ArrowUpRight className="h-3.5 w-3.5" /></Button> : null}</div><dl className="mt-5 grid grid-cols-2 gap-4 border-y border-border py-4 text-xs"><div><dt className="text-muted-foreground">创建时间</dt><dd className="mt-1">{formatTime(selectedCase.created_at)}</dd></div><div><dt className="text-muted-foreground">最近更新</dt><dd className="mt-1">{formatTime(selectedCase.updated_at)}</dd></div></dl><form onSubmit={(event) => { event.preventDefault(); if (goal.trim()) createTaskMutation.mutate(); }} className="mt-6"><label htmlFor="task-goal" className="text-sm font-semibold">解题目标</label><textarea id="task-goal" value={goal} onChange={(event) => setGoal(event.target.value)} className="mt-3 min-h-36 w-full resize-none rounded-md border border-input bg-card p-4 text-sm leading-relaxed outline-none focus:border-ring" placeholder="描述需要验证的问题或解题目标" maxLength={4000} /><div className="mt-3 flex justify-end"><Button type="submit" disabled={createTaskMutation.isPending || !goal.trim()}>{createTaskMutation.isPending ? <Loader2 className="h-4 w-4 animate-spin" /> : <FilePlus2 className="h-4 w-4" />}开始解题</Button></div>{createTaskMutation.error ? <p className="mt-2 text-xs text-destructive">{createTaskMutation.error.message}</p> : null}</form></div> : <div className="grid min-h-80 place-items-center rounded-lg border border-dashed border-input"><EmptyState icon={FolderOpen} title="选择一个题目" action={<Button variant="outline" onClick={() => setCreating(true)}><Plus className="h-4 w-4" />新建题目</Button>} /></div>}</section>
    </div>
  </div></div>;
}

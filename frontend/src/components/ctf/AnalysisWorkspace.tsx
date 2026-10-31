import { ArrowRight, Binary, FileSearch, Network } from "lucide-react";
import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
import { createTask } from "@/lib/api";
import { useWorkspaceStore } from "@/stores/workspace";
export type AnalysisKind = "reverse" | "network";
const config = {
  reverse: { title: "逆向分析", icon: Binary, label: "二进制与字节码", goal: "分析题目二进制附件，定位校验逻辑、关键函数、加密算法和可能的 Flag。", tools: [["附件识别", "file / strings / xxd"], ["ELF 与 PE", "readelf / objdump / rabin2"], ["反汇编", "radare2 / Ghidra"], ["字节码与固件", "uncompyle6 / binwalk"]] },
  network: { title: "流量分析", icon: Network, label: "PCAP 与协议", goal: "分析题目 PCAP 流量，提取会话、协议字段、传输附件和可能的 Flag。", tools: [["流量统计", "capinfos"], ["协议与流", "tshark"], ["数据包解析", "scapy"], ["附件提取", "binwalk / exiftool"]] },
};
export function AnalysisWorkspace({ kind }: { kind: AnalysisKind }): JSX.Element {
  const [goal, setGoal] = useState(config[kind].goal);
  const caseId = useWorkspaceStore((state) => state.selectedCaseId);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);
  const setActiveTask = useWorkspaceStore((state) => state.setActiveTask);
  const setDraftGoal = useWorkspaceStore((state) => state.setDraftGoal);
  const queryClient = useQueryClient();
  const create = useMutation({ mutationFn: () => createTask(caseId ?? "", { goal: goal.trim() }), onSuccess: (task) => { setDraftGoal(goal.trim()); setActiveTask(task.case_id, task.id); setActiveView("chat"); void queryClient.invalidateQueries({ queryKey: ["timeline", task.id] }); } });
  const current = config[kind];
  const Icon = current.icon;
  if (caseId === null) return <EmptyState icon={Icon} title={`选择题后开始${current.title}`} action={<Button onClick={() => setActiveView("cases")}>选择题<ArrowRight className="h-4 w-4" /></Button>} />;
  return <div className="thin-scrollbar min-h-0 flex-1 overflow-auto"><div className="mx-auto max-w-5xl p-6 max-md:p-4"><header className="flex items-center gap-3 border-b border-border pb-5"><Icon className="h-5 w-5 text-primary" /><h1 className="text-xl font-bold">{current.title}</h1><StatusPill tone="primary">{current.label}</StatusPill></header><section className="mt-6"><label htmlFor={`${kind}-goal`} className="text-sm font-semibold">解题方向</label><textarea id={`${kind}-goal`} value={goal} onChange={(event) => setGoal(event.target.value)} className="mt-3 min-h-36 w-full resize-none rounded-md border border-input bg-card p-4 text-sm leading-relaxed outline-none focus:border-ring" /><div className="mt-3 flex items-center justify-end gap-3">{create.error ? <span className="text-xs text-destructive">{create.error.message}</span> : null}<Button onClick={() => create.mutate()} disabled={create.isPending || !goal.trim()}>开始解题<ArrowRight className="h-4 w-4" /></Button></div></section><section className="mt-8"><h2 className="text-sm font-semibold">Cobble 工具链</h2><div className="mt-3 overflow-hidden rounded-lg border border-border bg-card">{current.tools.map(([label, tools]) => <div key={label} className="flex items-center gap-4 border-b border-border px-4 py-3 text-sm last:border-0"><span className="w-28 shrink-0">{label}</span><span className="font-mono text-xs text-muted-foreground">{tools}</span></div>)}</div></section><button className="mt-5 flex items-center gap-2 text-xs text-primary" onClick={() => setActiveView("evidence")}><FileSearch className="h-3.5 w-3.5" />检索题目证据</button></div></div>;
}
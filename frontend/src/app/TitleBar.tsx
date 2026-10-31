import * as DropdownMenu from "@radix-ui/react-dropdown-menu";
import { ChevronDown, CircleStop, Command, FilePlus2, MoreHorizontal, PanelRight, Play, RefreshCcw, Save, Sun } from "lucide-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { IconButton } from "@/components/ui/IconButton";
import { cancelHarness, createTaskCheckpoint, restartHarness, startHarness } from "@/lib/api";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Case, HarnessStatus } from "@/types/domain";
interface TitleBarProps { activeCase: Case | null; activeTaskId: string | null; harness: HarnessStatus | undefined; harnessLoading: boolean; onOpenInspector: () => void; }
export function TitleBar({ activeCase, activeTaskId, harness, harnessLoading, onOpenInspector }: TitleBarProps): JSX.Element {
  const queryClient = useQueryClient();
  const theme = useWorkspaceStore((state) => state.theme);
  const toggleTheme = useWorkspaceStore((state) => state.toggleTheme);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);
  const mutationOptions = { onSuccess: () => queryClient.invalidateQueries({ queryKey: ["harness"] }) };
  const start = useMutation({ mutationFn: startHarness, ...mutationOptions });
  const cancel = useMutation({ mutationFn: cancelHarness, ...mutationOptions });
  const restart = useMutation({ mutationFn: restartHarness, ...mutationOptions });
  const checkpoint = useMutation({ mutationFn: createTaskCheckpoint, onSuccess: () => { if (activeTaskId !== null) { void queryClient.invalidateQueries({ queryKey: ["checkpoints", activeTaskId] }); void queryClient.invalidateQueries({ queryKey: ["timeline", activeTaskId] }); } } });
  const running = harness?.running === true;
  return <header className="flex h-16 shrink-0 items-center gap-4 border-b border-border bg-card px-6 max-md:px-3"><div className="min-w-0"><div className="text-xs text-muted-foreground">当前题目</div><button className="mt-0.5 flex max-w-[320px] items-center gap-1 text-sm font-semibold" onClick={() => setActiveView("cases")}><span className="truncate">{activeCase?.name ?? "选择题目"}</span><ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted-foreground" /></button></div><div className="ml-auto flex items-center gap-2 text-xs max-lg:hidden"><span className={`h-2 w-2 rounded-full ${running ? "bg-success" : "bg-muted-foreground"}`} /><span>{harnessLoading ? "读取引擎状态" : running ? "解题引擎运行中" : "解题引擎未启动"}</span></div><div className="flex items-center gap-1"><IconButton icon={FilePlus2} label="新建题目" onClick={() => setActiveView("cases")} /><IconButton icon={Save} label="保存检查点" disabled={activeTaskId === null || checkpoint.isPending} onClick={() => { if (activeTaskId !== null) checkpoint.mutate(activeTaskId); }} /><IconButton icon={Sun} label={theme === "dark" ? "切换浅色主题" : "切换深色主题"} onClick={toggleTheme} /><IconButton icon={PanelRight} label="解题详情" onClick={onOpenInspector} /><DropdownMenu.Root><DropdownMenu.Trigger asChild><span><IconButton icon={MoreHorizontal} label="运行控制" /></span></DropdownMenu.Trigger><DropdownMenu.Portal><DropdownMenu.Content align="end" sideOffset={8} className="z-50 min-w-44 rounded-md border border-border bg-popover p-1 text-popover-foreground shadow-lg"><MenuItem icon={Play} label="启动引擎" disabled={start.isPending || running} onSelect={() => start.mutate()} /><MenuItem icon={RefreshCcw} label="重启引擎" disabled={restart.isPending || !running} onSelect={() => restart.mutate()} /><MenuItem icon={CircleStop} label="停止运行" disabled={cancel.isPending || !running} onSelect={() => cancel.mutate()} /><DropdownMenu.Separator className="my-1 h-px bg-border" /><DropdownMenu.Item className="flex cursor-pointer items-center gap-2 rounded px-2 py-2 text-xs outline-none focus:bg-accent" onSelect={() => window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true }))}><Command className="h-4 w-4" />命令面板</DropdownMenu.Item></DropdownMenu.Content></DropdownMenu.Portal></DropdownMenu.Root></div></header>;
}
function MenuItem({ icon: Icon, label, disabled, onSelect }: { icon: typeof Play; label: string; disabled: boolean; onSelect: () => void }): JSX.Element {
  return <DropdownMenu.Item disabled={disabled} onSelect={onSelect} className="flex cursor-pointer items-center gap-2 rounded px-2 py-2 text-xs outline-none focus:bg-accent data-[disabled]:opacity-40"><Icon className="h-4 w-4" />{label}</DropdownMenu.Item>;
}
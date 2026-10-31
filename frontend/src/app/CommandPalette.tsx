import * as Dialog from "@radix-ui/react-dialog";
import { Boxes, FileSearch, MessageSquare, Moon, Search, Settings2, Sun } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { cn } from "@/lib/utils";
import { useWorkspaceStore, type ViewId } from "@/stores/workspace";

interface CommandPaletteProps { open: boolean; onOpenChange: (open: boolean) => void; }
export function CommandPalette({ open, onOpenChange }: CommandPaletteProps): JSX.Element {
  const activeView = useWorkspaceStore((state) => state.activeView);
  const theme = useWorkspaceStore((state) => state.theme);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);
  const toggleTheme = useWorkspaceStore((state) => state.toggleTheme);
  const [query, setQuery] = useState("");
  useEffect(() => { if (!open) setQuery(""); }, [open]);
  const commands = useMemo(() => [
    { id: "chat", label: "解题会话", icon: MessageSquare, run: () => setActiveView("chat" as ViewId) },
    { id: "cases", label: "题目管理", icon: Boxes, run: () => setActiveView("cases" as ViewId) },
    { id: "evidence", label: "Flag 证据", icon: FileSearch, run: () => setActiveView("evidence" as ViewId) },
    { id: "tools", label: "工具目录", icon: Settings2, run: () => setActiveView("tools" as ViewId) },
    { id: "theme", label: theme === "dark" ? "切换浅色主题" : "切换深色主题", icon: theme === "dark" ? Sun : Moon, run: toggleTheme },
  ], [setActiveView, theme, toggleTheme]);
  const filtered = commands.filter((command) => command.label.includes(query.trim()));
  return <Dialog.Root open={open} onOpenChange={onOpenChange}><Dialog.Portal><Dialog.Overlay className="fixed inset-0 z-50 bg-foreground/20 backdrop-blur-sm" /><Dialog.Content className="fixed left-1/2 top-[16vh] z-50 w-[calc(100%-32px)] max-w-lg -translate-x-1/2 overflow-hidden rounded-lg border border-border bg-popover shadow-xl"><Dialog.Title className="sr-only">命令面板</Dialog.Title><Dialog.Description className="sr-only">搜索并打开工作区视图</Dialog.Description><div className="flex h-12 items-center gap-3 border-b border-border px-4"><Search className="h-4 w-4 text-muted-foreground" /><input autoFocus value={query} onChange={(event) => setQuery(event.target.value)} className="min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground" placeholder="搜索功能" aria-label="搜索功能" /><kbd className="rounded border border-border px-1.5 py-0.5 text-xs text-muted-foreground">Esc</kbd></div><div className="p-2">{filtered.length ? filtered.map((command) => { const Icon = command.icon; return <button key={command.id} type="button" onClick={() => { command.run(); onOpenChange(false); }} className={cn("flex h-11 w-full items-center gap-3 rounded-md px-3 text-left text-sm hover:bg-accent", command.id === activeView ? "text-primary" : "text-foreground")}><Icon className="h-4 w-4" /><span>{command.label}</span>{command.id === activeView ? <span className="ml-auto text-xs text-muted-foreground">当前</span> : null}</button>; }) : <div className="px-4 py-8 text-center text-sm text-muted-foreground">没有匹配功能</div>}</div></Dialog.Content></Dialog.Portal></Dialog.Root>;
}
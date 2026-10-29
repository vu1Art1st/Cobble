import { useEffect, useMemo, useState } from "react";
import {
  Boxes,
  FileSearch,
  MessageSquare,
  Moon,
  Network,
  ScrollText,
  Search,
  Settings2,
  Smartphone,
  Sun,
} from "lucide-react";

import { StatusPill } from "@/components/ui/StatusPill";
import { cn } from "@/lib/utils";
import { useWorkspaceStore, type ViewId } from "@/stores/workspace";

interface CommandPaletteProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

interface CommandItem {
  id: string;
  label: string;
  description: string;
  icon: typeof MessageSquare;
  run: () => void;
}

export function CommandPalette({ open, onOpenChange }: CommandPaletteProps): JSX.Element | null {
  const activeView = useWorkspaceStore((state) => state.activeView);
  const theme = useWorkspaceStore((state) => state.theme);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);
  const toggleTheme = useWorkspaceStore((state) => state.toggleTheme);
  const [query, setQuery] = useState("");

  useEffect(() => {
    if (!open) {
      setQuery("");
      return undefined;
    }
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key === "Escape") {
        onOpenChange(false);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [onOpenChange, open]);

  const commands = useMemo<CommandItem[]>(
    () => [
      viewCommand("chat", "会话", "返回 Agent 会话、工具卡片和审批", MessageSquare, setActiveView),
      viewCommand("cases", "案件", "创建授权案件和分析任务", Boxes, setActiveView),
      viewCommand("evidence", "证据", "浏览 evidence reference 和 Artifact", FileSearch, setActiveView),
      viewCommand("device", "设备", "查看 DeviceLane 和运行时控制", Smartphone, setActiveView),
      viewCommand("network", "网络", "查看网络采集状态和隔离约束", Network, setActiveView),
      viewCommand("tools", "工具配置", "配置 tool/action、executor、超时和审批", Settings2, setActiveView),
      viewCommand("audit", "审计", "校验哈希链和导出审计包", ScrollText, setActiveView),
      {
        id: "theme",
        label: theme === "dark" ? "切换浅色主题" : "切换深色主题",
        description: "切换工作台主题",
        icon: theme === "dark" ? Sun : Moon,
        run: toggleTheme,
      },
    ],
    [setActiveView, theme, toggleTheme],
  );

  const filtered = commands.filter((command) => {
    const needle = query.trim().toLowerCase();
    return (
      needle.length === 0 ||
      command.label.toLowerCase().includes(needle) ||
      command.description.toLowerCase().includes(needle)
    );
  });

  if (!open) {
    return null;
  }

  return (
    <div className="fixed inset-0 z-50 flex items-start justify-center bg-background/70 p-4 pt-[12vh] backdrop-blur-sm">
      <button
        type="button"
        aria-label="关闭命令面板"
        className="absolute inset-0 cursor-default"
        onClick={() => onOpenChange(false)}
      />
      <section className="relative w-full max-w-xl overflow-hidden rounded-lg border border-border bg-popover text-popover-foreground shadow-2xl">
        <div className="flex items-center gap-2 border-b border-border px-3 py-2">
          <Search className="h-4 w-4 text-muted-foreground" />
          <input
            autoFocus
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            className="h-7 min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
            placeholder="搜索视图或命令"
          />
          <StatusPill tone="neutral">Ctrl+K</StatusPill>
        </div>
        <div className="thin-scrollbar max-h-80 overflow-auto p-1">
          {filtered.length > 0 ? (
            filtered.map((command) => {
              const Icon = command.icon;
              const active = command.id === activeView;
              return (
                <button
                  key={command.id}
                  type="button"
                  onClick={() => {
                    command.run();
                    onOpenChange(false);
                  }}
                  className={cn(
                    "flex w-full items-center gap-2 rounded-md px-2 py-2 text-left transition-colors",
                    active ? "bg-primary/10 text-primary" : "hover:bg-accent hover:text-accent-foreground",
                  )}
                >
                  <Icon className="h-4 w-4 shrink-0" />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-medium">{command.label}</span>
                    <span className="block truncate text-[11px] text-muted-foreground">
                      {command.description}
                    </span>
                  </span>
                  {active ? <StatusPill tone="primary">当前</StatusPill> : null}
                </button>
              );
            })
          ) : (
            <p className="px-2 py-6 text-center text-xs text-muted-foreground">没有匹配命令。</p>
          )}
        </div>
      </section>
    </div>
  );
}

function viewCommand(
  id: ViewId,
  label: string,
  description: string,
  icon: typeof MessageSquare,
  setActiveView: (view: ViewId) => void,
): CommandItem {
  return {
    id,
    label,
    description,
    icon,
    run: () => setActiveView(id),
  };
}

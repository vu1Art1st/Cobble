import {
  Boxes,
  FileSearch,
  MessageSquare,
  Network,
  ScrollText,
  Settings2,
  ShieldCheck,
  Smartphone,
} from "lucide-react";

import { cn } from "@/lib/utils";
import { useWorkspaceStore, type ViewId } from "@/stores/workspace";

const items: Array<{ id: ViewId; label: string; icon: typeof MessageSquare }> = [
  { id: "chat", label: "会话", icon: MessageSquare },
  { id: "cases", label: "案件", icon: Boxes },
  { id: "evidence", label: "证据", icon: FileSearch },
  { id: "device", label: "设备", icon: Smartphone },
  { id: "network", label: "网络", icon: Network },
  { id: "tools", label: "工具", icon: Settings2 },
  { id: "automation", label: "执行", icon: ShieldCheck },
  { id: "audit", label: "审计", icon: ScrollText },
];

export function LeftRail(): JSX.Element {
  const activeView = useWorkspaceStore((state) => state.activeView);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);

  return (
    <nav className="flex w-14 shrink-0 flex-col items-center gap-1 border-r border-border bg-card py-2 md:w-16">
      {items.map((item) => {
        const active = item.id === activeView;
        const Icon = item.icon;
        return (
          <button
            key={item.id}
            type="button"
            aria-label={item.label}
            title={item.label}
            onClick={() => setActiveView(item.id)}
            className={cn(
              "relative flex w-12 flex-col items-center gap-1 rounded-lg py-2 text-[10px] transition-colors md:w-14",
              active
                ? "bg-primary/10 font-medium text-primary"
                : "text-muted-foreground hover:bg-accent hover:text-foreground",
            )}
          >
            {active ? (
              <span className="absolute left-0 top-1/2 h-6 w-0.5 -translate-y-1/2 rounded-r bg-primary" />
            ) : null}
            <Icon className="h-5 w-5" />
            <span>{item.label}</span>
          </button>
        );
      })}
    </nav>
  );
}

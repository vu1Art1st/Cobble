import { Activity, Database, HardDrive, WifiOff } from "lucide-react";

import { StatusPill } from "@/components/ui/StatusPill";
import type { HealthResponse } from "@/types/domain";

interface StatusBarProps {
  health: HealthResponse | undefined;
  healthError: string | null;
  streamState: string;
}

export function StatusBar({
  health,
  healthError,
  streamState,
}: StatusBarProps): JSX.Element {
  const online = healthError === null && health !== undefined;
  return (
    <footer className="flex h-7 shrink-0 items-center gap-2 border-t border-border bg-card px-2 text-xs text-muted-foreground">
      <StatusPill tone={online ? "success" : "danger"}>
        {online ? "API 在线" : "API 离线"}
      </StatusPill>
      <span className="hidden items-center gap-1 sm:flex">
        <Database className="h-3 w-3" />
        题目数据库
      </span>
      <span className="hidden items-center gap-1 md:flex">
        <HardDrive className="h-3 w-3" />
        附件本地存储
      </span>
      <span className="ml-auto flex min-w-0 items-center gap-1">
        <Activity className="h-3 w-3 shrink-0" />
        <span className="truncate">解题记录 {streamState === "active" ? "进行中" : "待机"}</span>
      </span>
      {!online ? (
        <span className="hidden items-center gap-1 text-destructive xl:flex">
          <WifiOff className="h-3 w-3" />
          {healthError}
        </span>
      ) : null}
    </footer>
  );
}

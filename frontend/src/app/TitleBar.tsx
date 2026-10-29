import {
  AppWindow,
  CircleStop,
  FilePlus2,
  PanelLeft,
  PanelRight,
  Play,
  RefreshCcw,
  Save,
  Settings,
  ShieldAlert,
  Sun,
} from "lucide-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { IconButton } from "@/components/ui/IconButton";
import { StatusPill } from "@/components/ui/StatusPill";
import { Button } from "@/components/ui/Button";
import { cancelHarness, createTaskCheckpoint, restartHarness, startHarness } from "@/lib/api";
import { humanStatus } from "@/lib/format";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Case, HarnessStatus } from "@/types/domain";

interface TitleBarProps {
  activeCase: Case | null;
  activeTaskId: string | null;
  harness: HarnessStatus | undefined;
  harnessLoading: boolean;
  onOpenInspector: () => void;
}

export function TitleBar({
  activeCase,
  activeTaskId,
  harness,
  harnessLoading,
  onOpenInspector,
}: TitleBarProps): JSX.Element {
  const queryClient = useQueryClient();
  const theme = useWorkspaceStore((state) => state.theme);
  const toggleTheme = useWorkspaceStore((state) => state.toggleTheme);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);

  const start = useMutation({
    mutationFn: startHarness,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["harness"] }),
  });
  const cancel = useMutation({
    mutationFn: cancelHarness,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["harness"] }),
  });
  const restart = useMutation({
    mutationFn: restartHarness,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["harness"] }),
  });
  const checkpoint = useMutation({
    mutationFn: createTaskCheckpoint,
    onSuccess: () => {
      if (activeTaskId !== null) {
        void queryClient.invalidateQueries({ queryKey: ["checkpoints", activeTaskId] });
        void queryClient.invalidateQueries({ queryKey: ["timeline", activeTaskId] });
      }
    },
  });

  const harnessTone = harness?.running ? "success" : harnessLoading ? "warning" : "neutral";
  const harnessLabel = harness?.running
    ? `${harness.profile} / ${harness.model}`
    : harnessLoading
      ? "读取运行状态"
      : "运行时未启动";

  return (
    <header className="flex h-11 shrink-0 items-center gap-2 border-b border-border bg-card pl-3 pr-1">
      <div className="flex min-w-0 items-center gap-2">
        <div className="grid h-6 w-6 place-items-center rounded-md border border-primary/55 bg-primary/10 text-primary">
          <AppWindow className="h-3.5 w-3.5" />
        </div>
        <span className="hidden text-sm font-semibold sm:inline">Cobble</span>
      </div>

      <div className="mx-1 hidden h-4 w-px bg-border sm:block" />

      <div className="hidden items-center gap-0.5 sm:flex">
        <IconButton icon={FilePlus2} label="新建案件" onClick={() => setActiveView("cases")} />
        <IconButton
          icon={Save}
          label="创建 checkpoint"
          disabled={activeTaskId === null || checkpoint.isPending}
          onClick={() => {
            if (activeTaskId !== null) {
              checkpoint.mutate(activeTaskId);
            }
          }}
        />
      </div>

      <StatusPill
        tone={activeCase ? "primary" : "neutral"}
        className="hidden max-w-40 min-[520px]:inline-flex sm:max-w-56"
      >
        {activeCase?.name ?? "未选择案件"}
      </StatusPill>

      <div className="hidden min-w-0 flex-1 items-center justify-center gap-1 sm:flex">
        <Button
          variant="ghost"
          size="sm"
          className="hidden lg:inline-flex"
          disabled={start.isPending || harness?.running === true}
          onClick={() => start.mutate()}
        >
          <Play className="h-3.5 w-3.5" />
          启动
        </Button>
        <Button
          variant="ghost"
          size="sm"
          className="hidden lg:inline-flex"
          disabled={restart.isPending || harness?.running !== true}
          onClick={() => restart.mutate()}
        >
          <RefreshCcw className="h-3.5 w-3.5" />
          重启
        </Button>
        <Button
          variant="ghost"
          size="sm"
          className="hidden lg:inline-flex"
          disabled={cancel.isPending || harness?.running !== true}
          onClick={() => cancel.mutate()}
        >
          <CircleStop className="h-3.5 w-3.5" />
          取消
        </Button>
        <StatusPill tone={harnessTone} pulse={harness?.running === true} className="max-w-52">
          {harnessLabel}
        </StatusPill>
      </div>

      <div className="flex shrink-0 items-center gap-0.5">
        <IconButton
          icon={ShieldAlert}
          label="审批队列"
          className="hidden sm:flex"
          onClick={() => setActiveView("chat")}
        />
        <div className="mx-1 hidden h-4 w-px bg-border sm:block" />
        <IconButton
          icon={PanelLeft}
          label="案件列表"
          className="hidden sm:flex"
          onClick={() => setActiveView("cases")}
        />
        <IconButton icon={PanelRight} label="打开 Inspector" onClick={onOpenInspector} />
        <IconButton icon={Sun} label={theme === "dark" ? "切换浅色主题" : "切换深色主题"} onClick={toggleTheme} />
        <IconButton
          icon={Settings}
          label="工具配置"
          className="hidden sm:flex"
          onClick={() => setActiveView("tools")}
        />
      </div>
    </header>
  );
}

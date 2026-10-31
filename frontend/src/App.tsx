import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { LeftRail } from "@/app/LeftRail";
import { CommandPalette } from "@/app/CommandPalette";
import { StatusBar } from "@/app/StatusBar";
import { TitleBar } from "@/app/TitleBar";
import { ChatPanel } from "@/components/chat/ChatPanel";
import { Inspector } from "@/components/layout/Inspector";
import {
  createTaskCheckpoint,
  listApprovals,
  listContextSummaries,
  listEvidence,
  listToolRuns,
  getHarnessStatus,
  getHealth,
  listCases,
} from "@/lib/api";
import { useWorkspaceStore } from "@/stores/workspace";
import { AuditView } from "@/views/AuditView";
import { AutomationView } from "@/views/AutomationView";
import { CasesView } from "@/views/CasesView";
import { DeviceView } from "@/views/DeviceView";
import { EvidenceView } from "@/views/EvidenceView";
import { NetworkView } from "@/views/NetworkView";
import { ToolsView } from "@/views/ToolsView";

export function App(): JSX.Element {
  const queryClient = useQueryClient();
  const activeView = useWorkspaceStore((state) => state.activeView);
  const theme = useWorkspaceStore((state) => state.theme);
  const selectedCaseId = useWorkspaceStore((state) => state.selectedCaseId);
  const activeTaskByCase = useWorkspaceStore((state) => state.activeTaskByCase);
  const mobileInspectorOpen = useWorkspaceStore((state) => state.mobileInspectorOpen);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);
  const clearActiveTask = useWorkspaceStore((state) => state.clearActiveTask);
  const selectEvidence = useWorkspaceStore((state) => state.selectEvidence);
  const selectToolRun = useWorkspaceStore((state) => state.selectToolRun);
  const setMobileInspectorOpen = useWorkspaceStore((state) => state.setMobileInspectorOpen);
  const activeTaskId = selectedCaseId === null ? null : activeTaskByCase[selectedCaseId] ?? null;
  const [paletteOpen, setPaletteOpen] = useState(false);

  const health = useQuery({
    queryKey: ["health"],
    queryFn: getHealth,
    refetchInterval: 15_000,
  });
  const cases = useQuery({ queryKey: ["cases"], queryFn: listCases });
  const harness = useQuery({
    queryKey: ["harness"],
    queryFn: getHarnessStatus,
    refetchInterval: 10_000,
  });
  const evidence = useQuery({
    queryKey: ["evidence", selectedCaseId],
    queryFn: () => listEvidence(selectedCaseId ?? ""),
    enabled: selectedCaseId !== null,
  });
  const approvals = useQuery({
    queryKey: ["approvals", selectedCaseId],
    queryFn: () => listApprovals(selectedCaseId ?? ""),
    enabled: selectedCaseId !== null,
  });
  const toolRuns = useQuery({
    queryKey: ["tool-runs", selectedCaseId],
    queryFn: () => listToolRuns(selectedCaseId ?? ""),
    enabled: selectedCaseId !== null,
  });
  const summaries = useQuery({
    queryKey: ["summaries", activeTaskId],
    queryFn: () => listContextSummaries(activeTaskId ?? ""),
    enabled: activeTaskId !== null,
  });

  const activeCase =
    selectedCaseId === null
      ? null
      : cases.data?.cases.find((item) => item.id === selectedCaseId) ?? null;
  const checkpoint = useMutation({
    mutationFn: createTaskCheckpoint,
    onSuccess: () => {
      if (activeTaskId !== null) {
        void queryClient.invalidateQueries({ queryKey: ["checkpoints", activeTaskId] });
        void queryClient.invalidateQueries({ queryKey: ["timeline", activeTaskId] });
      }
    },
  });

  useEffect(() => {
    document.documentElement.classList.toggle("dark", theme === "dark");
  }, [theme]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.ctrlKey || event.metaKey) {
        const key = event.key.toLowerCase();
        if (key === "k") {
          event.preventDefault();
          setPaletteOpen(true);
        }
        if (key === "n") {
          event.preventDefault();
          setMobileInspectorOpen(false);
          selectEvidence(null);
          selectToolRun(null);
          if (selectedCaseId === null) {
            setActiveView("cases");
          } else {
            clearActiveTask(selectedCaseId);
            setActiveView("chat");
          }
        }
        if (key === "s") {
          event.preventDefault();
          if (activeTaskId !== null && !checkpoint.isPending) {
            checkpoint.mutate(activeTaskId);
          }
        }
      }
      if (event.key === "Escape") {
        setMobileInspectorOpen(false);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [
    activeTaskId,
    checkpoint,
    clearActiveTask,
    selectEvidence,
    selectToolRun,
    selectedCaseId,
    setActiveView,
    setMobileInspectorOpen,
  ]);

  return (
    <div className="flex h-dvh min-h-0 flex-col overflow-hidden bg-background text-foreground">
      <TitleBar
        activeCase={activeCase}
        activeTaskId={activeTaskId}
        harness={harness.data}
        harnessLoading={harness.isLoading}
        onOpenInspector={() => setMobileInspectorOpen(true)}
      />
      <div className="flex min-h-0 flex-1">
        <LeftRail />
        <main className="flex min-w-0 flex-1 flex-col">
          {activeView === "chat" ? (
            <ChatPanel caseId={selectedCaseId} taskId={activeTaskId} />
          ) : activeView === "cases" ? (
            <CasesView />
          ) : activeView === "evidence" ? (
            <EvidenceView />
          ) : activeView === "device" ? (
            <DeviceView />
          ) : activeView === "network" ? (
            <NetworkView />
          ) : activeView === "tools" ? (
            <ToolsView />
          ) : activeView === "automation" ? (
            <AutomationView />
          ) : (
            <AuditView />
          )}
        </main>
        {selectedCaseId !== null ? <Inspector
          activeTaskId={activeTaskId}
          approvals={(approvals.data?.approvals ?? []).filter((item) => item.status === "pending")}
          evidence={evidence.data?.evidence ?? []}
          toolRuns={toolRuns.data?.tool_runs ?? []}
          summaries={summaries.data?.summaries ?? []}
          harness={harness.data}
        /> : null}
        {mobileInspectorOpen ? (
          <div className="fixed inset-0 z-40 flex justify-end bg-background/70 backdrop-blur-sm xl:hidden">
            <button
              type="button"
              aria-label="关闭任务详情"
              className="absolute inset-0 cursor-default"
              onClick={() => setMobileInspectorOpen(false)}
            />
            <div className="relative h-full w-[min(100vw,420px)]">
              <Inspector
                activeTaskId={activeTaskId}
                approvals={(approvals.data?.approvals ?? []).filter((item) => item.status === "pending")}
                evidence={evidence.data?.evidence ?? []}
                toolRuns={toolRuns.data?.tool_runs ?? []}
                summaries={summaries.data?.summaries ?? []}
                harness={harness.data}
                mode="mobile"
                onClose={() => setMobileInspectorOpen(false)}
              />
            </div>
          </div>
        ) : null}
      </div>
      <StatusBar
        health={health.data}
        healthError={health.error instanceof Error ? health.error.message : null}
        streamState={activeTaskId ? "active" : "idle"}
      />
      <CommandPalette open={paletteOpen} onOpenChange={setPaletteOpen} />
    </div>
  );
}

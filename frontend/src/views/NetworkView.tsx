import { Network, RadioTower, ShieldCheck } from "lucide-react";

import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
import { useWorkspaceStore } from "@/stores/workspace";

export function NetworkView(): JSX.Element {
  const caseId = useWorkspaceStore((state) => state.selectedCaseId);
  return (
    <div className="flex min-h-0 flex-1 flex-col bg-background">
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-3">
        <Network className="h-4 w-4 text-primary" />
        <span className="text-sm font-semibold">Network Analysis</span>
        <StatusPill tone={caseId ? "primary" : "neutral"}>{caseId ?? "未选择案件"}</StatusPill>
      </div>
      <div className="grid min-h-0 flex-1 grid-cols-1 gap-3 overflow-auto p-3 xl:grid-cols-[minmax(0,1fr)_360px]">
        <div className="rounded-lg border border-border bg-card">
          <EmptyState
            icon={RadioTower}
            title="网络采集尚未接入"
            description="HTTP、HTTPS、WebSocket、Protobuf、QUIC 和自定义 TCP C2 分析将经 network 工具族和 ToolBroker 写入 Artifact 与 Evidence。"
          />
        </div>
        <div className="flex flex-col gap-3">
          <div className="rounded-lg border border-border bg-card p-3">
            <div className="flex items-center gap-2 text-sm font-semibold">
              <ShieldCheck className="h-4 w-4 text-primary" />
              隔离约束
            </div>
            <p className="mt-2 text-xs leading-relaxed text-muted-foreground">
              前端只展示 Cobble domain contract。Provider 原始字段、MCP 原始工具名、完整 pcap 和大体积正文不会进入 Zustand 或 SSE。
            </p>
          </div>
        </div>
      </div>
    </div>
  );
}

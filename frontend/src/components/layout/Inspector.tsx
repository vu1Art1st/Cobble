import {
  Box,
  CheckCircle2,
  ClipboardCheck,
  FileKey2,
  Gauge,
  ListChecks,
  Radio,
  X,
} from "lucide-react";
import { useQuery } from "@tanstack/react-query";

import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { ProgressBar } from "@/components/ui/ProgressBar";
import { StatusPill } from "@/components/ui/StatusPill";
import { listTaskCheckpoints } from "@/lib/api";
import { formatTime, humanStatus, shortenHash } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useWorkspaceStore } from "@/stores/workspace";
import type {
  Approval,
  ContextSummary,
  Evidence,
  HarnessStatus,
  TaskCheckpoint,
  ToolRun,
} from "@/types/domain";

interface InspectorProps {
  activeTaskId: string | null;
  approvals: Approval[];
  evidence: Evidence[];
  toolRuns: ToolRun[];
  summaries: ContextSummary[];
  harness: HarnessStatus | undefined;
  mode?: "desktop" | "mobile";
  onClose?: () => void;
}

export function Inspector({
  activeTaskId,
  approvals,
  evidence,
  toolRuns,
  summaries,
  harness,
  mode = "desktop",
  onClose,
}: InspectorProps): JSX.Element {
  const selectedEvidenceId = useWorkspaceStore((state) => state.selectedEvidenceId);
  const selectedToolRunId = useWorkspaceStore((state) => state.selectedToolRunId);
  const selectEvidence = useWorkspaceStore((state) => state.selectEvidence);
  const selectToolRun = useWorkspaceStore((state) => state.selectToolRun);

  const selectedEvidence = evidence.find((item) => item.id === selectedEvidenceId) ?? null;
  const selectedRun = toolRuns.find((item) => item.id === selectedToolRunId) ?? null;
  const checkpoints = useQuery({
    queryKey: ["checkpoints", activeTaskId],
    queryFn: () => listTaskCheckpoints(activeTaskId ?? ""),
    enabled: activeTaskId !== null,
  });

  return (
    <aside
      className={cn(
        "flex-col bg-card",
        mode === "desktop"
          ? "hidden w-80 shrink-0 border-l border-border xl:flex"
          : "h-full w-full border-l border-border",
      )}
    >
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-3">
        <ClipboardCheck className="h-4 w-4 text-primary" />
        <span className="text-sm font-semibold">任务详情</span>
        {onClose ? (
          <Button
            variant="ghost"
            size="icon-xs"
            className="ml-auto"
            aria-label="关闭任务详情"
            title="关闭任务详情"
            onClick={onClose}
          >
            <X className="h-3 w-3" />
          </Button>
        ) : selectedEvidence || selectedRun ? (
          <Button
            variant="ghost"
            size="icon-xs"
            className="ml-auto"
            aria-label="清除选择"
            title="清除选择"
            onClick={() => {
              selectEvidence(null);
              selectToolRun(null);
            }}
          >
            <X className="h-3 w-3" />
          </Button>
        ) : null}
      </div>

      <div className="thin-scrollbar min-h-0 flex-1 overflow-auto">
        <InspectorSection icon={Radio} title="引擎状态">
          <div className="grid grid-cols-[88px_minmax(0,1fr)] gap-x-2 gap-y-1 text-xs">
            <span className="text-muted-foreground">引擎配置</span>
            <span className="truncate">{harness?.profile ?? "未读取"}</span>
            <span className="text-muted-foreground">模型服务</span>
            <span className="truncate">{harness?.provider ?? "未读取"}</span>
            <span className="text-muted-foreground">Model</span>
            <span className="truncate">{harness?.model ?? "未读取"}</span>
            <span className="text-muted-foreground">引擎版本</span>
            <span className="truncate">{harness?.runtime_version ?? "未读取"}</span>
          </div>
        </InspectorSection>

        <InspectorSection icon={Gauge} title="解题上下文">
          <ContextPressure summaries={summaries} />
        </InspectorSection>

        <InspectorSection icon={ListChecks} title={`确认 ${approvals.length}`}>
          {approvals.length === 0 ? (
            <p className="text-xs text-muted-foreground">暂无待确认命令。</p>
          ) : (
            <div className="flex flex-col gap-2">
              {approvals.slice(0, 3).map((approval) => (
                <div key={approval.id} className="rounded-md border border-border bg-background/45 p-2">
                  <div className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate text-xs font-medium">
                      {approval.tool}.{approval.action}
                    </span>
                    <StatusPill tone={approval.risk === "R3" ? "danger" : "warning"}>
                      {approval.risk}
                    </StatusPill>
                  </div>
                  <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">
                    {approval.arguments_summary}
                  </p>
                </div>
              ))}
            </div>
          )}
        </InspectorSection>

        <InspectorSection icon={Box} title="分析记录">
          {selectedEvidence ? (
            <EvidenceDetails evidence={selectedEvidence} />
          ) : selectedRun ? (
            <ToolRunDetails run={selectedRun} />
          ) : (
            <EmptyState
              icon={FileKey2}
              title="未选择项目"
              description="选择 Flag 证据或工具记录查看详情。"
            />
          )}
        </InspectorSection>

        <InspectorSection icon={CheckCircle2} title={`检查点 ${checkpoints.data?.checkpoints.length ?? 0}`}>
          {activeTaskId === null ? (
            <p className="text-xs text-muted-foreground">选择任务后显示检查点。</p>
          ) : checkpoints.isLoading ? (
            <p className="text-xs text-muted-foreground">读取中...</p>
          ) : checkpoints.data?.checkpoints.length ? (
            <div className="flex flex-col gap-2">
              {checkpoints.data.checkpoints.slice(0, 4).map((checkpoint) => (
                <CheckpointRow key={checkpoint.id} checkpoint={checkpoint} />
              ))}
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">暂无检查点。</p>
          )}
        </InspectorSection>
      </div>
    </aside>
  );
}

function InspectorSection({
  icon: Icon,
  title,
  children,
}: {
  icon: typeof Radio;
  title: string;
  children: JSX.Element | JSX.Element[];
}): JSX.Element {
  return (
    <section className="border-b border-border p-3">
      <div className="mb-2 flex items-center gap-2 text-xs font-semibold uppercase tracking-normal text-muted-foreground">
        <Icon className="h-3.5 w-3.5" />
        {title}
      </div>
      {children}
    </section>
  );
}

function ContextPressure({ summaries }: { summaries: ContextSummary[] }): JSX.Element {
  const latest = summaries[0];
  const pressure = latest === undefined ? 12 : Math.min(100, latest.sources.length * 8);
  return (
    <div className="flex flex-col gap-2">
      <ProgressBar
        label="摘要数量"
        value={pressure}
        tone={pressure > 80 ? "danger" : pressure > 55 ? "warning" : "primary"}
      />
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        <span>{summaries.length} 份解题摘要</span>
        {latest ? <span>第 {latest.generation}</span> : <span>暂无摘要</span>}
      </div>
    </div>
  );
}

function EvidenceDetails({ evidence }: { evidence: Evidence }): JSX.Element {
  return (
    <div className="flex flex-col gap-2 text-xs">
      <div className="flex items-center gap-2">
        <span className="min-w-0 flex-1 truncate font-mono">{evidence.id}</span>
        <StatusPill tone={confidenceTone(evidence.confidence)}>{confidenceLabel(evidence.confidence)}</StatusPill>
      </div>
      <DetailLine label="附件" value={evidence.artifact_id} mono />
      <DetailLine label="片段" value={evidence.chunk_id ?? "未绑定"} mono />
      <DetailLine label="位置" value={evidence.locator} />
      <DetailLine label="创建时间" value={formatTime(evidence.created_at)} />
      <p className="rounded-md border border-border bg-background/45 p-2 text-muted-foreground">
        {evidence.note || "无备注"}
      </p>
    </div>
  );
}

function ToolRunDetails({ run }: { run: ToolRun }): JSX.Element {
  return (
    <div className="flex flex-col gap-2 text-xs">
      <div className="flex items-center gap-2">
        <span className="min-w-0 flex-1 truncate font-medium">
          {run.tool}.{run.action}
        </span>
        <StatusPill tone={statusTone(run.status)}>{humanStatus(run.status)}</StatusPill>
      </div>
      <DetailLine label="执行编号" value={run.id} mono />
      <DetailLine label="任务" value={run.task_id ?? "未绑定"} mono />
      <DetailLine label="风险" value={run.risk} />
      <DetailLine label="请求摘要" value={shortenHash(run.request_sha256)} mono />
    </div>
  );
}

function CheckpointRow({ checkpoint }: { checkpoint: TaskCheckpoint }): JSX.Element {
  return (
    <div className="rounded-md border border-border bg-background/45 p-2">
      <div className="flex items-center gap-2">
        <span className="min-w-0 flex-1 truncate text-xs font-medium">
          #{checkpoint.generation} {checkpoint.reason}
        </span>
        <StatusPill tone="neutral">{humanStatus(checkpoint.task_state)}</StatusPill>
      </div>
      <div className="mt-1 text-xs text-muted-foreground">
        seq {checkpoint.last_event_seq} / {formatTime(checkpoint.created_at)}
      </div>
    </div>
  );
}

function DetailLine({
  label,
  value,
  mono = false,
}: {
  label: string;
  value: string;
  mono?: boolean;
}): JSX.Element {
  return (
    <div className="grid grid-cols-[64px_minmax(0,1fr)] gap-2">
      <span className="text-muted-foreground">{label}</span>
      <span className={cn("truncate", mono && "font-mono text-xs")}>{value}</span>
    </div>
  );
}

function confidenceLabel(value: string): string { return value === "observed" ? "直接证据" : value === "inferred" ? "推断证据" : "待验证线索"; }

function confidenceTone(value: string): "success" | "warning" | "neutral" {
  if (value === "observed") {
    return "success";
  }
  if (value === "inferred") {
    return "warning";
  }
  return "neutral";
}

function statusTone(value: string): "success" | "warning" | "danger" | "primary" | "neutral" {
  if (value === "succeeded") {
    return "success";
  }
  if (value === "failed") {
    return "danger";
  }
  if (value === "running" || value === "awaiting_approval") {
    return "warning";
  }
  if (value === "requested") {
    return "primary";
  }
  return "neutral";
}

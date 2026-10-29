import { AlertTriangle, CheckCircle2, Clock3, FileCheck2, MessageSquareText } from "lucide-react";
import { memo } from "react";

import { Button } from "@/components/ui/Button";
import { StatusPill } from "@/components/ui/StatusPill";
import { findEvidenceId, formatTime, jsonPreview } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useWorkspaceStore } from "@/stores/workspace";
import type { TaskEvent } from "@/types/domain";

export const TimelineEvent = memo(function TimelineEvent({ event }: { event: TaskEvent }): JSX.Element {
  const tone = eventTone(event.kind);
  const Icon = eventIcon(event.kind);
  const selectEvidence = useWorkspaceStore((state) => state.selectEvidence);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);
  const evidenceId = findEvidenceId(event.payload);
  return (
    <div className="grid grid-cols-[24px_minmax(0,1fr)] gap-2 px-3 py-2">
      <div
        className={cn(
          "mt-0.5 grid h-6 w-6 place-items-center rounded-md border",
          tone === "danger" && "border-destructive/45 bg-destructive/10 text-destructive",
          tone === "warning" && "border-warning/45 bg-warning/10 text-warning",
          tone === "success" && "border-success/45 bg-success/10 text-success",
          tone === "primary" && "border-primary/45 bg-primary/10 text-primary",
          tone === "neutral" && "border-border bg-secondary text-muted-foreground",
        )}
      >
        <Icon className="h-3.5 w-3.5" />
      </div>
      <div className="min-w-0 border-b border-border pb-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-xs font-medium">{event.kind}</span>
          <span className="shrink-0 font-mono text-[10px] text-muted-foreground">#{event.seq}</span>
          <span className="hidden shrink-0 text-[10px] text-muted-foreground sm:inline">
            {formatTime(event.created_at)}
          </span>
        </div>
        <div className="mt-1 flex items-center gap-2 text-[11px] text-muted-foreground">
          <span className="truncate">actor {event.actor}</span>
          <StatusPill tone={tone === "primary" ? "primary" : tone}>
            {event.kind.startsWith("approval") ? "审批" : event.kind.startsWith("tool_run") ? "工具" : "任务"}
          </StatusPill>
        </div>
        <pre className="thin-scrollbar mt-1 max-h-24 overflow-auto whitespace-pre-wrap break-words rounded bg-background/45 px-2 py-1 font-mono text-[10px] leading-snug text-muted-foreground">
          {jsonPreview(event.payload, 420)}
        </pre>
        {evidenceId ? (
          <Button
            variant="ghost"
            size="sm"
            className="mt-1 h-6 px-1.5 text-[10px]"
            onClick={() => {
              selectEvidence(evidenceId);
              setActiveView("evidence");
            }}
          >
            <FileCheck2 className="h-3 w-3" />
            打开 Evidence
          </Button>
        ) : null}
      </div>
    </div>
  );
});

function eventIcon(kind: string): typeof MessageSquareText {
  if (kind.includes("failed") || kind.includes("rejected") || kind.includes("interrupted")) {
    return AlertTriangle;
  }
  if (kind.includes("approval")) {
    return Clock3;
  }
  if (kind.includes("tool_run")) {
    return FileCheck2;
  }
  if (kind.includes("checkpoint") || kind.includes("completed")) {
    return CheckCircle2;
  }
  return MessageSquareText;
}

function eventTone(
  kind: string,
): "neutral" | "primary" | "success" | "warning" | "danger" {
  if (kind.includes("failed") || kind.includes("rejected") || kind.includes("interrupted")) {
    return "danger";
  }
  if (kind.includes("approval")) {
    return "warning";
  }
  if (kind.includes("finished") || kind.includes("created") || kind.includes("completed")) {
    return "success";
  }
  if (kind.includes("started") || kind.includes("requested")) {
    return "primary";
  }
  return "neutral";
}

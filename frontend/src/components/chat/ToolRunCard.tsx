import {
  Check,
  ChevronDown,
  CircleAlert,
  FileKey2,
  Loader2,
  ShieldAlert,
  Wrench,
} from "lucide-react";
import { memo } from "react";

import { Button } from "@/components/ui/Button";
import { StatusPill } from "@/components/ui/StatusPill";
import {
  errorSummary,
  findArtifactId,
  findEvidenceId,
  formatDuration,
  formatTime,
  resultSummary,
} from "@/lib/format";
import { cn } from "@/lib/utils";
import { useWorkspaceStore } from "@/stores/workspace";
import type { ToolRun } from "@/types/domain";

export const ToolRunCard = memo(function ToolRunCard({ run }: { run: ToolRun }): JSX.Element {
  const selectToolRun = useWorkspaceStore((state) => state.selectToolRun);
  const selectEvidence = useWorkspaceStore((state) => state.selectEvidence);
  const setActiveView = useWorkspaceStore((state) => state.setActiveView);
  const isError = run.status === "failed" || run.status === "cancelled";
  const isRunning = run.status === "running";
  const isApproval = run.status === "awaiting_approval";
  const linkedEvidence =
    findEvidenceId(run.result ?? run.request) ?? findArtifactId(run.result ?? run.request);

  return (
    <article
      className={cn(
        "w-full overflow-hidden rounded-lg border bg-card shadow-sm transition-all",
        isError && "border-destructive",
        isRunning && "border-primary ring-2 ring-primary/20",
        isApproval && "border-warning/60",
      )}
    >
      <button
        type="button"
        className="flex w-full items-center gap-2 border-b border-border px-2 py-1.5 text-left"
        onClick={() => selectToolRun(run.id)}
      >
        <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded bg-primary/10 text-primary">
          {isError ? (
            <CircleAlert className="h-3.5 w-3.5" />
          ) : isRunning ? (
            <Loader2 className="h-3.5 w-3.5 animate-spin" />
          ) : isApproval ? (
            <ShieldAlert className="h-3.5 w-3.5 text-warning" />
          ) : run.status === "succeeded" ? (
            <Check className="h-3.5 w-3.5" />
          ) : (
            <Wrench className="h-3.5 w-3.5" />
          )}
        </span>
        <span className="min-w-0 flex-1 truncate text-xs font-medium">
          {run.tool}.{run.action}
        </span>
        <StatusPill tone={isError ? "danger" : isApproval ? "warning" : isRunning ? "primary" : "success"}>
          {run.status}
        </StatusPill>
        <span className="w-16 shrink-0 text-right text-[11px] text-muted-foreground">
          {formatDuration(run.elapsed_ms)}
        </span>
      </button>

      <div className="p-2 text-xs text-muted-foreground">
        <p className="line-clamp-3 whitespace-pre-wrap break-words">
          {run.error ? errorSummary(run.error) : resultSummary(run.result)}
        </p>
      </div>

      <details className="group border-t border-border bg-secondary/30">
        <summary className="flex cursor-pointer list-none items-center justify-between px-2 py-1 text-[11px] text-muted-foreground">
          <span>
            {run.risk} · {formatTime(run.created_at)} · {run.requester}
          </span>
          <ChevronDown className="h-3 w-3 transition-transform group-open:rotate-180" />
        </summary>
        <div className="border-t border-border p-2">
          <pre className="thin-scrollbar max-h-40 overflow-auto whitespace-pre-wrap break-all rounded bg-background/60 px-2 py-1 font-mono text-[10px] leading-snug">
            {JSON.stringify(run.request, null, 2)}
          </pre>
        </div>
      </details>

      <div className="flex items-center justify-between border-t border-border px-2 py-1">
        <div className="flex min-w-0 items-center gap-1">
          <span className="truncate font-mono text-[10px] text-muted-foreground">
            run {run.id} · req {run.request_sha256.slice(0, 10)}
          </span>
          {linkedEvidence ? (
            <Button
              variant="ghost"
              size="sm"
              className="h-6 shrink-0 px-1.5 text-[10px]"
              onClick={() => {
                selectEvidence(linkedEvidence);
                setActiveView("evidence");
              }}
            >
              <FileKey2 className="h-3 w-3" />
              Evidence
            </Button>
          ) : null}
        </div>
        <Button variant="ghost" size="icon-xs" aria-label="在 Inspector 查看" title="在 Inspector 查看" onClick={() => selectToolRun(run.id)}>
          <ChevronDown className="h-3 w-3" />
        </Button>
      </div>
    </article>
  );
});

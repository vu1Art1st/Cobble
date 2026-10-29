import { AlertTriangle, CheckCircle2, CircleSlash2, ShieldAlert, Wrench } from "lucide-react";

import { StatusPill } from "@/components/ui/StatusPill";
import { Toggle } from "@/components/ui/Toggle";
import { cn } from "@/lib/utils";
import type { ToolActionDraft, ToolValidationIssue } from "@/types/tool-config";

interface ToolCatalogListProps {
  actions: ToolActionDraft[];
  selectedActionId: string | null;
  issues: ToolValidationIssue[];
  onSelect: (actionId: string) => void;
  onToggle: (actionId: string, enabled: boolean) => void;
}

export function ToolCatalogList({
  actions,
  selectedActionId,
  issues,
  onSelect,
  onToggle,
}: ToolCatalogListProps): JSX.Element {
  return (
    <div className="flex flex-col gap-2">
      {actions.map((action) => {
        const actionIssues = issues.filter((issue) => issue.actionId === action.id);
        const selected = action.id === selectedActionId;
        return (
          <div
            key={action.id}
            className={cn(
              "rounded-lg border bg-card transition-colors",
              selected ? "border-primary/70 bg-primary/10" : "border-border hover:bg-accent/60",
            )}
          >
            <button
              type="button"
              className="flex w-full items-center gap-2 px-2.5 py-2 text-left"
              onClick={() => onSelect(action.id)}
            >
              <span className="grid h-6 w-6 shrink-0 place-items-center rounded-md bg-secondary text-muted-foreground">
                {action.writer ? <ShieldAlert className="h-3.5 w-3.5" /> : <Wrench className="h-3.5 w-3.5" />}
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate text-xs font-medium">
                  {action.tool}.{action.action}
                </span>
                <span className="block truncate font-mono text-[10px] text-muted-foreground">
                  {action.lane} · {action.arguments_model} · {action.timeout_ms}ms
                </span>
              </span>
              <StatusPill tone={riskTone(action.risk)}>{action.risk}</StatusPill>
              {actionIssues.length > 0 ? (
                <AlertTriangle className="h-3.5 w-3.5 text-destructive" />
              ) : (
                <CheckCircle2 className="h-3.5 w-3.5 text-success/80" />
              )}
            </button>
            <div className="flex items-center gap-2 border-t border-border px-2.5 py-1.5">
              <Toggle
                checked={action.enabled}
                label={`${action.enabled ? "禁用" : "启用"} ${action.id}`}
                onChange={(enabled) => onToggle(action.id, enabled)}
              />
              <span className="min-w-0 flex-1 truncate text-[11px] text-muted-foreground">
                {action.enabled ? action.executor : "disabled"}
              </span>
              {action.approval_required ? <StatusPill tone="warning">审批</StatusPill> : null}
              {!action.idempotent ? (
                <StatusPill tone="danger">
                  <CircleSlash2 className="h-2 w-2" />
                  非幂等
                </StatusPill>
              ) : null}
            </div>
          </div>
        );
      })}
    </div>
  );
}

function riskTone(value: string): "neutral" | "primary" | "warning" | "danger" {
  if (value === "r3") {
    return "danger";
  }
  if (value === "r2") {
    return "warning";
  }
  if (value === "r1") {
    return "primary";
  }
  return "neutral";
}

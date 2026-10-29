import { Check, ShieldAlert, X } from "lucide-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { memo } from "react";

import { Button } from "@/components/ui/Button";
import { StatusPill } from "@/components/ui/StatusPill";
import { decideApproval } from "@/lib/api";
import { formatTime } from "@/lib/format";
import type { Approval } from "@/types/domain";

export const ApprovalCard = memo(function ApprovalCard({ approval }: { approval: Approval }): JSX.Element {
  const queryClient = useQueryClient();
  const decision = useMutation({
    mutationFn: (action: "approved" | "rejected") =>
      decideApproval(approval.id, {
        decision: action,
        actor: "local-operator",
        reason:
          action === "approved"
            ? "Reviewed impact, target, and rollback in local UI"
            : "Rejected from local UI",
      }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["approvals", approval.case_id] });
      void queryClient.invalidateQueries({ queryKey: ["tool-runs", approval.case_id] });
    },
  });

  return (
    <article className="rounded-lg border border-warning/55 bg-warning/5">
      <header className="flex items-center gap-2 border-b border-warning/30 px-2 py-1.5">
        <ShieldAlert className="h-3.5 w-3.5 text-warning" />
        <span className="min-w-0 flex-1 truncate text-xs font-medium">
          {approval.tool}.{approval.action}
        </span>
        <StatusPill tone={approval.risk === "R3" ? "danger" : "warning"}>{approval.risk}</StatusPill>
      </header>
      <div className="space-y-2 p-2 text-xs">
        <p className="line-clamp-3 whitespace-pre-wrap break-words text-muted-foreground">
          {approval.arguments_summary}
        </p>
        <div className="grid grid-cols-[70px_minmax(0,1fr)] gap-x-2 gap-y-1 text-[11px] text-muted-foreground">
          <span>Run</span>
          <span className="truncate font-mono">{approval.run_id}</span>
          <span>Role</span>
          <span className="truncate">{approval.role}</span>
          <span>Requested</span>
          <span>{formatTime(approval.created_at)}</span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            size="sm"
            variant="default"
            disabled={decision.isPending}
            onClick={() => decision.mutate("approved")}
          >
            <Check className="h-3.5 w-3.5" />
            批准一次
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={decision.isPending}
            onClick={() => decision.mutate("rejected")}
          >
            <X className="h-3.5 w-3.5" />
            拒绝
          </Button>
          {decision.error ? (
            <span className="text-[11px] text-destructive">{decision.error.message}</span>
          ) : null}
        </div>
        <p className="text-[11px] text-muted-foreground">
          批准只消费当前 run 的一次调用；目标设备、参数摘要和回退路径已在审批上下文中绑定。
        </p>
      </div>
    </article>
  );
});

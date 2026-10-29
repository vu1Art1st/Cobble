import { Download, FileCheck2, ScrollText, ShieldCheck, ShieldX } from "lucide-react";
import { useMutation } from "@tanstack/react-query";

import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
import { exportAudit, verifyAudit } from "@/lib/api";
import { formatTime, shortenHash } from "@/lib/format";
import { useWorkspaceStore } from "@/stores/workspace";

export function AuditView(): JSX.Element {
  const caseId = useWorkspaceStore((state) => state.selectedCaseId);
  const verify = useMutation({
    mutationFn: () => {
      if (caseId === null) {
        throw new Error("请先选择案件");
      }
      return verifyAudit(caseId);
    },
  });
  const exportBundle = useMutation({
    mutationFn: () => {
      if (caseId === null) {
        throw new Error("请先选择案件");
      }
      return exportAudit(caseId);
    },
  });

  if (caseId === null) {
    return (
      <EmptyState
        icon={ScrollText}
        title="未选择案件"
        description="审计哈希链按 case 校验和导出。选择案件后可生成本地审计包。"
      />
    );
  }

  const verification = exportBundle.data?.verification ?? verify.data;

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-background">
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-3">
        <ScrollText className="h-4 w-4 text-primary" />
        <span className="text-sm font-semibold">Audit Chain</span>
        <StatusPill tone="primary" className="max-w-72">
          {caseId}
        </StatusPill>
      </div>
      <div className="thin-scrollbar min-h-0 flex-1 overflow-auto p-3">
        <div className="grid grid-cols-1 gap-3 xl:grid-cols-[minmax(0,1fr)_360px]">
          <section className="rounded-lg border border-border bg-card p-3">
            <div className="flex flex-wrap items-center gap-2">
              <div className="min-w-0 flex-1">
                <div className="text-sm font-semibold">本地审计验证</div>
                <p className="mt-1 text-xs text-muted-foreground">
                  校验 SQLite append-only audit events 的哈希链，并生成不自动上传的本地导出包。
                </p>
              </div>
              {verification ? (
                <StatusPill tone={verification.ok ? "success" : "danger"}>
                  {verification.ok ? "verified" : "failed"}
                </StatusPill>
              ) : null}
            </div>
            <div className="mt-3 flex flex-wrap gap-2">
              <Button size="sm" disabled={verify.isPending} onClick={() => verify.mutate()}>
                <ShieldCheck className="h-3.5 w-3.5" />
                校验哈希链
              </Button>
              <Button size="sm" variant="outline" disabled={exportBundle.isPending} onClick={() => exportBundle.mutate()}>
                <Download className="h-3.5 w-3.5" />
                导出审计包
              </Button>
            </div>
            {verify.error || exportBundle.error ? (
              <p className="mt-2 text-xs text-destructive">
                {verify.error?.message ?? exportBundle.error?.message}
              </p>
            ) : null}
            {verification ? (
              <div className="mt-3 grid grid-cols-1 gap-2 md:grid-cols-3">
                <Metric label="Events" value={`${verification.event_count}`} />
                <Metric label="Last seq" value={`${verification.last_seq}`} />
                <Metric label="Last hash" value={shortenHash(verification.last_hash)} mono />
              </div>
            ) : (
              <div className="mt-3">
                <EmptyState
                  icon={FileCheck2}
                  title="尚未校验"
                  description="运行校验后显示事件数量、最后序列和链尾 hash。"
                />
              </div>
            )}
          </section>

          <aside className="rounded-lg border border-border bg-card p-3">
            <div className="flex items-center gap-2 text-sm font-semibold">
              {exportBundle.data ? <FileCheck2 className="h-4 w-4 text-success" /> : <ShieldX className="h-4 w-4 text-muted-foreground" />}
              最近导出
            </div>
            {exportBundle.data ? (
              <div className="mt-3 space-y-2 text-xs">
                <Detail label="Path" value={exportBundle.data.relative_path} mono />
                <Detail label="Manifest" value={shortenHash(exportBundle.data.manifest_sha256)} mono />
                <Detail label="Events" value={`${exportBundle.data.event_count}`} />
                <Detail label="Last seq" value={`${exportBundle.data.last_seq}`} />
                <Detail label="Generated" value={formatTime(new Date().toISOString())} />
              </div>
            ) : (
              <p className="mt-2 text-xs text-muted-foreground">尚未生成本地审计包。</p>
            )}
          </aside>
        </div>
      </div>
    </div>
  );
}

function Metric({ label, value, mono = false }: { label: string; value: string; mono?: boolean }): JSX.Element {
  return (
    <div className="rounded-md border border-border bg-background/45 p-2">
      <div className="text-[11px] text-muted-foreground">{label}</div>
      <div className={mono ? "mt-0.5 truncate font-mono text-[11px]" : "mt-0.5 truncate text-xs"}>{value}</div>
    </div>
  );
}

function Detail({ label, value, mono = false }: { label: string; value: string; mono?: boolean }): JSX.Element {
  return (
    <div className="grid grid-cols-[74px_minmax(0,1fr)] gap-2">
      <span className="text-muted-foreground">{label}</span>
      <span className={mono ? "truncate font-mono text-[11px]" : "truncate"}>{value}</span>
    </div>
  );
}

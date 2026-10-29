import { AlertTriangle, CheckCircle2, DatabaseZap, Download, RotateCcw } from "lucide-react";

import { Button } from "@/components/ui/Button";
import { ProgressBar } from "@/components/ui/ProgressBar";
import { StatusPill } from "@/components/ui/StatusPill";
import type { ToolValidationIssue } from "@/types/tool-config";

interface ToolConfigSummaryProps {
  total: number;
  enabled: number;
  changed: boolean;
  updatedAt: string | null;
  issues: ToolValidationIssue[];
  onSave: () => void;
  onReset: () => void;
  onExport: () => void;
}

export function ToolConfigSummary({
  total,
  enabled,
  changed,
  updatedAt,
  issues,
  onSave,
  onReset,
  onExport,
}: ToolConfigSummaryProps): JSX.Element {
  const errors = issues.filter((issue) => issue.severity === "error").length;
  const warnings = issues.filter((issue) => issue.severity === "warning").length;
  return (
    <section className="flex flex-col gap-3 rounded-lg border border-border bg-card p-3">
      <div className="flex flex-wrap items-center gap-2">
        <DatabaseZap className="h-4 w-4 text-primary" />
        <div className="min-w-0 flex-1">
          <div className="text-sm font-semibold">工具目录草稿</div>
          <div className="mt-1 text-xs text-muted-foreground">
            后端配置契约未完成后仅保存在本地浏览器；联调时切换为 SettingsStore API。
          </div>
        </div>
        <StatusPill tone={changed ? "warning" : "success"}>
          {changed ? "有未同步修改" : "与 catalog 快照一致"}
        </StatusPill>
      </div>

      <ProgressBar label="启用 action" value={total === 0 ? 0 : (enabled / total) * 100} />
      <div className="grid grid-cols-3 gap-2 text-xs">
        <Metric label="Actions" value={`${enabled}/${total}`} />
        <Metric label="Errors" value={`${errors}`} tone={errors > 0 ? "danger" : "success"} />
        <Metric label="Warnings" value={`${warnings}`} tone={warnings > 0 ? "warning" : "neutral"} />
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" disabled={errors > 0} onClick={onSave}>
          {errors > 0 ? <AlertTriangle className="h-3.5 w-3.5" /> : <CheckCircle2 className="h-3.5 w-3.5" />}
          保存本地草稿
        </Button>
        <Button size="sm" variant="outline" onClick={onExport}>
          <Download className="h-3.5 w-3.5" />
          导出 JSON
        </Button>
        <Button size="sm" variant="outline" onClick={onReset}>
          <RotateCcw className="h-3.5 w-3.5" />
          重置快照
        </Button>
      </div>
      <div className="text-[11px] text-muted-foreground">
        最近保存：{updatedAt ?? "未保存"}
      </div>
    </section>
  );
}

function Metric({
  label,
  value,
  tone = "neutral",
}: {
  label: string;
  value: string;
  tone?: "neutral" | "success" | "warning" | "danger";
}): JSX.Element {
  return (
    <div className="rounded-md border border-border bg-background/45 p-2">
      <div className="text-[11px] text-muted-foreground">{label}</div>
      <div
        className={
          tone === "danger"
            ? "mt-0.5 text-destructive"
            : tone === "warning"
              ? "mt-0.5 text-warning"
              : tone === "success"
                ? "mt-0.5 text-success"
                : "mt-0.5 text-foreground"
        }
      >
        {value}
      </div>
    </div>
  );
}

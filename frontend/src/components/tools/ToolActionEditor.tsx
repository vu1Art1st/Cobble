import { AlertTriangle, Save, ShieldAlert, TerminalSquare } from "lucide-react";
import type { ReactNode } from "react";

import { Button } from "@/components/ui/Button";
import { StatusPill } from "@/components/ui/StatusPill";
import { Toggle } from "@/components/ui/Toggle";
import { cn } from "@/lib/utils";
import type { ToolActionDraft, ToolConfigDraft, ToolValidationIssue } from "@/types/tool-config";

interface ToolActionEditorProps {
  action: ToolActionDraft;
  draft: ToolConfigDraft;
  issues: ToolValidationIssue[];
  onUpdate: (patch: Partial<ToolActionDraft>) => void;
  onSave: () => void;
}

export function ToolActionEditor({
  action,
  draft,
  issues,
  onUpdate,
  onSave,
}: ToolActionEditorProps): JSX.Element {
  const actionIssues = issues.filter((issue) => issue.actionId === action.id);
  return (
    <section className="rounded-lg border border-border bg-card">
      <header className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2">
        <TerminalSquare className="h-4 w-4 text-primary" />
        <div className="min-w-0 flex-1">
          <div className="truncate text-sm font-semibold">
            {action.tool}.{action.action}
          </div>
          <div className="truncate font-mono text-[11px] text-muted-foreground">{action.id}</div>
        </div>
        <StatusPill tone={action.writer ? "warning" : "primary"}>
          {action.writer ? "writer" : "reader"}
        </StatusPill>
        <Button size="sm" onClick={onSave}>
          <Save className="h-3.5 w-3.5" />
          保存草稿
        </Button>
      </header>

      <div className="grid grid-cols-1 gap-3 p-3 xl:grid-cols-2">
        <div className="space-y-3">
          <Field label="启用">
            <div className="flex items-center gap-2">
              <Toggle
                checked={action.enabled}
                label="启用 action"
                onChange={(enabled) => onUpdate({ enabled })}
              />
              <span className="text-xs text-muted-foreground">
                {action.enabled ? "注册到模型可见工具目录" : "保留配置但拒绝调用"}
              </span>
            </div>
          </Field>
          <SelectField
            label="Executor"
            value={action.executor}
            onChange={(value) => onUpdate({ executor: value as ToolActionDraft["executor"] })}
            options={[
              ["cobble_handler", "Cobble handler"],
              ["external_process", "ExternalProcess"],
              ["mcp", "Scoped MCP"],
              ["disabled", "Disabled"],
            ]}
          />
          <SelectField
            label="Lane"
            value={action.lane}
            onChange={(value) => onUpdate({ lane: value as ToolActionDraft["lane"] })}
            options={[
              ["evidence", "evidence"],
              ["device", "device"],
              ["static", "static"],
              ["network", "network"],
              ["process", "process"],
            ]}
          />
          <SelectField
            label="Risk"
            value={action.risk}
            onChange={(value) => onUpdate({ risk: value as ToolActionDraft["risk"] })}
            options={[
              ["r0", "R0 只读"],
              ["r1", "R1 设备读取"],
              ["r2", "R2 写操作"],
              ["r3", "R3 临界写操作"],
            ]}
          />
        </div>

        <div className="space-y-3">
          <TextField
            label="arguments_model"
            value={action.arguments_model}
            onChange={(arguments_model) => onUpdate({ arguments_model })}
          />
          <NumberField
            label="timeout_ms"
            value={action.timeout_ms}
            min={100}
            max={draft.limits.max_timeout_ms}
            onChange={(timeout_ms) => onUpdate({ timeout_ms })}
          />
          <NumberField
            label="max_output_bytes"
            value={action.max_output_bytes}
            min={1024}
            max={64 * 1024 * 1024}
            onChange={(max_output_bytes) => onUpdate({ max_output_bytes })}
          />
          <Field label="审批要求">
            <div className="flex items-center gap-2">
              <Toggle
                checked={action.approval_required}
                label="审批要求"
                disabled={action.writer}
                onChange={(approval_required) => onUpdate({ approval_required })}
              />
              {action.writer ? (
                <span className="flex items-center gap-1 text-xs text-warning">
                  <ShieldAlert className="h-3.5 w-3.5" />
                  writer 强制审批
                </span>
              ) : (
                <span className="text-xs text-muted-foreground">R2/R3 默认进入审批队列</span>
              )}
            </div>
          </Field>
        </div>

        <div className="space-y-3 xl:col-span-2">
          <TextField
            label="executable_ref"
            value={action.executable_ref}
            placeholder="tools/jadx/bin/jadx.bat"
            onChange={(executable_ref) => onUpdate({ executable_ref })}
          />
          <TextField
            label="allowed_root"
            value={action.allowed_root}
            placeholder="workspace://tools"
            onChange={(allowed_root) => onUpdate({ allowed_root })}
          />
          <TextField
            label="mcp_capability"
            value={action.mcp_capability}
            placeholder="tools.reverse.jadx_class"
            onChange={(mcp_capability) => onUpdate({ mcp_capability })}
          />
          <label className="block text-xs text-muted-foreground">
            备注
            <textarea
              value={action.notes}
              onChange={(event) => onUpdate({ notes: event.target.value })}
              className="mt-1 min-h-20 w-full resize-none rounded-md border border-input bg-background px-2 py-1.5 text-sm text-foreground outline-none focus:ring-2 focus:ring-ring/40"
              placeholder="记录版本锁定、本地路径、设备前置条件或未接入原因。"
            />
          </label>
        </div>
      </div>

      <footer className="border-t border-border p-3">
        {actionIssues.length === 0 ? (
          <p className="text-xs text-success">当前 action 通过前端配置校验。</p>
        ) : (
          <div className="flex flex-col gap-1">
            {actionIssues.map((issue) => (
              <div
                key={`${issue.actionId}-${issue.field}-${issue.message}`}
                className={cn(
                  "flex items-start gap-2 text-xs",
                  issue.severity === "error" ? "text-destructive" : "text-warning",
                )}
              >
                <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                <span>
                  {issue.field}: {issue.message}
                </span>
              </div>
            ))}
          </div>
        )}
      </footer>
    </section>
  );
}

function Field({ label, children }: { label: string; children: ReactNode }): JSX.Element {
  return (
    <div className="flex flex-col gap-1">
      <div className="text-xs text-muted-foreground">{label}</div>
      {children}
    </div>
  );
}

function TextField({
  label,
  value,
  placeholder,
  onChange,
}: {
  label: string;
  value: string;
  placeholder?: string;
  onChange: (value: string) => void;
}): JSX.Element {
  return (
    <label className="block text-xs text-muted-foreground">
      {label}
      <input
        value={value}
        placeholder={placeholder}
        onChange={(event) => onChange(event.target.value)}
        className="mt-1 h-8 w-full rounded-md border border-input bg-background px-2 font-mono text-xs text-foreground outline-none focus:ring-2 focus:ring-ring/40"
      />
    </label>
  );
}

function NumberField({
  label,
  value,
  min,
  max,
  onChange,
}: {
  label: string;
  value: number;
  min: number;
  max: number;
  onChange: (value: number) => void;
}): JSX.Element {
  return (
    <label className="block text-xs text-muted-foreground">
      {label}
      <input
        type="number"
        value={value}
        min={min}
        max={max}
        onChange={(event) => onChange(Number(event.target.value))}
        className="mt-1 h-8 w-full rounded-md border border-input bg-background px-2 font-mono text-xs text-foreground outline-none focus:ring-2 focus:ring-ring/40"
      />
    </label>
  );
}

function SelectField({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: string;
  options: Array<[string, string]>;
  onChange: (value: string) => void;
}): JSX.Element {
  return (
    <label className="block text-xs text-muted-foreground">
      {label}
      <select
        value={value}
        onChange={(event) => onChange(event.target.value)}
        className="mt-1 h-8 w-full rounded-md border border-input bg-background px-2 text-xs text-foreground outline-none focus:ring-2 focus:ring-ring/40"
      >
        {options.map(([optionValue, labelText]) => (
          <option key={optionValue} value={optionValue}>
            {labelText}
          </option>
        ))}
      </select>
    </label>
  );
}

import { useMemo, useState } from "react";
import { Filter, Search, Settings2, SlidersHorizontal } from "lucide-react";

import { ToolActionEditor } from "@/components/tools/ToolActionEditor";
import { ToolCatalogList } from "@/components/tools/ToolCatalogList";
import { ToolConfigSummary } from "@/components/tools/ToolConfigSummary";
import { Button } from "@/components/ui/Button";
import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
import { createDefaultToolConfig, toolConfigChanged, validateToolConfig } from "@/lib/tool-config";
import { cn } from "@/lib/utils";
import { useToolConfigStore } from "@/stores/tool-config";
import type { ToolFamily } from "@/types/tool-config";

const families: Array<"all" | ToolFamily> = [
  "all",
  "case",
  "device",
  "frida",
  "reverse",
  "network",
  "evidence",
  "shell",
  "web",
  "subagent",
];

export function ToolsView(): JSX.Element {
  const draft = useToolConfigStore((state) => state.draft);
  const updateAction = useToolConfigStore((state) => state.updateAction);
  const resetDraft = useToolConfigStore((state) => state.resetDraft);
  const saveDraft = useToolConfigStore((state) => state.saveDraft);
  const [selectedActionId, setSelectedActionId] = useState<string | null>(
    draft.actions[0]?.id ?? null,
  );
  const [family, setFamily] = useState<"all" | ToolFamily>("all");
  const [search, setSearch] = useState("");

  const baseline = useMemo(() => createDefaultToolConfig(), []);
  const issues = useMemo(() => validateToolConfig(draft), [draft]);
  const changed = toolConfigChanged(draft, baseline);
  const filtered = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return draft.actions.filter((action) => {
      const matchesFamily = family === "all" || action.tool === family;
      const matchesSearch =
        needle.length === 0 ||
        action.id.toLowerCase().includes(needle) ||
        action.arguments_model.toLowerCase().includes(needle);
      return matchesFamily && matchesSearch;
    });
  }, [draft.actions, family, search]);

  const selected =
    draft.actions.find((action) => action.id === selectedActionId) ?? filtered[0] ?? draft.actions[0];
  const enabled = draft.actions.filter((action) => action.enabled).length;

  const exportDraft = (): void => {
    const blob = new Blob([JSON.stringify(draft, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = `cobble-tools-draft-${new Date().toISOString().slice(0, 10)}.json`;
    link.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-background">
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-3">
        <Settings2 className="h-4 w-4 text-primary" />
        <span className="text-sm font-semibold">工具与手段配置</span>
        <StatusPill tone="warning">后端 contract 未联调</StatusPill>
      </div>

      <div className="grid min-h-0 flex-1 grid-cols-1 overflow-hidden xl:grid-cols-[360px_minmax(0,1fr)]">
        <aside className="thin-scrollbar min-h-0 overflow-auto border-b border-border p-3 xl:border-b-0 xl:border-r">
          <ToolConfigSummary
            total={draft.actions.length}
            enabled={enabled}
            changed={changed}
            updatedAt={draft.updated_at}
            issues={issues}
            onSave={saveDraft}
            onReset={resetDraft}
            onExport={exportDraft}
          />

          <div className="mt-3 flex flex-col gap-2">
            <div className="flex items-center gap-2 rounded-md border border-input bg-card px-2 py-1.5">
              <Search className="h-3.5 w-3.5 text-muted-foreground" />
              <input
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                className="h-6 min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-muted-foreground"
                placeholder="搜索 action / arguments model"
              />
            </div>
            <div className="flex flex-wrap gap-1">
              {families.map((item) => (
                <Button
                  key={item}
                  size="sm"
                  variant={family === item ? "secondary" : "ghost"}
                  onClick={() => setFamily(item)}
                  className={cn("h-7 px-2 text-[11px]", family === item && "text-foreground")}
                >
                  {item === "all" ? <Filter className="h-3 w-3" /> : null}
                  {item}
                </Button>
              ))}
            </div>
          </div>

          <div className="mt-3">
            {filtered.length > 0 ? (
              <ToolCatalogList
                actions={filtered}
                selectedActionId={selected?.id ?? null}
                issues={issues}
                onSelect={setSelectedActionId}
                onToggle={(actionId, enabledValue) =>
                  updateAction(actionId, { enabled: enabledValue })
                }
              />
            ) : (
              <EmptyState
                icon={SlidersHorizontal}
                title="没有匹配的 action"
                description="调整工具族过滤或搜索条件。"
              />
            )}
          </div>
        </aside>

        <section className="thin-scrollbar min-h-0 overflow-auto p-3">
          {selected ? (
            <div className="flex flex-col gap-3">
              <ToolActionEditor
                key={selected.id}
                action={selected}
                draft={draft}
                issues={issues}
                onUpdate={(patch) => updateAction(selected.id, patch)}
                onSave={saveDraft}
              />
              <ContractNote />
            </div>
          ) : (
            <EmptyState
              icon={Settings2}
              title="工具目录为空"
              description="恢复默认快照后配置 case、device、frida、reverse、network、evidence、shell、web 和 subagent action。"
            />
          )}
        </section>
      </div>
    </div>
  );
}

function ContractNote(): JSX.Element {
  return (
    <section className="rounded-lg border border-border bg-card p-3">
      <div className="text-sm font-semibold">后端接入约定</div>
      <ul className="mt-2 space-y-1 text-xs leading-relaxed text-muted-foreground">
        <li>配置只能经 SettingsStore 持久化，前端不会直接读写 `tools.yaml` 或 lock 文件。</li>
        <li>external_process 必须来自 allowlist，运行时做根目录约束和路径逃逸检查。</li>
        <li>writer action 保持 R2/R3 和审批，不能通过前端关闭审批。</li>
        <li>真实工具启用前必须精确锁版本、可执行文件 hash 和运行环境 profile。</li>
      </ul>
    </section>
  );
}

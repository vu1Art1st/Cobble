import { useState } from "react";
import { PageHeader, Notice } from "@/components/workbench/Primitives";
import { ToolsView } from "@/views/workbench/ConfigurationViews";
import { AgentToolsView } from "@/views/workbench/AgentAdminViews";
import type { WorkbenchData } from "@/lib/workbench-types";
import type { GlobalAuditDto, McpToolCallRequest, McpToolDecisionDto, ToolCallResultDto, ToolDefinitionDto } from "@/lib/workbench/contracts";
import { t } from "@/i18n";

type Tab = "agent" | "legacy";

/** One Tools entry: core Agent tools/custom tools/catalog plus a clearly
 * labeled legacy BFF tool-broker section (compatibility only, no double write). */
export function ToolsHubView({
  alias,
  data,
  listToolDefinitions,
  getMcpTool,
  decideMcpTool,
  callMcpTool,
  getGlobalAudit,
  focusRunId,
  onClearFocus,
  onChanged,
}: {
  alias: "tools" | "agent-tools";
  data: WorkbenchData;
  listToolDefinitions: (signal?: AbortSignal) => Promise<ToolDefinitionDto[]>;
  getMcpTool: (definitionId: string, signal?: AbortSignal) => Promise<McpToolDecisionDto>;
  decideMcpTool: (definitionId: string, decision: "approved" | "rejected", reason: string, etag: string, idempotencyKey: string) => Promise<McpToolDecisionDto>;
  callMcpTool: (request: McpToolCallRequest, idempotencyKey: string) => Promise<ToolCallResultDto>;
  getGlobalAudit: (signal?: AbortSignal) => Promise<GlobalAuditDto>;
  focusRunId: string;
  onClearFocus: () => void;
  onChanged: () => Promise<void>;
}): JSX.Element {
  const [tab, setTab] = useState<Tab>("agent");
  return (
    <div className="page" data-testid={alias === "agent-tools" ? "page-agent-tools" : "page-tools"}>
      <PageHeader title={t("nav.tools")} description={t("admin.tools.description")} />
      <Notice>{t("tools.mergeHint")}</Notice>
      <div className="settings-nav" role="tablist" aria-label={t("nav.tools")}>
        <button type="button" role="tab" aria-selected={tab === "agent"} data-testid="tools-tab-agent" className={tab === "agent" ? "active" : undefined} onClick={() => setTab("agent")}>{t("tools.tab.agent")}</button>
        <button type="button" role="tab" aria-selected={tab === "legacy"} data-testid="tools-tab-legacy" className={tab === "legacy" ? "active" : undefined} onClick={() => setTab("legacy")}>{t("tools.tab.legacy")}</button>
      </div>
      {tab === "agent" ? (
        <section data-testid="tools-agent-section">
          <AgentToolsView embedded />
        </section>
      ) : (
        <section data-testid="tools-legacy-tab">
          <Notice testId="tools-legacy-deprecated">{t("tools.legacyMcpDeprecated")}</Notice>
          <ToolsView
            embedded
            data={data}
            listToolDefinitions={listToolDefinitions}
            getMcpTool={getMcpTool}
            decideMcpTool={decideMcpTool}
            callMcpTool={callMcpTool}
            getGlobalAudit={getGlobalAudit}
            focusRunId={focusRunId}
            onClearFocus={onClearFocus}
            onChanged={onChanged}
          />
        </section>
      )}
    </div>
  );
}

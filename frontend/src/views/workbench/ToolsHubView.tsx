import { PageHeader, Notice } from "@/components/workbench/Primitives";
import { AgentToolsView } from "@/views/workbench/AgentAdminViews";
import { t } from "@/i18n";

/** One Tools entry: core Agent tools, custom tools and the tool catalog.
 * Legacy BFF ToolBroker/MCP review surfaces were removed in phase 5; old BFF
 * rows remain readable for legacy tasks/reports only. The old `#agent-tools`
 * deep-link alias was removed with the same cleanup. */
export function ToolsHubView(): JSX.Element {
  return (
    <div className="page" data-testid="page-tools">
      <PageHeader title={t("nav.tools")} description={t("admin.tools.description")} />
      <Notice>{t("tools.mergeHint")}</Notice>
      <section data-testid="tools-agent-section">
        <AgentToolsView embedded />
      </section>
    </div>
  );
}

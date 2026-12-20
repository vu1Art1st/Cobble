import { Button } from "@/components/ui/Button";
import { PageHeader } from "@/components/workbench/Primitives";
import { AgentsView } from "@/views/workbench/ConfigurationViews";
import type { ConfigLifecycle } from "@/views/workbench/ConfigurationViews";
import type { AgentProfile, WorkbenchData, Route } from "@/lib/workbench-types";
import { t } from "@/i18n";

/** Legacy BFF AgentProfile editor. Kept out of the main navigation and clearly
 * labeled as the old task/report path so it cannot be confused with core's
 * four native Agent roles. */
export function LegacyAgentsView({
  data,
  saveAgent,
  lifecycle,
  navigate,
}: {
  data: WorkbenchData;
  saveAgent: (agent: AgentProfile, requestKey?: string) => Promise<{ id: string }>;
  lifecycle: ConfigLifecycle;
  navigate: (route: Route) => void;
}): JSX.Element {
  return (
    <div className="page" data-testid="page-legacy-agents">
      <PageHeader
        title={t("legacyAgents.title")}
        description={t("legacyAgents.description")}
        action={<Button size="sm" onClick={() => navigate("agents")}>{t("legacyAgents.openCore")}</Button>}
      />
      <AgentsView embedded data={data} saveAgent={saveAgent} lifecycle={lifecycle} />
    </div>
  );
}

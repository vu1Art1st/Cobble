import { Button } from "@/components/ui/Button";
import { Notice, PageHeader } from "@/components/workbench/Primitives";
import type { WorkbenchData, Route } from "@/lib/workbench-types";
import { t } from "@/i18n";

/** Read-only legacy BFF AgentProfile list. Phase 5 removed the BFF write APIs;
 * these rows remain visible for old tasks/reports only. New work uses core's
 * four native Agent roles. */
export function LegacyAgentsView({
  data,
  navigate,
}: {
  data: WorkbenchData;
  navigate: (route: Route) => void;
}): JSX.Element {
  return (
    <div className="page" data-testid="page-legacy-agents">
      <PageHeader
        title={t("legacyAgents.title")}
        description={t("legacyAgents.description")}
        action={<Button size="sm" onClick={() => navigate("agents")}>{t("legacyAgents.openCore")}</Button>}
      />
      <Notice testId="legacy-agents-readonly">{t("modelsCore.legacyAgentsReadonly")}</Notice>
      {data.agents.length === 0 ? <p className="muted-copy">{t("common.none")}</p> : (
        <table className="data-table" data-testid="legacy-agents-table">
          <thead><tr><th>{t("models.field.name")}</th><th>{t("modelsCore.role")}</th><th>{t("modelsCore.roleModel")}</th><th>{t("modelsCore.role")}</th></tr></thead>
          <tbody>{data.agents.map(agent => (
            <tr key={agent.id}>
              <td>{agent.name}</td>
              <td>{agent.role}</td>
              <td><code>{agent.modelId}</code></td>
              <td>{agent.id}</td>
            </tr>
          ))}</tbody>
        </table>
      )}
    </div>
  );
}

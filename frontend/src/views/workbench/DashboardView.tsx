import { ArrowRight, Clock3, Coins, Database, MessageSquare, ShieldAlert, ShieldCheck, Wrench } from "lucide-react";
import type { Route, WorkbenchData } from "@/lib/workbench-types";
import { Empty, formatTokens, Notice, PageHeader, Status } from "@/components/workbench/Primitives";
import { enumLabel, t } from "@/i18n";

export function DashboardView({ data, navigate }: { data: WorkbenchData; navigate: (r: Route) => void; selectSession: (id: string) => void }) {
  const summary = data.dashboard;
  return (
    <div className="page">
      <PageHeader testId="page-overview" title={t("dashboard.title")} description={t("dashboard.description")} />
      {!summary && <Notice>{t("dashboard.noAggregation")}</Notice>}
      <section className="metric-grid">
        <button className="metric" data-testid="dashboard-metric-tasks" onClick={() => navigate("tasks")}><span className="metric-icon blue"><Clock3 size={18} /></span><div><span>{t("dashboard.activeTasks")}</span><strong>{summary?.active_task_count ?? "-"}</strong><small>{t("dashboard.failedCount", { count: summary?.failed_task_count ?? 0 })}</small></div></button>
        <button className="metric" data-testid="dashboard-metric-approvals" onClick={() => navigate("conversations")}><span className="metric-icon amber"><ShieldAlert size={18} /></span><div><span>{t("dashboard.pendingApprovals")}</span><strong>{summary?.pending_approval_count ?? "-"}</strong><small>{t("dashboard.humanDecisionRequired")}</small></div></button>
        <button className="metric" data-testid="dashboard-metric-challenges" onClick={() => navigate("challenges")}><span className="metric-icon blue"><ShieldCheck size={18} /></span><div><span>{t("dashboard.challenges")}</span><strong>{summary?.challenge_count ?? "-"}</strong><small>{summary ? t("dashboard.solvedProjects", { solved: summary.solved_challenge_count, projects: summary.project_count }) : t("dashboard.projectionUnavailable")}</small></div></button>
        <div className="metric" data-testid="dashboard-metric-tokens"><span className="metric-icon green"><Coins size={18} /></span><div><span>{t("dashboard.tokenUsage")}</span><strong>{summary ? formatTokens(summary.total_tokens) : "-"}</strong><small>{t("dashboard.authoritativeUsage")}</small></div></div>
        <div className="metric" data-testid="dashboard-metric-cache"><span className="metric-icon violet"><Database size={18} /></span><div><span>{t("dashboard.cacheReadTokens")}</span><strong>{summary ? formatTokens(summary.cache_read_tokens) : "-"}</strong><small>{t("dashboard.hitRateNotProvided")}</small></div></div>
        <button className="metric" data-testid="dashboard-metric-tools" onClick={() => navigate("tools")}><span className="metric-icon green"><Wrench size={18} /></span><div><span>{t("dashboard.toolRuns")}</span><strong>{summary?.tool_run_count ?? "-"}</strong><small>{t("dashboard.successRateNotProjected")}</small></div></button>
      </section>
      <div className="dashboard-grid">
        <section className="section-block">
          <div className="section-heading"><div><h2>{t("dashboard.recentTasks")}</h2><p>{t("dashboard.recentTasksSubtitle")}</p></div><button className="text-button" onClick={() => navigate("tasks")}>{t("dashboard.viewAll")}<ArrowRight size={14} /></button></div>
          {data.tasks.slice(0, 4).map(task => <div className="compact-task" key={task.id} data-testid={`dashboard-task-${task.id}`}><span className="task-symbol"><MessageSquare size={18} /></span><span className="task-copy"><strong>{task.goal}</strong><small>{task.id}</small></span><span className="task-state"><Status value={task.status} /><small>{task.updatedAt}</small></span></div>)}
          {data.tasks.length === 0 && <Empty title={t("dashboard.noTasks")} detail={t("dashboard.noTasksDetail")} />}
        </section>
        <section className="section-block activity-panel">
          <div className="section-heading"><div><h2>{t("dashboard.recentOutput")}</h2><p>{t("dashboard.recentOutputSubtitle")}</p></div></div>
          {data.reports.slice(0, 3).map(report => <button key={report.id} data-testid={`dashboard-report-${report.id}`} onClick={() => navigate("reports")}><Database size={16} /><span><strong>{report.title}</strong><small>{t("dashboard.reportMeta", { id: report.id, status: enumLabel(report.status) })}</small></span></button>)}
          {data.reports.length === 0 && <Empty title={t("dashboard.noRecentReports")} detail={t("dashboard.noRecentReportsDetail")} />}
        </section>
      </div>
    </div>
  );
}

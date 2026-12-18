import { ArrowLeft, ArrowRight, CirclePause, CirclePlay, CircleStop, RotateCcw, Search, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Empty, formatTokens, Notice, PageHeader, Status } from "@/components/workbench/Primitives";
import { enumLabel, t } from "@/i18n";
import { listTaskIntents, type TaskIntentDto } from "@/lib/workbench/tasks";
import type { Task, WorkbenchData } from "@/lib/workbench-types";

export type TaskControlAction = "pause" | "resume" | "cancel" | "retry";
type DetailTab = "overview" | "conversation" | "intents" | "evidence" | "reports";

/**
 * Task control is driven by the flags the backend returns for this task, not by
 * its status string: `can_pause` and friends are the backend's own answer about
 * what the current state permits, so a control is offered exactly when it will
 * work and the reason a task cannot be steered is never guessed here.
 */
export function TasksView({ data, selectSession, taskControl, pending, error }: { data: WorkbenchData; selectSession: (id: string) => void; taskControl: (id: string, action: TaskControlAction) => Promise<void>; pending: string; error: unknown }) {
  const [q, setQ] = useState("");
  const [status, setStatus] = useState("all");
  const [page, setPage] = useState(0);
  const [selectedTaskId, setSelectedTaskId] = useState("");
  const [tab, setTab] = useState<DetailTab>("overview");
  const [intents, setIntents] = useState<TaskIntentDto[] | null>(null);
  const [intentsError, setIntentsError] = useState<unknown>(null);
  const rows = data.tasks.filter(task => (status === "all" || task.status === status) && `${task.goal} ${task.id}`.toLowerCase().includes(q.toLowerCase()));
  const visible = rows.slice(page * 4, page * 4 + 4);
  const selected = data.tasks.find(task => task.id === selectedTaskId) ?? null;
  const capability = data.capabilities.find(item => item.key === "task.control");
  useEffect(() => {
    if (!selected || tab !== "intents") return undefined;
    const controller = new AbortController();
    setIntents(null); setIntentsError(null);
    void listTaskIntents(selected.id, controller.signal).then(value => { if (!controller.signal.aborted) setIntents(value); }).catch(cause => { if (!controller.signal.aborted) setIntentsError(cause); });
    return () => controller.abort();
  }, [selectedTaskId, tab, selected?.id]);
  const control = (task: Task) => [
    { action: "pause" as const, label: t("tasks.pause"), icon: CirclePause, allowed: task.canPause },
    { action: "resume" as const, label: t("tasks.resume"), icon: CirclePlay, allowed: task.canResume },
    { action: "cancel" as const, label: t("tasks.cancel"), icon: CircleStop, allowed: task.canCancel },
    { action: "retry" as const, label: t("tasks.retry"), icon: RotateCcw, allowed: task.canRetry },
  ];
  const controlTitle = (task: Task, label: string, allowed: boolean) => task.canPauseKnown ? (allowed ? label : t("tasks.notPermitted", { label, status: enumLabel(task.status) })) : t("tasks.flagsMissing");
  const controls = (task: Task) => (
    <div className="row-actions">
      {control(task).map(item => {
        const Icon = item.icon;
        const busy = pending === `${task.id}:${item.action}`;
        return <Button key={item.action} data-testid={`task-control-${task.id}-${item.action}`} size="icon-sm" variant="ghost" disabled={!item.allowed || !task.canPauseKnown || busy} aria-label={t("tasks.controlAria", { label: item.label, id: task.id })} title={controlTitle(task, item.label, item.allowed)} onClick={() => void taskControl(task.id, item.action)}><Icon size={15} /></Button>;
      })}
    </div>
  );
  const sessionList = selected ? data.sessions.filter(session => session.taskId === selected.id) : [];
  const evidenceList = selected ? data.evidence.filter(item => item.caseId === selected.caseId) : [];
  const reportList = selected ? data.reports.filter(report => report.taskId === selected.id) : [];
  const tabs: DetailTab[] = ["overview", "conversation", "intents", "evidence", "reports"];
  const tabLabel = (value: DetailTab) => value === "overview" ? t("tasks.detail.tab.overview") : value === "conversation" ? t("tasks.detail.tab.conversation") : value === "intents" ? t("tasks.detail.tab.intents") : value === "evidence" ? t("tasks.detail.tab.evidence") : t("tasks.detail.tab.reports");
  return (
    <div className="page">
      <PageHeader testId="page-tasks" title={t("tasks.title")} description={t("tasks.description")} />
      {capability && !capability.available && <Notice tone="error">{t("tasks.controlBlocked", { reason: capability.reason, endpoint: capability.endpoint })}{capability.requestId ? t("tasks.controlBlockedRequest", { base: "", requestId: capability.requestId }) : ""}</Notice>}
      {error !== null && error !== undefined && <ErrorNotice error={error} />}
      <div className="table-toolbar">
        <div className="filter-search"><Search size={16} /><input data-testid="task-search" aria-label={t("tasks.searchAria")} placeholder={t("tasks.searchPlaceholder")} value={q} onChange={e => { setQ(e.target.value); setPage(0); }} /></div>
        <select data-testid="task-status-filter" aria-label={t("tasks.filterAria")} value={status} onChange={e => { setStatus(e.target.value); setPage(0); }}>
          <option value="all">{t("tasks.allStatuses")}</option>
          {["created", "planning", "dispatching", "executing", "checkpointing", "reporting", "waiting_approval", "done", "paused", "failed", "cancelled", "interrupted"].map(x => <option key={x} value={x}>{enumLabel(x)}</option>)}
        </select>
        <span className="toolbar-count">{t("tasks.count", { count: rows.length })}</span>
      </div>
      <div className="data-table-wrap">
        <table className="data-table">
          <thead><tr><th>{t("tasks.col.task")}</th><th>{t("tasks.col.case")}</th><th>{t("tasks.col.status")}</th><th>{t("tasks.col.model")}</th><th>{t("tasks.col.turns")}</th><th>{t("tasks.col.tokens")}</th><th>{t("tasks.col.elapsed")}</th><th>{t("tasks.col.updated")}</th><th>{t("tasks.col.control")}</th></tr></thead>
          <tbody>
            {visible.map(task => (
              <tr key={task.id} data-testid={`task-row-${task.id}`}>
                <td><button className="text-button" data-testid={`task-open-${task.id}`} aria-label={t("tasks.detail.open", { goal: task.goal })} onClick={() => { setSelectedTaskId(task.id); setTab("overview"); }}><strong>{task.goal}</strong></button><span className="table-secondary">{task.id} · {task.sessionId || t("tasks.noSessionBound")}</span></td>
                <td>{data.challenges.find(c => c.id === task.challengeId)?.title ?? task.caseId}</td>
                <td><Status value={task.status} />{task.lastTurnStatus && <span className="table-secondary">{t("tasks.lastTurn", { status: enumLabel(task.lastTurnStatus) })}</span>}{task.error && <span className="table-secondary">{String(task.error)}</span>}</td>
                <td>{task.model}</td>
                <td>{task.turns === null ? t("tasks.noSessionBoundShort") : task.lastTurnStatus ? `${t("tasks.turnCount", { count: task.turns })} · ${enumLabel(task.lastTurnStatus)}` : t("tasks.turnCount", { count: task.turns })}</td>
                <td>{task.tokens === null ? t("tasks.noUsageReported") : formatTokens(task.tokens)}</td>
                <td>{task.duration}</td>
                <td>{task.updatedAt}</td>
                <td>{controls(task)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {visible.length === 0 && <Empty title={t("tasks.noMatch")} detail={t("tasks.noMatchDetail")} />}
      </div>
      <div className="pagination">
        <span>{t("tasks.showing", { visible: visible.length, total: rows.length })}</span>
        <div>
          <Button data-testid="tasks-prev" variant="outline" size="sm" disabled={page === 0} onClick={() => setPage(page - 1)}><ArrowLeft size={14} />{t("common.previous")}</Button>
          <Button data-testid="tasks-next" variant="outline" size="sm" disabled={(page + 1) * 4 >= rows.length} onClick={() => setPage(page + 1)}>{t("common.next")}<ArrowRight size={14} /></Button>
        </div>
      </div>
      {selected && (
        <section className="panel task-detail" data-testid="task-detail">
          <div className="section-heading"><div><h3>{t("tasks.detail.title")}</h3><p>{selected.id}</p></div><Button data-testid="task-detail-close" variant="ghost" size="icon-sm" aria-label={t("tasks.detail.close")} onClick={() => setSelectedTaskId("")}><X size={16} /></Button></div>
          <div className="segmented-control">
            {tabs.map(value => <button key={value} data-testid={`task-tab-${value}`} className={tab === value ? "active" : ""} onClick={() => setTab(value)}>{tabLabel(value)}</button>)}
          </div>
          {tab === "overview" && (
            <div className="task-detail-overview">
              <table className="data-table"><tbody>
                <tr><th>{t("tasks.detail.goal")}</th><td>{selected.goal}</td></tr>
                <tr><th>{t("tasks.detail.taskId")}</th><td><code>{selected.id}</code></td></tr>
                <tr><th>{t("tasks.detail.caseId")}</th><td><code>{selected.caseId}</code></td></tr>
                <tr><th>{t("tasks.col.status")}</th><td><Status value={selected.status} /></td></tr>
                <tr><th>{t("tasks.detail.model")}</th><td>{selected.model}</td></tr>
                <tr><th>{t("tasks.detail.tokens")}</th><td>{selected.tokens === null ? t("tasks.noUsageReported") : formatTokens(selected.tokens)}</td></tr>
                <tr><th>{t("tasks.detail.updated")}</th><td>{selected.updatedAt}</td></tr>
                <tr><th>{t("tasks.detail.controls")}</th><td>{controls(selected)}</td></tr>
              </tbody></table>
            </div>
          )}
          {tab === "conversation" && (
            <div className="task-detail-conversation">
              {sessionList.length === 0 ? <Empty title={t("conversations.noSessions")} detail={t("tasks.detail.noSession")} /> : sessionList.map(session => (
                <button key={session.id} className="context-link" onClick={() => selectSession(session.id)}><span><strong>{session.title}</strong><small>{session.updatedAt} · {enumLabel(session.status)} · {session.model}</small></span><span className="text-button">{t("tasks.detail.openConversation")}</span></button>
              ))}
            </div>
          )}
          {tab === "intents" && (
            <div className="task-detail-intents">
              <p className="muted-copy">{t("tasks.detail.intentsNote")}</p>
              {intentsError !== null && intentsError !== undefined && <ErrorNotice error={intentsError} />}
              {intents === null && intentsError === null ? <p className="muted-copy">{t("common.loading")}</p> : intents && intents.length === 0 ? <Empty title={t("tasks.detail.noIntents")} detail={t("tasks.detail.intentsNote")} /> : intents && (
                <div className="data-table-wrap">
                  <table className="data-table"><thead><tr><th>{t("tasks.detail.col.sequence")}</th><th>{t("tasks.detail.col.tool")}</th><th>{t("tasks.detail.col.action")}</th><th>{t("tasks.detail.col.status")}</th><th>{t("tasks.detail.col.reason")}</th><th>{t("tasks.detail.col.summary")}</th></tr></thead>
                    <tbody>{intents.map(intent => <tr key={intent.id}><td>{intent.sequence}</td><td>{intent.tool}</td><td>{intent.action}</td><td><Status value={intent.status} /></td><td>{intent.reason}</td><td>{intent.worker_summary ?? intent.error_code ?? t("common.none")}</td></tr>)}</tbody>
                  </table>
                </div>
              )}
            </div>
          )}
          {tab === "evidence" && (
            <div className="task-detail-evidence">
              {evidenceList.length === 0 ? <Empty title={t("evidence.noMatch")} detail={t("tasks.detail.noEvidence")} /> : evidenceList.map(item => <div key={item.id} className="panel"><strong>{item.title}</strong><p className="muted-copy">{item.summary}</p><Status value={item.confidence} /></div>)}
            </div>
          )}
          {tab === "reports" && (
            <div className="task-detail-reports">
              {reportList.length === 0 ? <Empty title={t("reports.noReports")} detail={t("tasks.detail.noReports")} /> : reportList.map(report => <div key={report.id} className="panel"><strong>{report.title}</strong><p className="muted-copy">{report.id} · {report.updatedAt}</p><Status value={report.status} /></div>)}
            </div>
          )}
        </section>
      )}
    </div>
  );
}

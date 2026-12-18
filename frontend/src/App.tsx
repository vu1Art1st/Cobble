import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { WorkbenchShell } from "@/app/WorkbenchShell";
import { ErrorState, Loading, Notice } from "@/components/workbench/Primitives";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { NewConversationDialog } from "@/components/workbench/NewConversationDialog";
import { errorText, workbenchApi } from "@/lib/workbench-api";
import type { Approval, LeaseObservation, Route } from "@/lib/workbench-types";
import { ChallengesView } from "@/views/workbench/ChallengesView";
import { GraphView } from "@/views/workbench/GraphView";
import { ConversationsView } from "@/views/workbench/ConversationsView";
import { DashboardView } from "@/views/workbench/DashboardView";
import { EvidenceBrowser } from "@/views/workbench/EvidenceBrowser";
import { ReportsView } from "@/views/workbench/ReportsView";
import { TasksView } from "@/views/workbench/TasksView";
import { AgentsView, McpView, ModelsView, ToolsView } from "@/views/workbench/ConfigurationViews";
import { deleteProfile as deleteAgentProfile, listVersions as listAgentVersions, rollbackProfile as rollbackAgentProfile } from "@/lib/workbench/agents";
import { deleteProfile as deleteMcpServer, listVersions as listMcpVersions, rollbackProfile as rollbackMcpServer } from "@/lib/workbench/mcp";
import { deleteProfile as deleteModelProfile, listVersions as listModelVersions, rollbackProfile as rollbackModelProfile } from "@/lib/workbench/models";
import { SettingsView } from "@/views/workbench/SettingsView";
import type { TaskControlAction } from "@/views/workbench/TasksView";
import { t } from "@/i18n";

const routes: Route[] = ["overview", "conversations", "tasks", "challenges", "graph", "reports", "evidence", "tools", "models", "mcp", "agents", "settings"];
function currentRoute(): Route { const value = window.location.hash.slice(1).split("/")[0] as Route; return routes.includes(value) ? value : "conversations"; }
/** The hash can carry the open Session, so a reload restores the transcript. */
function currentSession(): string { const parts = window.location.hash.slice(1).split("/"); return parts[0] === "conversations" && parts[1] ? decodeURIComponent(parts[1]) : ""; }

export function App(): JSX.Element {
  const [route, setRoute] = useState<Route>(currentRoute);
  const [sessionId, setSessionId] = useState(currentSession);
  const [evidenceId, setEvidenceId] = useState("");
  const [reportId, setReportId] = useState("");
  const [projectId, setProjectId] = useState("");
  const [actionError, setActionError] = useState<unknown>(null);
  const [controlError, setControlError] = useState<unknown>(null);
  const [controlPending, setControlPending] = useState("");
  const [streamState, setStreamState] = useState("connecting");
  const [newConversationOpen, setNewConversationOpen] = useState(false);
  const [newTaskId, setNewTaskId] = useState("");
  const [focusToolRun, setFocusToolRun] = useState("");
  /** Lease transitions observed on the durable stream, per report. */
  const [leaseEvents, setLeaseEvents] = useState<Record<string, LeaseObservation>>({});
  const { data, isLoading, error, refetch } = useQuery({ queryKey: ["workbench"], queryFn: ({ signal }) => workbenchApi.load(signal), retry: 1 });
  const pendingCaseKey = [...new Set(data?.reports.filter(report => report.status === "queued" || report.status === "running").map(report => report.caseId) ?? [])].sort().join("|");
  useEffect(() => { const listener = () => { setRoute(currentRoute()); const fromHash = currentSession(); if (fromHash) setSessionId(fromHash); }; window.addEventListener("hashchange", listener); return () => window.removeEventListener("hashchange", listener); }, []);
  useEffect(() => {
    const controllers: AbortController[] = [];
    const globalController = new AbortController();
    const observe = (event: { type: string; subject?: { type: string; id: string }; data?: Record<string, unknown> }) => {
      // A lease event names its holder. It is the only lease fact the backend emits
      // (there is no lease read route), so it is recorded as observed rather than
      // guessed into a "current holder" claim.
      if (!event.type.startsWith("report.lease_")) return;
      const reportId = typeof event.data?.report_id === "string" ? event.data.report_id : event.subject?.type === "report" ? event.subject.id : null;
      if (!reportId) return;
      const kind = event.type === "report.lease_taken_over" ? "taken_over" : event.type === "report.lease_reclaimed" ? "reclaimed" : "lost";
      setLeaseEvents(current => ({
        ...current,
        [reportId]: {
          kind,
          holder: typeof event.data?.holder === "string" ? event.data.holder : "not reported",
          displacedAttempt: typeof event.data?.displaced_attempt === "number" ? event.data.displaced_attempt : null,
          observedAt: new Date().toISOString(),
        },
      }));
    };
    const stopGlobal = workbenchApi.subscribe(() => void refetch(), setStreamState, globalController.signal, undefined, observe);
    const caseStops = (pendingCaseKey ? pendingCaseKey.split("|") : []).map(caseId => {
      const controller = new AbortController();
      controllers.push(controller);
      return workbenchApi.subscribe(() => void refetch(), () => undefined, controller.signal, { kind: "case", id: caseId });
    });
    return () => { stopGlobal(); globalController.abort(); caseStops.forEach(stop => stop()); controllers.forEach(controller => controller.abort()); };
  }, [refetch, pendingCaseKey]);
  const navigate = (next: Route) => { window.location.hash = next; setRoute(next); };
  const selectSession = (id: string) => { setSessionId(id); window.location.hash = `conversations/${encodeURIComponent(id)}`; setRoute("conversations"); };
  const selectEvidence = (id: string) => { setEvidenceId(id); navigate("evidence"); };
  const selectReport = (id: string) => { setReportId(id); navigate("reports"); };
  /** Jumping from a turn to its tool run focuses that run instead of the whole page. */
  const selectToolRun = (id: string) => { setFocusToolRun(id); navigate("tools"); };
  const update = async (operation: () => Promise<unknown>) => { setActionError(null); try { await operation(); await refetch(); } catch (cause) { setActionError(cause); throw cause; } };
  const modelLifecycle = { listVersions: listModelVersions, deleteProfile: deleteModelProfile, rollbackProfile: rollbackModelProfile, reload: async () => { await refetch(); } };
  const mcpLifecycle = { listVersions: listMcpVersions, deleteProfile: deleteMcpServer, rollbackProfile: rollbackMcpServer, reload: async () => { await refetch(); } };
  const agentLifecycle = { listVersions: listAgentVersions, deleteProfile: deleteAgentProfile, rollbackProfile: rollbackAgentProfile, reload: async () => { await refetch(); } };
  const renameSession = async (id: string, title: string, key: string) => { await workbenchApi.renameSession(id, title, key); await refetch(); };
  const decideApproval = async (approval: Approval, decision: "approved" | "rejected") => { try { await workbenchApi.decideApproval(approval, decision); await refetch(); } catch (cause) { setActionError(cause); } };
  const sendMessage = async (taskId: string, text: string, key: string, sessionId?: string) => { const turn = await workbenchApi.sendMessage(taskId, text, key, sessionId); await refetch(); if (turn.sessionId) { setSessionId(turn.sessionId); window.location.hash = `conversations/${encodeURIComponent(turn.sessionId)}`; } setNewTaskId(""); return turn; };
  const cancelTurn = async (turnId: string, key: string) => { const turn = await workbenchApi.cancelTurn(turnId, key); await refetch(); return turn; };
  const createConversation = async (caseId: string, goal: string, key: string) => { const task = await workbenchApi.createTask(caseId, goal, key); await refetch(); setSessionId(""); setNewTaskId(task.id); navigate("conversations"); return task; };
  if (isLoading || !data) return error ? <ErrorState error={error} retry={() => void refetch()} /> : <Loading />;
  // The project switcher scopes the projection to one core Project. Sessions and
  // tasks without a projected project stay visible rather than disappearing.
  const activeProject = data.projects.find(project => project.id === projectId) ?? data.projects[0];
  const scoped = activeProject ? { ...data, challenges: data.challenges.filter(c => c.projectId === activeProject.id), tasks: data.tasks.filter(t => t.projectId === activeProject.id), sessions: data.sessions.filter(s => s.projectId === activeProject.id), cases: data.cases.filter(c => c.projectId === activeProject.id) } : data;
  const newSession = () => setNewConversationOpen(true);
  let page: JSX.Element;
  switch (route) {
    case "overview": page = <DashboardView data={scoped} navigate={navigate} selectSession={selectSession} />; break;
    case "tasks": page = <TasksView data={scoped} selectSession={selectSession} pending={controlPending} error={controlError} taskControl={async (id: string, action: TaskControlAction) => { setControlError(null); setControlPending(`${id}:${action}`); try { await update(() => workbenchApi.taskControl(id, action, crypto.randomUUID())); } catch (cause) { setControlError(cause); } finally { setControlPending(""); } }} />; break;
    case "challenges": page = <ChallengesView data={scoped} selectSession={selectSession} newSession={setSessionId} importBundle={workbenchApi.importBundle} getFlagLedger={workbenchApi.getFlagLedger} createCandidate={workbenchApi.createCandidate} groundCandidate={workbenchApi.groundCandidate} rejectCandidate={workbenchApi.rejectCandidate} submitFlag={workbenchApi.submitFlag} reopenChallenge={workbenchApi.reopenChallenge} reload={async () => { await refetch(); }} />; break;
    case "graph": page = <GraphView data={scoped} navigate={navigate} />; break;
    case "reports": page = <ReportsView data={scoped} selectedId={reportId} selectReport={setReportId} selectEvidence={selectEvidence} selectSession={selectSession} retryReport={async (id, idempotencyKey) => update(() => workbenchApi.retryReport(id, idempotencyKey))} createReport={async (taskId, agentId, title, evidenceIds, idempotencyKey) => { const task = data.tasks.find(item => item.id === taskId); if (!task) throw new Error(t("app.taskNotFound")); const report = await workbenchApi.createReport(task.caseId, taskId, agentId, title, evidenceIds, idempotencyKey); await refetch(); return report.id; }} leaseEvents={leaseEvents} />; break;
    case "evidence": page = <EvidenceBrowser data={scoped} selectedId={evidenceId} selectEvidence={setEvidenceId} selectSession={selectSession} />; break;
    case "tools": page = <ToolsView data={scoped} listToolDefinitions={workbenchApi.listToolDefinitions} getMcpTool={workbenchApi.getMcpTool} decideMcpTool={workbenchApi.decideMcpTool} callMcpTool={workbenchApi.callMcpTool} getGlobalAudit={workbenchApi.getGlobalAudit} focusRunId={focusToolRun} onClearFocus={() => setFocusToolRun("")} onChanged={async () => { await refetch(); }} />; break;
    case "models": page = <ModelsView data={scoped} saveModel={async (model, key, requestKey) => { const saved = await workbenchApi.saveModel(model, key, requestKey); await refetch(); return saved; }} testModel={workbenchApi.testModel} discoverModels={workbenchApi.listProfileModels} lifecycle={modelLifecycle} resolveModel={workbenchApi.getModelResolution} saveProjectDefault={workbenchApi.saveProjectDefaultModel} saveTaskOverride={workbenchApi.putTaskModelOverride} clearTaskOverride={workbenchApi.deleteTaskModelOverride} saveSessionOverride={workbenchApi.putSessionModelOverride} clearSessionOverride={workbenchApi.deleteSessionModelOverride} />; break;
    case "mcp": page = <McpView data={scoped} saveMcp={async (server, requestKey) => { const saved = await workbenchApi.saveMcp(server, requestKey); await refetch(); return saved; }} discoverMcp={workbenchApi.discoverMcp} lifecycle={mcpLifecycle} />; break;
    case "agents": page = <AgentsView data={scoped} saveAgent={async (agent, requestKey) => { const saved = await workbenchApi.saveAgent(agent, requestKey); await refetch(); return saved; }} lifecycle={agentLifecycle} />; break;
    case "settings": page = <SettingsView data={scoped} settingsError={data.settingsError} save={async (values, expectedRevision, idempotencyKey) => { await update(() => workbenchApi.saveSettings(values, expectedRevision, idempotencyKey)); }} reload={async () => { await refetch(); }} />; break;
    default: page = <ConversationsView data={scoped} sessionId={sessionId} newTaskId={newTaskId} selectSession={setSessionId} newSession={newSession} navigate={navigate} selectToolRun={selectToolRun} listTurns={workbenchApi.listSessionTurns} listMessages={workbenchApi.listTurnMessages} sendMessage={sendMessage} cancelTurn={cancelTurn} renameSession={renameSession} decideApproval={decideApproval} resolveModel={workbenchApi.getModelResolution} saveSessionOverride={async (id, overrides, key) => { const result = await workbenchApi.putSessionModelOverride(id, overrides, key); await refetch(); return result; }} clearSessionOverride={async (id, key) => { await workbenchApi.deleteSessionModelOverride(id, key); await refetch(); }} />;
  }
  return (
    <WorkbenchShell route={route} data={scoped} navigate={navigate} newSession={newSession} projects={data.projects} activeProject={activeProject} onSelectProject={setProjectId}>
      {streamState === "polling" && <Notice>{t("app.streamUnavailable")}</Notice>}
      {actionError !== null && <ErrorNotice error={actionError} dismiss={() => setActionError(null)} />}
      {page}
      <NewConversationDialog open={newConversationOpen} cases={scoped.cases} challenges={scoped.challenges} projects={data.projects} activeProjectId={activeProject?.id ?? ""} onClose={() => setNewConversationOpen(false)} onCreate={createConversation} />
    </WorkbenchShell>
  );
}

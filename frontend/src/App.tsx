import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { WorkbenchShell } from "@/app/WorkbenchShell";
import { ErrorState, Loading, Notice } from "@/components/workbench/Primitives";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { BootSplash } from "@/components/workbench/BootSplash";
import { AgentChatView } from "@/views/workbench/AgentChatView";
import { errorText, workbenchApi } from "@/lib/workbench-api";
import type { Approval, LeaseObservation, Route, WorkbenchData } from "@/lib/workbench-types";
import { ChallengesView } from "@/views/workbench/ChallengesView";
import { GraphView } from "@/views/workbench/GraphView";
import { DashboardView } from "@/views/workbench/DashboardView";
import { EvidenceBrowser } from "@/views/workbench/EvidenceBrowser";
import { ReportsView } from "@/views/workbench/ReportsView";
import { TasksView } from "@/views/workbench/TasksView";
import { AgentsView, ModelsView } from "@/views/workbench/ConfigurationViews";
import { AgentAuditView, AgentMcpView, AgentSkillsView } from "@/views/workbench/AgentAdminViews";
import { RolesView } from "@/views/workbench/RolesView";
import { WorkspaceView } from "@/views/workbench/WorkspaceView";
import { ContestImportView } from "@/views/workbench/ContestImportView";
import { ToolsHubView } from "@/views/workbench/ToolsHubView";
import { LegacyAgentsView } from "@/views/workbench/LegacyAgentsView";
import { AuthView } from "@/views/auth/AuthView";
import { deleteProfile as deleteAgentProfile, listVersions as listAgentVersions, rollbackProfile as rollbackAgentProfile } from "@/lib/workbench/agents";
import { deleteProfile as deleteModelProfile, listVersions as listModelVersions, rollbackProfile as rollbackModelProfile } from "@/lib/workbench/models";
import { SettingsView } from "@/views/workbench/SettingsView";
import type { TaskControlAction } from "@/views/workbench/TasksView";
import { t } from "@/i18n";
import {
  AUTH_EXPIRED_EVENT,
  authApi,
  type AuthResult,
  type AuthStatus,
} from "@/lib/auth";
import { applyTheme, nextTheme, readTheme, saveTheme, watchSystemTheme, type ThemeMode } from "@/lib/theme";

const routes: Route[] = [
  "overview", "conversations", "tasks", "challenges", "contest-import", "graph", "reports", "evidence",
  "workspace", "tools", "agent-tools", "models", "mcp", "skills", "agents", "legacy-agents",
  "agent-settings", "settings", "audit", "login", "setup",
];
/** The native agent chat route renders without waiting for the legacy workbench projection. */
const EMPTY_WORKBENCH: WorkbenchData = { projects: [], cases: [], sessions: [], messages: [], tasks: [], challenges: [], reports: [], evidence: [], models: [], mcp: [], agents: [], tools: [], toolRuns: [], settings: null, dashboard: null, approvals: [], capabilities: [] };

function currentRoute(): Route {
  const raw = window.location.hash.slice(1).split("/")[0];
  if (raw === "chat") return "conversations";
  const value = raw as Route;
  return routes.includes(value) ? value : "conversations";
}
/** The hash can carry the open Session, so a reload restores the transcript. */
function currentSession(): string {
  const parts = window.location.hash.slice(1).split("/");
  return parts[0] === "conversations" && parts[1] ? decodeURIComponent(parts[1]) : "";
}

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
  const [draftRequest, setDraftRequest] = useState(0);
  const [newTaskId, setNewTaskId] = useState("");
  const [focusToolRun, setFocusToolRun] = useState("");
  /** Lease transitions observed on the durable stream, per report. */
  const [leaseEvents, setLeaseEvents] = useState<Record<string, LeaseObservation>>({});

  const [auth, setAuth] = useState<AuthStatus | null>(null);
  const [authError, setAuthError] = useState<unknown>(null);
  const [authNotice, setAuthNotice] = useState<string | null>(null);
  const [splashVisible, setSplashVisible] = useState(true);
  const [splashKey, setSplashKey] = useState(0);
  const [themeMode, setThemeMode] = useState<ThemeMode>(() => readTheme());
  const [updateBuild, setUpdateBuild] = useState<string | null>(null);
  const authRef = useRef<AuthStatus | null>(null);
  authRef.current = auth;

  const replaySplash = useCallback(() => {
    setSplashKey(key => key + 1);
    setSplashVisible(true);
  }, []);

  const refreshAuth = useCallback(async () => {
    try {
      const status = await authApi.status();
      setAuth(status);
      setAuthError(null);
      return status;
    } catch (cause) {
      setAuthError(cause);
      return null;
    }
  }, []);

  useEffect(() => {
    void refreshAuth();
  }, [refreshAuth]);

  useEffect(() => {
    const onExpired = () => {
      setAuth(current => (current ? { ...current, authenticated: false, username: null, csrf_token: null, session: null } : current));
      setAuthNotice(t("auth.sessionExpired"));
      if (window.location.hash !== "#login") window.location.hash = "login";
    };
    window.addEventListener(AUTH_EXPIRED_EVENT, onExpired);
    return () => window.removeEventListener(AUTH_EXPIRED_EVENT, onExpired);
  }, []);

  useEffect(() => {
    applyTheme(themeMode);
    saveTheme(themeMode);
    const stop = watchSystemTheme(() => {
      if (themeMode === "system") applyTheme("system");
    });
    return stop;
  }, [themeMode]);

  const authenticated = auth?.authenticated === true;

  // Update prompt: compare the build id advertised by the BFF with the one this
  // page loaded with. Drafts are persisted in localStorage and restored after
  // the operator chooses to reload.
  useEffect(() => {
    if (!authenticated || !auth?.build_id) return;
    let stopped = false;
    const check = async () => {
      if (stopped) return;
      try {
        const status = await authApi.status();
        if (!stopped && status.build_id && status.build_id !== auth.build_id) setUpdateBuild(status.build_id);
      } catch {
        // A transient status failure must not interrupt work.
      }
    };
    const timer = window.setInterval(() => void check(), 30_000);
    const onFocus = () => void check();
    const onVisibility = () => {
      if (document.visibilityState === "visible") void check();
    };
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      stopped = true;
      window.clearInterval(timer);
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [authenticated, auth?.build_id]);

  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ["workbench", auth?.username ?? "anonymous"],
    queryFn: ({ signal }) => workbenchApi.load(signal),
    retry: 1,
    enabled: authenticated,
  });
  const pendingCaseKey = [...new Set(data?.reports.filter(report => report.status === "queued" || report.status === "running").map(report => report.caseId) ?? [])].sort().join("|");
  useEffect(() => { const listener = () => { const nextRoute = currentRoute(); setRoute(nextRoute); if (nextRoute === "conversations") setSessionId(currentSession()); }; window.addEventListener("hashchange", listener); return () => window.removeEventListener("hashchange", listener); }, []);
  useEffect(() => {
    if (!authenticated) return;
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
  }, [refetch, pendingCaseKey, authenticated]);

  const navigate = (next: Route) => { window.location.hash = next; setRoute(next); };
  const selectSession = (id: string) => { setSessionId(id); window.location.hash = id ? `conversations/${encodeURIComponent(id)}` : "conversations"; setRoute("conversations"); };
  const selectEvidence = (id: string) => { setEvidenceId(id); navigate("evidence"); };
  const selectReport = (id: string) => { setReportId(id); navigate("reports"); };
  /** Jumping from a turn to its tool run focuses that run instead of the whole page. */
  const selectToolRun = (id: string) => { setFocusToolRun(id); navigate("tools"); };
  const update = async (operation: () => Promise<unknown>) => { setActionError(null); try { await operation(); await refetch(); } catch (cause) { setActionError(cause); throw cause; } };
  const modelLifecycle = { listVersions: listModelVersions, deleteProfile: deleteModelProfile, rollbackProfile: rollbackModelProfile, reload: async () => { await refetch(); } };
  const agentLifecycle = { listVersions: listAgentVersions, deleteProfile: deleteAgentProfile, rollbackProfile: rollbackAgentProfile, reload: async () => { await refetch(); } };
  const renameSession = async (id: string, title: string, key: string) => { await workbenchApi.renameSession(id, title, key); await refetch(); };
  const decideApproval = async (approval: Approval, decision: "approved" | "rejected") => { try { await workbenchApi.decideApproval(approval, decision); await refetch(); } catch (cause) { setActionError(cause); } };
  const sendMessage = async (taskId: string, text: string, key: string, sessionIdOverride?: string) => { const turn = await workbenchApi.sendMessage(taskId, text, key, sessionIdOverride); await refetch(); if (turn.sessionId) { setSessionId(turn.sessionId); window.location.hash = `conversations/${encodeURIComponent(turn.sessionId)}`; } setNewTaskId(""); return turn; };
  const cancelTurn = async (turnId: string, key: string) => { const turn = await workbenchApi.cancelTurn(turnId, key); await refetch(); return turn; };
  const createConversation = async (caseId: string, goal: string, key: string) => { const task = await workbenchApi.createTask(caseId, goal, key); await refetch(); setSessionId(""); setNewTaskId(task.id); navigate("conversations"); return task; };

  const handleAuthenticated = async (result?: AuthResult) => {
    setAuthNotice(null);
    const status = await refreshAuth();
    if (!status && result) {
      setAuth(current => current ?? {
        initialized: true, authenticated: true, username: result.username, auth_disabled: false,
        basic_auth_enabled: false, basic_auth_username: "", version: "", build_id: "", terms_version: "",
        csrf_token: result.csrf_token, session: result.session,
      });
    }
    replaySplash();
    const hashRoute = window.location.hash.slice(1).split("/")[0];
    if (!hashRoute || hashRoute === "login" || hashRoute === "setup") {
      window.location.hash = "conversations";
      setRoute("conversations");
    } else {
      setRoute(currentRoute());
    }
  };

  const handleLogout = async () => {
    try {
      await authApi.logout();
    } catch {
      // The local state is cleared regardless; the server-side session may
      // already be expired.
    }
    setAuth(current => current ? { ...current, authenticated: false, username: null, csrf_token: null, session: null } : current);
    setAuthNotice(t("auth.logoutDone"));
    setUpdateBuild(null);
    replaySplash();
    window.location.hash = "login";
    setRoute("login");
  };

  const splash = splashVisible ? <BootSplash key={splashKey} onDone={() => setSplashVisible(false)} /> : null;

  if (auth === null) {
    return (
      <>
        <div className="auth-screen" data-testid="page-auth-loading">
          {authError !== null ? <ErrorNotice error={authError} retry={() => void refreshAuth()} /> : <Loading />}
        </div>
        {splash}
      </>
    );
  }

  if (!auth.authenticated) {
    return (
      <>
        <AuthView status={auth} notice={authNotice} onAuthenticated={result => void handleAuthenticated(result)} />
        {splash}
      </>
    );
  }

  if (route !== "conversations" && !["login", "setup"].includes(route) && (isLoading || !data)) {
    return (
      <>
        {error ? <ErrorState error={error} retry={() => void refetch()} /> : <Loading />}
        {splash}
      </>
    );
  }
  const viewData = data ?? EMPTY_WORKBENCH;
  // The project switcher scopes the projection to one core Project. Sessions and
  // tasks without a projected project stay visible rather than disappearing.
  const activeProject = viewData.projects.find(project => project.id === projectId) ?? viewData.projects[0];
  const scoped = activeProject ? { ...viewData, challenges: viewData.challenges.filter(c => c.projectId === activeProject.id), tasks: viewData.tasks.filter(t => t.projectId === activeProject.id), sessions: viewData.sessions.filter(s => s.projectId === activeProject.id), cases: viewData.cases.filter(c => c.projectId === activeProject.id) } : viewData;
  const newSession = () => { setSessionId(""); setDraftRequest(value => value + 1); navigate("conversations"); };
  const effectiveRoute: Route = route === "login" || route === "setup" ? "conversations" : route;
  let page: JSX.Element;
  switch (effectiveRoute) {
    case "overview": page = <DashboardView data={scoped} navigate={navigate} selectSession={selectSession} />; break;
    case "tasks": page = <TasksView data={scoped} selectSession={selectSession} pending={controlPending} error={controlError} taskControl={async (id: string, action: TaskControlAction) => { setControlError(null); setControlPending(`${id}:${action}`); try { await update(() => workbenchApi.taskControl(id, action, crypto.randomUUID())); } catch (cause) { setControlError(cause); } finally { setControlPending(""); } }} />; break;
    case "challenges": page = <ChallengesView data={scoped} selectSession={selectSession} newSession={setSessionId} importBundle={workbenchApi.importBundle} getFlagLedger={workbenchApi.getFlagLedger} createCandidate={workbenchApi.createCandidate} groundCandidate={workbenchApi.groundCandidate} rejectCandidate={workbenchApi.rejectCandidate} submitFlag={workbenchApi.submitFlag} reopenChallenge={workbenchApi.reopenChallenge} reload={async () => { await refetch(); }} />; break;
    case "contest-import": page = <ContestImportView selectSession={selectSession} newSession={newSession} />; break;
    case "graph": page = <GraphView data={scoped} navigate={navigate} />; break;
    case "reports": page = <ReportsView data={scoped} selectedId={reportId} selectReport={setReportId} selectEvidence={selectEvidence} selectSession={selectSession} retryReport={async (id, idempotencyKey) => update(() => workbenchApi.retryReport(id, idempotencyKey))} createReport={async (taskId, agentId, title, evidenceIds, idempotencyKey) => { const task = viewData.tasks.find(item => item.id === taskId); if (!task) throw new Error(t("app.taskNotFound")); const report = await workbenchApi.createReport(task.caseId, taskId, agentId, title, evidenceIds, idempotencyKey); await refetch(); return report.id; }} leaseEvents={leaseEvents} />; break;
    case "evidence": page = <EvidenceBrowser data={scoped} selectedId={evidenceId} selectEvidence={setEvidenceId} selectSession={selectSession} />; break;
    case "workspace": page = <WorkspaceView preferredSessionId={sessionId} navigate={navigate} />; break;
    case "tools": page = <ToolsHubView alias="tools" data={scoped} listToolDefinitions={workbenchApi.listToolDefinitions} getMcpTool={workbenchApi.getMcpTool} decideMcpTool={workbenchApi.decideMcpTool} callMcpTool={workbenchApi.callMcpTool} getGlobalAudit={workbenchApi.getGlobalAudit} focusRunId={focusToolRun} onClearFocus={() => setFocusToolRun("")} onChanged={async () => { await refetch(); }} />; break;
    case "agent-tools": page = <ToolsHubView alias="agent-tools" data={scoped} listToolDefinitions={workbenchApi.listToolDefinitions} getMcpTool={workbenchApi.getMcpTool} decideMcpTool={workbenchApi.decideMcpTool} callMcpTool={workbenchApi.callMcpTool} getGlobalAudit={workbenchApi.getGlobalAudit} focusRunId={focusToolRun} onClearFocus={() => setFocusToolRun("")} onChanged={async () => { await refetch(); }} />; break;
    case "models": page = <ModelsView data={scoped} saveModel={async (model, key, requestKey) => { const saved = await workbenchApi.saveModel(model, key, requestKey); await refetch(); return saved; }} testModel={workbenchApi.testModel} discoverModels={workbenchApi.listProfileModels} lifecycle={modelLifecycle} resolveModel={workbenchApi.getModelResolution} saveProjectDefault={workbenchApi.saveProjectDefaultModel} saveTaskOverride={workbenchApi.putTaskModelOverride} clearTaskOverride={workbenchApi.deleteTaskModelOverride} saveSessionOverride={workbenchApi.putSessionModelOverride} clearSessionOverride={workbenchApi.deleteSessionModelOverride} />; break;
    case "mcp": page = <AgentMcpView />; break;
    case "skills": page = <AgentSkillsView />; break;
    case "audit": page = <AgentAuditView />; break;
    case "agents": page = <RolesView navigate={navigate} />; break;
    case "legacy-agents": page = <LegacyAgentsView data={scoped} saveAgent={async (agent, requestKey) => { const saved = await workbenchApi.saveAgent(agent, requestKey); await refetch(); return saved; }} lifecycle={agentLifecycle} navigate={navigate} />; break;
    case "settings":
    case "agent-settings":
      page = (
        <SettingsView
          data={scoped}
          settingsError={viewData.settingsError}
          save={async (values, expectedRevision, idempotencyKey) => { await update(() => workbenchApi.saveSettings(values, expectedRevision, idempotencyKey)); }}
          reload={async () => { await refetch(); }}
          status={auth}
          themeMode={themeMode}
          onThemeChange={setThemeMode}
          onLogout={() => void handleLogout()}
          onRefreshAuth={() => void refreshAuth()}
          alias={effectiveRoute === "agent-settings" ? "agent-settings" : "settings"}
          navigate={navigate}
        />
      );
      break;
    default: page = <AgentChatView sessionId={sessionId} draftRequest={draftRequest} selectSession={selectSession} />;
  }
  return (
    <>
      <WorkbenchShell
        route={effectiveRoute}
        data={scoped}
        navigate={navigate}
        newSession={newSession}
        projects={viewData.projects}
        activeProject={activeProject}
        onSelectProject={setProjectId}
        username={auth.username}
        onLogout={() => void handleLogout()}
        themeMode={themeMode}
        onCycleTheme={() => setThemeMode(current => nextTheme(current))}
      >
        {updateBuild && (
          <div className="update-banner" role="status" data-testid="update-banner">
            <span>{t("shell.updateAvailable", { build: updateBuild })}</span>
            <button type="button" className="text-button" data-testid="update-refresh" onClick={() => window.location.reload()}>{t("shell.updateRefresh")}</button>
            <button type="button" className="text-button" onClick={() => setUpdateBuild(null)}>{t("shell.updateDismiss")}</button>
          </div>
        )}
        {streamState === "polling" && <Notice>{t("app.streamUnavailable")}</Notice>}
        {actionError !== null && <ErrorNotice error={actionError} dismiss={() => setActionError(null)} />}
        {page}
      </WorkbenchShell>
      {splash}
    </>
  );
}

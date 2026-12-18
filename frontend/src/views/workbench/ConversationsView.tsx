import { Database, FileText, MessageSquare, MoreHorizontal, Paperclip, Pencil, Plus, Search, ShieldCheck, Square } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Badge, Empty, formatTokens, Notice, Status } from "@/components/workbench/Primitives";
import { Markdown } from "@/components/workbench/Markdown";
import { enumLabel, t } from "@/i18n";
import type { ModelOverrideFields, ModelResolutionDto, ModelResolutionQuery } from "@/lib/workbench/model-resolution";
import type { Approval, Route, Turn, TurnMessage, WorkbenchData } from "@/lib/workbench-types";
import { cn } from "@/lib/utils";

interface Props {
  data: WorkbenchData; sessionId: string; newTaskId?: string; selectSession: (id: string) => void; newSession: () => void; navigate: (r: Route) => void; selectToolRun: (id: string) => void;
  listTurns: (sessionId: string, signal?: AbortSignal) => Promise<Turn[]>;
  listMessages: (turnId: string, signal?: AbortSignal) => Promise<TurnMessage[]>;
  sendMessage: (taskId: string, text: string, idempotencyKey: string, sessionId?: string) => Promise<{ sessionId?: string }>;
  cancelTurn: (turnId: string, idempotencyKey: string) => Promise<unknown>;
  renameSession: (sessionId: string, title: string, idempotencyKey: string) => Promise<unknown>;
  decideApproval: (approval: Approval, decision: "approved" | "rejected") => Promise<void>;
  resolveModel: (params: ModelResolutionQuery, signal?: AbortSignal) => Promise<ModelResolutionDto>;
  saveSessionOverride: (sessionId: string, overrides: ModelOverrideFields, idempotencyKey?: string) => Promise<unknown>;
  clearSessionOverride: (sessionId: string, idempotencyKey?: string) => Promise<unknown>;
}

const TURN_PAGE = 10;
const sourceLabel = (source: string): string => {
  switch (source) {
    case "session_override": return t("models.resolution.source.session_override");
    case "task_override": return t("models.resolution.source.task_override");
    case "agent_override": return t("models.resolution.source.agent_override");
    case "agent_profile": return t("models.resolution.source.agent_profile");
    case "project_default": return t("models.resolution.source.project_default");
    case "global_default": return t("models.resolution.source.global_default");
    default: return source;
  }
};

/**
 * The conversation is rebuilt from persisted turns and messages, so a refresh
 * restores the transcript instead of only the session list. A message is a turn
 * on the session's task, because that is how the runtime binds a Session.
 *
 * Phase 5 P1 scrolling: the scroll container keeps a per-session reading
 * position, sticks to the bottom within 60px when new turns arrive, and reveals
 * older turns in chunks through an IntersectionObserver sentinel. The backend
 * returns a bounded turn list, so "loading more" pages over the already-read
 * persisted turns rather than inventing a cursor endpoint.
 */
export function ConversationsView(p: Props) {
  const [search, setSearch] = useState("");
  const [drawer, setDrawer] = useState(false);
  const [context, setContext] = useState(false);
  const [turns, setTurns] = useState<Turn[]>([]);
  const [messages, setMessages] = useState<Record<string, TurnMessage[]>>({});
  const [historyError, setHistoryError] = useState<unknown>(null);
  const [actionError, setActionError] = useState<unknown>(null);
  const [historyTicket, setHistoryTicket] = useState(0);
  const [draft, setDraft] = useState("");
  const [intentKey, setIntentKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [titleDraft, setTitleDraft] = useState("");
  const [renaming, setRenaming] = useState(false);
  const [renameKey, setRenameKey] = useState("");
  const cancelKeys = useRef<Record<string, string>>({});
  const [visibleCount, setVisibleCount] = useState(TURN_PAGE);
  const [loadedSessionId, setLoadedSessionId] = useState("");
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  const scrollPositions = useRef<Record<string, number>>({});
  const nearBottom = useRef(true);
  const scrollTarget = useRef<{ sessionId: string; target: number | "bottom" } | null>(null);
  const pendingAnchor = useRef<{ height: number; top: number } | null>(null);
  const previousSession = useRef("");
  // A pending new Task suppresses the "first session in the list" fallback:
  // otherwise opening a new conversation would bind the composer to an old Session.
  const requestedSession = p.sessionId ? p.data.sessions.find(s => s.id === p.sessionId) : undefined;
  const session = requestedSession ?? (p.newTaskId ? undefined : p.data.sessions[0]);
  const pendingTask = p.newTaskId ? p.data.tasks.find(task => task.id === p.newTaskId) : undefined;
  const boundTaskId = session?.taskId || pendingTask?.id || "";
  const task = p.data.tasks.find(item => item.id === boundTaskId);
  const challenge = p.data.challenges.find(c => c.id === (session?.challengeId ?? task?.challengeId));
  const approvals = p.data.approvals.filter(a => a.caseId === (session?.caseId ?? task?.caseId) && a.status === "pending");
  const sessionId = session?.id ?? "";
  const sessionTokens = session?.tokens ?? null;
  const historyVersion = `${sessionId}:${session?.turnCount ?? 0}:${session?.lastTurnStatus ?? ""}:${historyTicket}`;

  // Session-level model override (Phase 5 2D): read the backend resolution and
  // edit only the session layer. Absent fields fall through to task/Agent/project/global.
  const [resolution, setResolution] = useState<ModelResolutionDto | null>(null);
  const [resolutionError, setResolutionError] = useState<unknown>(null);
  const [resolutionTicket, setResolutionTicket] = useState(0);
  const [overrideChoice, setOverrideChoice] = useState("");
  const [overrideKey, setOverrideKey] = useState("");
  const [overrideBusy, setOverrideBusy] = useState(false);
  const [overrideError, setOverrideError] = useState<unknown>(null);
  const [overrideDone, setOverrideDone] = useState("");
  useEffect(() => {
    if (!sessionId) { setResolution(null); setResolutionError(null); return undefined; }
    const controller = new AbortController();
    setResolutionError(null);
    void p.resolveModel({ session_id: sessionId }, controller.signal)
      .then(value => { if (!controller.signal.aborted) setResolution(value); })
      .catch(cause => { if (!controller.signal.aborted) { setResolution(null); setResolutionError(cause); } });
    return () => controller.abort();
  }, [sessionId, resolutionTicket, p.resolveModel]);
  useEffect(() => {
    const layer = resolution?.layers.session_override;
    const selected = layer && typeof layer.model_profile_id === "string" ? layer.model_profile_id : "";
    setOverrideChoice(selected);
    setOverrideKey("");
  }, [resolution]);

  useEffect(() => {
    if (!sessionId) { setTurns([]); setMessages({}); setLoadedSessionId(""); return undefined; }
    const controller = new AbortController();
    let cancelled = false;
    void (async () => {
      try {
        const loaded = await p.listTurns(sessionId, controller.signal);
        if (cancelled) return;
        const ordered = [...loaded].sort((left, right) => left.turnNo - right.turnNo);
        setTurns(ordered);
        setHistoryError(null);
        const entries = await Promise.all(ordered.map(async turn => [turn.id, await p.listMessages(turn.id, controller.signal)] as const));
        if (!cancelled) { setMessages(Object.fromEntries(entries)); setLoadedSessionId(sessionId); }
      } catch (cause) { if (!cancelled) { setHistoryError(cause); setLoadedSessionId(sessionId); } }
    })();
    return () => { cancelled = true; controller.abort(); };
  }, [historyVersion, sessionId, p.listTurns, p.listMessages]);

  // Switching sessions: remember the outgoing reading anchor and restore the
  // incoming one (or start at the newest turn if the session was never seen).
  useLayoutEffect(() => {
    const element = scrollRef.current;
    if (previousSession.current && previousSession.current !== sessionId && element) {
      scrollPositions.current[previousSession.current] = element.scrollTop;
    }
    if (previousSession.current !== sessionId) {
      setVisibleCount(TURN_PAGE);
      const saved = scrollPositions.current[sessionId];
      scrollTarget.current = { sessionId, target: saved === undefined ? "bottom" : saved };
      nearBottom.current = saved === undefined;
      pendingAnchor.current = null;
      setMessages({});
      setTurns([]);
      setLoadedSessionId("");
      previousSession.current = sessionId;
    }
  }, [sessionId]);

  const updateScrollPosition = useCallback(() => {
    const element = scrollRef.current;
    if (!element) return;
    if (sessionId) scrollPositions.current[sessionId] = element.scrollTop;
    nearBottom.current = element.scrollHeight - element.scrollTop - element.clientHeight <= 60;
  }, [sessionId]);

  // After render: restore a pending anchor, keep bottom-stick while reading the
  // tail, and preserve the reading offset when older turns are prepended.
  useLayoutEffect(() => {
    const element = scrollRef.current;
    if (!element) return;
    const anchor = pendingAnchor.current;
    if (anchor) {
      element.scrollTop = anchor.top + (element.scrollHeight - anchor.height);
      pendingAnchor.current = null;
      updateScrollPosition();
      return;
    }
    const target = scrollTarget.current;
    if (target && target.sessionId === sessionId && loadedSessionId === sessionId) {
      element.scrollTop = target.target === "bottom" ? element.scrollHeight : target.target;
      nearBottom.current = target.target === "bottom";
      scrollTarget.current = null;
      updateScrollPosition();
      return;
    }
    if (loadedSessionId === sessionId && nearBottom.current) element.scrollTop = element.scrollHeight;
    updateScrollPosition();
  }, [turns, messages, visibleCount, loadedSessionId, sessionId, updateScrollPosition]);

  const hasMoreTurns = visibleCount < turns.length;
  const loadOlder = useCallback(() => {
    const element = scrollRef.current;
    if (!element || !hasMoreTurns) return;
    pendingAnchor.current = { height: element.scrollHeight, top: element.scrollTop };
    setVisibleCount(current => Math.min(turns.length, current + TURN_PAGE));
  }, [hasMoreTurns, turns.length]);

  // IntersectionObserver prefetch: bring older persisted turns into the DOM as
  // the top sentinel approaches the viewport.
  useEffect(() => {
    const sentinel = sentinelRef.current;
    const root = scrollRef.current;
    if (!sentinel || !root || !hasMoreTurns || typeof IntersectionObserver === "undefined") return undefined;
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) loadOlder();
    }, { root, rootMargin: "120px 0px 0px 0px" });
    observer.observe(sentinel);
    return () => observer.disconnect();
  }, [hasMoreTurns, loadOlder, sessionId, loadedSessionId]);

  const submit = async () => {
    if (!boundTaskId || !draft.trim()) return;
    setActionError(null);
    // The key belongs to this operator action: it survives a retry of this send.
    const key = intentKey || crypto.randomUUID();
    setIntentKey(key); setBusy(true);
    try { await p.sendMessage(boundTaskId, draft.trim(), key, session?.id); setDraft(""); setIntentKey(""); }
    catch (cause) { setActionError(cause); }
    finally { setBusy(false); }
  };
  const cancel = async (turn: Turn) => {
    setActionError(null);
    const key = cancelKeys.current[turn.id] ?? crypto.randomUUID();
    cancelKeys.current[turn.id] = key;
    try { await p.cancelTurn(turn.id, key); delete cancelKeys.current[turn.id]; }
    catch (cause) { setActionError(cause); }
  };
  const rename = async () => {
    if (!session || !titleDraft.trim()) return;
    setActionError(null);
    const key = renameKey || crypto.randomUUID();
    setRenameKey(key);
    try { await p.renameSession(session.id, titleDraft.trim(), key); setRenaming(false); setTitleDraft(""); setRenameKey(""); }
    catch (cause) { setActionError(cause); }
  };
  const saveOverride = async () => {
    if (!session || !overrideChoice) return;
    setOverrideError(null); setOverrideDone(""); setOverrideBusy(true);
    const key = overrideKey || crypto.randomUUID();
    setOverrideKey(key);
    try {
      await p.saveSessionOverride(session.id, { model_profile_id: overrideChoice }, key);
      setOverrideKey("");
      setOverrideDone(t("conversations.sessionModelOverrideSaved"));
      setResolutionTicket(value => value + 1);
    } catch (cause) { setOverrideError(cause); }
    finally { setOverrideBusy(false); }
  };
  const clearOverride = async () => {
    if (!session) return;
    setOverrideError(null); setOverrideDone(""); setOverrideBusy(true);
    const key = overrideKey || crypto.randomUUID();
    setOverrideKey(key);
    try {
      await p.clearSessionOverride(session.id, key);
      setOverrideKey("");
      setOverrideDone(t("conversations.sessionModelOverrideCleared"));
      setResolutionTicket(value => value + 1);
    } catch (cause) { setOverrideError(cause); }
    finally { setOverrideBusy(false); }
  };

  const visibleTurns = turns.slice(Math.max(0, turns.length - visibleCount));
  const list = (
    <>
      <div className="session-list-header">
        <div><h2>{t("conversations.title")}</h2><Badge>{p.data.sessions.length}</Badge></div>
        <Button variant="ghost" size="icon-sm" data-testid="conversation-new" aria-label={t("conversations.newAria")} onClick={p.newSession} title={t("conversations.newTitle")}><Plus size={17} /></Button>
      </div>
      <div className="session-search"><Search size={15} /><input data-testid="conversation-session-search" aria-label={t("conversations.searchAria")} placeholder={t("conversations.searchPlaceholder")} value={search} onChange={e => setSearch(e.target.value)} /></div>
      <div className="session-list">
        {p.data.sessions.filter(s => s.title.toLowerCase().includes(search.toLowerCase())).map(s => (
          <button key={s.id} data-testid={`session-item-${s.id}`} className={cn("session-item", s.id === session?.id && "selected")} onClick={() => { p.selectSession(s.id); setDrawer(false); }}>
            <span className="session-title"><strong>{s.title}</strong><MoreHorizontal size={16} /></span>
            <small>{p.data.challenges.find(c => c.id === s.challengeId)?.title ?? t("conversations.noChallengeBound")}</small>
            <span className="session-meta"><span className={cn("session-state", s.status)} />{s.updatedAt}<span>{s.tokens === null ? t("conversations.noUsageYet") : formatTokens(s.tokens)}</span></span>
          </button>
        ))}
        {p.data.sessions.length === 0 && <Empty title={t("conversations.noSessions")} detail={t("conversations.noSessionsDetail")} />}
      </div>
    </>
  );
  return (
    <div className="conversations-layout" data-testid="page-conversations">
      <aside className="sessions-panel">{list}</aside>
      {drawer && (
        <div className="drawer-layer md:hidden">
          <button className="drawer-scrim" aria-label={t("conversations.closeSessions")} onClick={() => setDrawer(false)} />
          <aside className="mobile-sessions">{list}</aside>
        </div>
      )}
      <section className="conversation-panel">
        <header className="conversation-header">
          <Button variant="ghost" size="icon-sm" className="md:hidden" data-testid="conversation-show-sessions" aria-label={t("conversations.showSessions")} onClick={() => setDrawer(true)}><MessageSquare size={18} /></Button>
          <div className="conversation-title">
            {renaming ? (
              <span className="title-edit">
                <input data-testid="conversation-rename-input" aria-label={t("conversations.sessionTitleAria")} value={titleDraft} onChange={e => { setTitleDraft(e.target.value); setRenameKey(""); }} />
                <Button data-testid="conversation-rename-save" size="sm" onClick={() => void rename()}>{t("conversations.saveTitle")}</Button>
                <Button data-testid="conversation-rename-cancel" size="sm" variant="ghost" onClick={() => setRenaming(false)}>{t("conversations.cancelRename")}</Button>
              </span>
            ) : (
              <>
                <h1 data-testid="conversation-title">{session?.title ?? pendingTask?.goal ?? t("conversations.title")}</h1>
                <Button data-testid="conversation-rename" variant="ghost" size="icon-sm" aria-label={t("conversations.renameAria")} disabled={!session} onClick={() => { setRenaming(true); setTitleDraft(session?.title ?? ""); setRenameKey(""); }}><Pencil size={15} /></Button>
              </>
            )}
            <p>{challenge?.title ?? t("conversations.noChallengeBound")}<span> · </span>{session?.id ?? pendingTask?.id ?? t("conversations.newTask")}</p>
            {pendingTask && !session && <p>{t("conversations.sessionPending", { id: pendingTask.id })}</p>}
            {session && <p>{t("conversations.sessionMeta", { count: session.turnCount, status: enumLabel(session.lastTurnStatus), finish: session.lastFinishReason ? t("conversations.finishReason", { reason: enumLabel(session.lastFinishReason) }) : "" })}</p>}
          </div>
          <Button data-testid="conversation-details" variant="ghost" size="icon-sm" aria-label={t("conversations.detailsAria")} onClick={() => setContext(!context)}><Database size={17} /></Button>
        </header>
        <div className="message-scroll" data-testid="message-scroll" ref={scrollRef} onScroll={updateScrollPosition} aria-label={t("conversations.messageListAria")}>
          <div className="message-column">
            {historyError !== null && <ErrorNotice error={historyError} retry={() => setHistoryTicket(value => value + 1)} />}
            {actionError !== null && <ErrorNotice error={actionError} dismiss={() => setActionError(null)} />}
            {hasMoreTurns && (
              <div className="load-more-turns" ref={sentinelRef} data-testid="conversation-load-more-sentinel">
                <Button data-testid="conversation-load-more" variant="outline" size="sm" onClick={loadOlder}>{t("conversations.loadMore")}</Button>
              </div>
            )}
            {turns.length > 0 && !hasMoreTurns && <p className="muted-copy" data-testid="conversation-loaded-all">{t("conversations.turnsChunk", { visible: visibleTurns.length, total: turns.length })}</p>}
            {approvals.map(a => (
              <div className="approval-box" key={a.id} data-testid={`approval-card-${a.id}`}>
                <div className="approval-title"><ShieldCheck size={17} /><strong>{t("conversations.approvalRequired")}</strong><Badge>{a.id}</Badge></div>
                <p><code>{a.tool}</code> · {enumLabel(a.action)}</p>
                <small>{a.reason}</small>
                <div className="approval-actions">
                  <Button data-testid={`approval-approve-${a.id}`} size="sm" onClick={() => void p.decideApproval(a, "approved")}>{t("conversations.approve")}</Button>
                  <Button data-testid={`approval-reject-${a.id}`} size="sm" variant="outline" onClick={() => void p.decideApproval(a, "rejected")}>{t("conversations.reject")}</Button>
                  <span className="approval-binding">{t("conversations.approvalBinding", { hash: `${a.argumentsSha256.slice(0, 12)}…` })}</span>
                </div>
              </div>
            ))}
            {visibleTurns.map(turn => (
              <div className="turn" key={turn.id} data-testid={`turn-${turn.id}`}>
                <div className="turn-user"><span className="turn-meta">{t("conversations.turnMeta", { no: turn.turnNo, role: enumLabel(turn.role), time: turn.createdAt ?? t("conversations.started") })}</span><p>{turn.inputSummary}</p></div>
                {(messages[turn.id] ?? []).map(message => (
                  <div className={cn("turn-message", message.role === "assistant" ? "assistant" : "tool")} key={message.id} data-testid={`conversation-message-${message.id}`}>
                    <span className="turn-meta">{enumLabel(message.role)}{message.truncated ? t("conversations.truncated") : ""}</span>
                    <Markdown text={message.content} />
                  </div>
                ))}
                {turn.toolRunIds.length > 0 && (
                  <div className="tool-run-cards">
                    {turn.toolRunIds.map(id => {
                      const run = p.data.toolRuns.find(item => item.id === id);
                      if (!run) return <span className="tool-run-card missing" key={id}>{t("conversations.toolCard.missing", { id })}</span>;
                      return (
                        <button className="tool-run-card" key={run.id} data-testid={`tool-run-card-${run.id}`} aria-label={t("conversations.toolCard.open", { tool: run.tool })} onClick={() => p.selectToolRun(run.id)}>
                          <span className="tool-run-card-head"><strong>{run.tool}</strong><span className="muted-copy">{run.action}</span><Status value={run.status} /></span>
                          <span className="muted-copy">{t("conversations.toolCard.elapsed", { value: run.elapsedMs === null ? t("common.notProjected") : `${run.elapsedMs} ms` })}</span>
                          <span className="tool-run-card-result">{run.summary || run.error || t("tools.noSummary")}</span>
                        </button>
                      );
                    })}
                  </div>
                )}
                <div className="turn-footer" data-testid={`turn-footer-${turn.id}`}>
                  <Status value={turn.status} />
                  {turn.finishReason && <span className="turn-meta">{t("conversations.finish", { reason: enumLabel(turn.finishReason) })}</span>}
                  {turn.cancelRequested && <span className="turn-meta">{t("conversations.cancelRequested")}</span>}
                  <span className="turn-meta">{turn.usage.totalTokens !== null ? t("conversations.usage", { tokens: formatTokens(turn.usage.totalTokens), model: turn.usage.model ? t("conversations.usageModel", { model: turn.usage.model }) : "", provider: turn.usage.provider ? t("conversations.usageProvider", { provider: turn.usage.provider }) : "" }) : t("conversations.usageNotProjected")}</span>
                  {turn.toolRunIds.length > 0 && <Button size="sm" variant="ghost" onClick={() => p.selectToolRun(turn.toolRunIds[0])}>{t("conversations.toolRunCount", { count: turn.toolRunIds.length })}</Button>}
                  {turn.status === "running" && <Button data-testid={`conversation-stop-${turn.id}`} size="sm" variant="outline" onClick={() => void cancel(turn)}><Square size={13} />{t("conversations.stop")}</Button>}
                </div>
                <details className="turn-usage-details" data-testid={`turn-usage-${turn.id}`}>
                  <summary>{t("conversations.turnUsage")}</summary>
                  <dl className="usage-detail-grid">
                    <dt>{t("conversations.inputTokens")}</dt><dd>{turn.usage.inputTokens === null ? t("conversations.notProvided") : formatTokens(turn.usage.inputTokens)}</dd>
                    <dt>{t("conversations.outputTokens")}</dt><dd>{turn.usage.outputTokens === null ? t("conversations.notProvided") : formatTokens(turn.usage.outputTokens)}</dd>
                    <dt>{t("conversations.totalTokens")}</dt><dd>{turn.usage.totalTokens === null ? t("conversations.notProvided") : formatTokens(turn.usage.totalTokens)}</dd>
                    <dt>{t("models.resolution.field.model")}</dt><dd>{turn.usage.model ?? t("conversations.notProvided")}</dd>
                    <dt>{t("models.resolution.field.provider")}</dt><dd>{turn.usage.provider ?? t("conversations.notProvided")}</dd>
                  </dl>
                </details>
              </div>
            ))}
            {turns.length === 0 && historyError === null && <Empty title={boundTaskId ? t("conversations.readyFirstTurn") : t("conversations.noConversationSelected")} detail={boundTaskId ? t("conversations.readyDetail") : t("conversations.selectDetail")} />}
          </div>
        </div>
        <div className="composer-wrap">
          <div className="composer">
            <textarea data-testid="conversation-composer" aria-label={t("conversations.composerAria")} rows={2} value={draft} disabled={!boundTaskId || busy} placeholder={boundTaskId ? t("conversations.composerPlaceholder") : t("conversations.composerNoTask")} onChange={e => { setDraft(e.target.value); setIntentKey(""); }} onKeyDown={event => { if (event.key === "Enter" && !event.shiftKey) { event.preventDefault(); void submit(); } }} />
            <div className="composer-toolbar">
              <div>
                <Button variant="ghost" size="icon-sm" data-testid="conversation-attach" aria-label={t("conversations.attachmentBlockedTitle")} title={t("conversations.attachmentBlockedTitle")} disabled><Paperclip size={17} /></Button>
              </div>
              <Button data-testid="conversation-send" size="sm" disabled={!boundTaskId || busy || !draft.trim()} onClick={() => void submit()}>{busy ? t("conversations.submitting") : t("conversations.sendTurn")}</Button>
            </div>
          </div>
          <p className="composer-note"><ShieldCheck size={12} />{boundTaskId ? (session ? t("conversations.idempotencyNote") : t("conversations.firstTurnNote")) : t("conversations.noTaskNote")}</p>
          <p className="composer-note" data-testid="conversation-attachment-blocked">{t("conversations.attachmentBlocked")}</p>
        </div>
      </section>
      <aside className={cn("context-panel", context && "mobile-open")} data-testid="context-panel">
        <div className="context-header"><h2>{t("conversations.sessionContext")}</h2></div>
        <div className="context-section">
          <span className="context-label">{t("conversations.currentTask")}</span>
          {task ? <button className="context-task" onClick={() => p.navigate("tasks")}><strong>{task.goal}</strong><small>{t("conversations.taskMeta", { id: task.id, status: enumLabel(task.status), turns: task.turns === null ? t("conversations.noTurns") : t("conversations.turnsValue", { count: task.turns }) })}</small></button> : <p className="muted-copy">{t("conversations.noLinkedTask")}</p>}
        </div>
        <div className="context-section">
          <span className="context-label">{t("conversations.linkedOutput")}</span>
          <button className="context-link" onClick={() => p.navigate("evidence")}><Database size={16} /><span><strong>{t("conversations.evidence")}</strong><small>{t("conversations.evidenceSub")}</small></span></button>
          <button className="context-link" onClick={() => p.navigate("reports")}><FileText size={16} /><span><strong>{t("conversations.reports")}</strong><small>{t("conversations.reportsSub")}</small></span></button>
        </div>
        <div className="context-section">
          <span className="context-label">{t("conversations.agentModel")}</span>
          <div className="context-definition">
            <span>{t("conversations.agent")}</span><strong>{session?.agent ? enumLabel(session.agent) : t("conversations.notReported")}</strong>
            <span>{t("conversations.model")}</span><strong>{session?.model ?? t("conversations.notReported")}</strong>
            <span>{t("conversations.usageLabel")}</span><strong>{sessionTokens === null ? t("conversations.noUsageRecorded") : formatTokens(sessionTokens)}</strong>
            <span>{t("conversations.turns")}</span><strong>{session?.turnCount ?? 0}</strong>
          </div>
        </div>
        <div className="context-section" data-testid="conversation-token-detail">
          <span className="context-label">{t("conversations.tokenDetail")}</span>
          <div className="context-definition">
            <span>{t("conversations.inputTokens")}</span><strong>{session?.inputTokens === null || session?.inputTokens === undefined ? t("conversations.notProvided") : formatTokens(session.inputTokens)}</strong>
            <span>{t("conversations.outputTokens")}</span><strong>{session?.outputTokens === null || session?.outputTokens === undefined ? t("conversations.notProvided") : formatTokens(session.outputTokens)}</strong>
            <span>{t("conversations.totalTokens")}</span><strong>{sessionTokens === null ? t("conversations.notProvided") : formatTokens(sessionTokens)}</strong>
            <span>{t("conversations.modelCalls")}</span><strong>{session?.callCount === null || session?.callCount === undefined ? t("conversations.notProvided") : formatTokens(session.callCount)}</strong>
            <span>{t("models.resolution.field.provider")}</span><strong>{session?.provider ?? t("conversations.notProvided")}</strong>
          </div>
        </div>
        <div className="context-section" data-testid="conversation-session-model">
          <span className="context-label">{t("conversations.sessionModelOverride")}</span>
          <p className="muted-copy">{t("conversations.sessionModelOverrideHint")}</p>
          {resolutionError !== null && <ErrorNotice error={resolutionError} />}
          {resolution && (
            <div className="context-definition">
              <span>{t("models.resolution.effective")}</span><strong>{typeof resolution.effective.model === "string" ? resolution.effective.model : t("conversations.notProvided")}</strong>
              <span>{t("models.resolution.profileSource")}</span><strong>{sourceLabel(resolution.profile_source)}</strong>
              <span>{t("conversations.sessionModelOverride")}</span><strong>{resolution.layers.session_override ? JSON.stringify(resolution.layers.session_override) : t("conversations.sessionModelOverrideNone")}</strong>
            </div>
          )}
          {session && (
            <>
              <div className="form-grid">
                <label>{t("conversations.sessionModelProfile")}
                  <select data-testid="session-model-select" value={overrideChoice} disabled={overrideBusy} onChange={event => { setOverrideChoice(event.target.value); setOverrideKey(""); }}>
                    <option value="">{t("models.resolution.unbounded")}</option>
                    {p.data.models.map(model => <option key={model.id} value={model.id}>{model.name} · {model.model}</option>)}
                  </select>
                </label>
              </div>
              {overrideError !== null && <ErrorNotice error={overrideError} />}
              {overrideDone && <Notice tone="success">{overrideDone}</Notice>}
              <div className="panel-actions">
                <Button data-testid="session-model-save" size="sm" disabled={overrideBusy || !overrideChoice} onClick={() => void saveOverride()}>{t("conversations.sessionModelSave")}</Button>
                <Button data-testid="session-model-clear" size="sm" variant="outline" disabled={overrideBusy} onClick={() => void clearOverride()}>{t("conversations.sessionModelClear")}</Button>
              </div>
            </>
          )}
        </div>
      </aside>
    </div>
  );
}

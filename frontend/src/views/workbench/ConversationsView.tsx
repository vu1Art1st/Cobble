import {Database,FileText,MessageSquare,MoreHorizontal,Paperclip,Pencil,Plus,Search,ShieldCheck,Square} from "lucide-react";
import {useEffect,useState} from "react";
import {Button} from "@/components/ui/Button";
import {Badge,Empty,formatTokens,Notice,Status} from "@/components/workbench/Primitives";
import {Markdown} from "@/components/workbench/Markdown";
import {enumLabel,t} from "@/i18n";
import {errorText} from "@/lib/workbench-api";
import type {Approval,Route,Turn,TurnMessage,WorkbenchData} from "@/lib/workbench-types";
import {cn} from "@/lib/utils";
interface Props{
 data:WorkbenchData;sessionId:string;newTaskId?:string;selectSession:(id:string)=>void;newSession:()=>void;navigate:(r:Route)=>void;selectToolRun:(id:string)=>void;
 listTurns:(sessionId:string,signal?:AbortSignal)=>Promise<Turn[]>;
 listMessages:(turnId:string,signal?:AbortSignal)=>Promise<TurnMessage[]>;
 sendMessage:(taskId:string,text:string,idempotencyKey:string,sessionId?:string)=>Promise<{sessionId?:string}>;
 cancelTurn:(turnId:string,idempotencyKey:string)=>Promise<unknown>;
 renameSession:(sessionId:string,title:string,idempotencyKey:string)=>Promise<unknown>;
 decideApproval:(approval:Approval,decision:"approved"|"rejected")=>Promise<void>;
}
/**
 * The conversation is rebuilt from persisted turns and messages, so a refresh
 * restores the transcript instead of only the session list. A message is a turn
 * on the session's task, because that is how the runtime binds a Session.
 */
export function ConversationsView(p:Props){
 const[search,setSearch]=useState("");const[drawer,setDrawer]=useState(false);const[context,setContext]=useState(false);
 const[turns,setTurns]=useState<Turn[]>([]);const[messages,setMessages]=useState<Record<string,TurnMessage[]>>({});
 const[historyError,setHistoryError]=useState("");const[actionError,setActionError]=useState("");
 const[draft,setDraft]=useState("");const[intentKey,setIntentKey]=useState("");const[busy,setBusy]=useState(false);
 const[titleDraft,setTitleDraft]=useState("");const[renaming,setRenaming]=useState(false);
 // An explicitly selected Session always wins. A pending new Task suppresses the
 // "first session in the list" fallback: otherwise opening a new conversation
 // would silently bind the composer to some unrelated old Session.
 const requestedSession=p.sessionId?p.data.sessions.find(s=>s.id===p.sessionId):undefined;
 const session=requestedSession??(p.newTaskId?undefined:p.data.sessions[0]);
 // A brand-new conversation has a Task but no Session yet: the runtime binds the
 // Session with the first turn. The composer is bound to that Task id so the
 // operator can send it, and the header says so instead of pretending a session
 // already exists.
 const pendingTask=p.newTaskId?p.data.tasks.find(t=>t.id===p.newTaskId):undefined;
 const boundTaskId=session?.taskId||pendingTask?.id||"";
 const task=p.data.tasks.find(item=>item.id===boundTaskId);const challenge=p.data.challenges.find(c=>c.id===(session?.challengeId??task?.challengeId));
 const approvals=p.data.approvals.filter(a=>a.caseId===(session?.caseId??task?.caseId)&&a.status==="pending");
 const sessionId=session?.id??"";
 // `session` is undefined when no session is projected, so the guard is on the
 // value itself; comparing a missing field to null dereferences undefined and
 // throws, which unmounts the whole app.
 const sessionTokens=session?.tokens??null;
 // The global stream calls refetch on every event, which re-reads session detail;
 // its turn count and last status are the signal that new turns exist.
 const historyVersion=`${sessionId}:${session?.turnCount??0}:${session?.lastTurnStatus??""}`;
 useEffect(()=>{
  if(!sessionId){setTurns([]);setMessages({});return}
  const controller=new AbortController();let cancelled=false;
  void (async()=>{
   try{
    const loaded=await p.listTurns(sessionId,controller.signal);
    if(cancelled)return;
    setTurns(loaded);setHistoryError("");
    const entries=await Promise.all(loaded.map(async turn=>[turn.id,await p.listMessages(turn.id,controller.signal)] as const));
    if(!cancelled)setMessages(Object.fromEntries(entries));
   }catch(cause){if(!cancelled)setHistoryError(errorText(cause))}
  })();
  return ()=>{cancelled=true;controller.abort()};
 },[historyVersion,sessionId,p]);
 const submit=async()=>{
  if(!boundTaskId||!draft.trim())return;
  setActionError("");
  // The key belongs to this operator action: it survives a retry of this send.
  const key=intentKey||crypto.randomUUID();setIntentKey(key);setBusy(true);
  try{await p.sendMessage(boundTaskId,draft.trim(),key,session?.id);setDraft("");setIntentKey("")}
  catch(cause){setActionError(errorText(cause))}
  finally{setBusy(false)}
 };
 const cancel=async(turn:Turn)=>{
  setActionError("");
  try{await p.cancelTurn(turn.id,crypto.randomUUID())}
  catch(cause){setActionError(errorText(cause))}
 };
 const rename=async()=>{
  if(!session||!titleDraft.trim())return;
  setActionError("");
  try{await p.renameSession(session.id,titleDraft.trim(),crypto.randomUUID());setRenaming(false);setTitleDraft("")}
  catch(cause){setActionError(errorText(cause))}
 };
 const list=<><div className="session-list-header"><div><h2>{t("conversations.title")}</h2><Badge>{p.data.sessions.length}</Badge></div><Button variant="ghost" size="icon-sm" aria-label={t("conversations.newAria")} onClick={p.newSession} title={t("conversations.newTitle")}><Plus size={17}/></Button></div><div className="session-search"><Search size={15}/><input aria-label={t("conversations.searchAria")} placeholder={t("conversations.searchPlaceholder")} value={search} onChange={e=>setSearch(e.target.value)}/></div><div className="session-list">{p.data.sessions.filter(s=>s.title.toLowerCase().includes(search.toLowerCase())).map(s=><button key={s.id} className={cn("session-item",s.id===session?.id&&"selected")} onClick={()=>{p.selectSession(s.id);setDrawer(false)}}><span className="session-title"><strong>{s.title}</strong><MoreHorizontal size={16}/></span><small>{p.data.challenges.find(c=>c.id===s.challengeId)?.title??t("conversations.noChallengeBound")}</small><span className="session-meta"><span className={cn("session-state",s.status)}/>{s.updatedAt}<span>{s.tokens===null?t("conversations.noUsageYet"):formatTokens(s.tokens)}</span></span></button>)}{p.data.sessions.length===0&&<Empty title={t("conversations.noSessions")} detail={t("conversations.noSessionsDetail")}/>}</div></>;
 return <div className="conversations-layout"><aside className="sessions-panel">{list}</aside>{drawer&&<div className="drawer-layer md:hidden"><button className="drawer-scrim" aria-label={t("conversations.closeSessions")} onClick={()=>setDrawer(false)}/><aside className="mobile-sessions">{list}</aside></div>}
 <section className="conversation-panel"><header className="conversation-header"><Button variant="ghost" size="icon-sm" className="md:hidden" aria-label={t("conversations.showSessions")} onClick={()=>setDrawer(true)}><MessageSquare size={18}/></Button><div className="conversation-title">{renaming?<span className="title-edit"><input aria-label={t("conversations.sessionTitleAria")} value={titleDraft} onChange={e=>setTitleDraft(e.target.value)}/><Button size="sm" onClick={()=>void rename()}>{t("conversations.saveTitle")}</Button><Button size="sm" variant="ghost" onClick={()=>setRenaming(false)}>{t("conversations.cancelRename")}</Button></span>:<><h1>{session?.title??pendingTask?.goal??t("conversations.title")}</h1><Button variant="ghost" size="icon-sm" aria-label={t("conversations.renameAria")} disabled={!session} onClick={()=>{setRenaming(true);setTitleDraft(session?.title??"")}}><Pencil size={15}/></Button></>}<p>{challenge?.title??t("conversations.noChallengeBound")}<span> · </span>{session?.id??pendingTask?.id??t("conversations.newTask")}</p>{pendingTask&&!session&&<p>{t("conversations.sessionPending", { id: pendingTask.id })}</p>}{session&&<p>{t("conversations.sessionMeta", { count: session.turnCount, status: enumLabel(session.lastTurnStatus), finish: session.lastFinishReason?t("conversations.finishReason", { reason: enumLabel(session.lastFinishReason) }):"" })}</p>}</div><Button variant="ghost" size="icon-sm" aria-label={t("conversations.detailsAria")} onClick={()=>setContext(!context)}><Database size={17}/></Button></header>
 <div className="message-scroll"><div className="message-column">
 {historyError&&<Notice tone="error">{t("conversations.historyFailed", { error: historyError })}</Notice>}
 {actionError&&<Notice tone="error">{actionError}</Notice>}
 {approvals.map(a=><div className="approval-box" key={a.id}><div className="approval-title"><ShieldCheck size={17}/><strong>{t("conversations.approvalRequired")}</strong><Badge>{a.id}</Badge></div><p><code>{a.tool}</code> · {enumLabel(a.action)}</p><small>{a.reason}</small><div className="approval-actions"><Button size="sm" onClick={()=>void p.decideApproval(a,"approved")}>{t("conversations.approve")}</Button><Button size="sm" variant="outline" onClick={()=>void p.decideApproval(a,"rejected")}>{t("conversations.reject")}</Button><span className="approval-binding">{t("conversations.approvalBinding", { hash: `${a.argumentsSha256.slice(0,12)}…` })}</span></div></div>)}
 {turns.map(turn=><div className="turn" key={turn.id}>
  <div className="turn-user"><span className="turn-meta">{t("conversations.turnMeta", { no: turn.turnNo, role: enumLabel(turn.role), time: turn.createdAt??t("conversations.started") })}</span><p>{turn.inputSummary}</p></div>
  {(messages[turn.id]??[]).map(message=><div className={cn("turn-message",message.role==="assistant"?"assistant":"tool")} key={message.id}><span className="turn-meta">{enumLabel(message.role)}{message.truncated?t("conversations.truncated"):""}</span><Markdown text={message.content}/></div>)}
  {turn.toolRunIds.length>0&&<div className="tool-run-cards">{turn.toolRunIds.map(id=>{const run=p.data.toolRuns.find(item=>item.id===id);if(!run)return <span className="tool-run-card missing" key={id}>{t("conversations.toolCard.missing",{id})}</span>;return <button className="tool-run-card" key={run.id} aria-label={t("conversations.toolCard.open",{tool:run.tool})} onClick={()=>p.selectToolRun(run.id)}><span className="tool-run-card-head"><strong>{run.tool}</strong><span className="muted-copy">{run.action}</span><Status value={run.status}/></span><span className="muted-copy">{t("conversations.toolCard.elapsed",{value:run.elapsedMs===null?t("common.notProjected"):`${run.elapsedMs} ms`})}</span><span className="tool-run-card-result">{run.summary||run.error||t("tools.noSummary")}</span></button>})}</div>}
  <div className="turn-footer"><Status value={turn.status}/>{turn.finishReason&&<span className="turn-meta">{t("conversations.finish", { reason: enumLabel(turn.finishReason) })}</span>}{turn.cancelRequested&&<span className="turn-meta">{t("conversations.cancelRequested")}</span>}<span className="turn-meta">{turn.usage.totalTokens!==null?t("conversations.usage", { tokens: formatTokens(turn.usage.totalTokens), model: turn.usage.model?t("conversations.usageModel", { model: turn.usage.model }):"", provider: turn.usage.provider?t("conversations.usageProvider", { provider: turn.usage.provider }):"" }):t("conversations.usageNotProjected")}</span>{turn.toolRunIds.length>0&&<Button size="sm" variant="ghost" onClick={()=>p.selectToolRun(turn.toolRunIds[0])}>{t("conversations.toolRunCount", { count: turn.toolRunIds.length })}</Button>}{turn.status==="running"&&<Button size="sm" variant="outline" onClick={()=>void cancel(turn)}><Square size={13}/>{t("conversations.stop")}</Button>}</div>
 </div>)}
 {turns.length===0&&!historyError&&<Empty title={boundTaskId?t("conversations.readyFirstTurn"):t("conversations.noConversationSelected")} detail={boundTaskId?t("conversations.readyDetail"):t("conversations.selectDetail")}/>}</div></div>
 <div className="composer-wrap"><div className="composer"><textarea aria-label={t("conversations.composerAria")} rows={2} value={draft} disabled={!boundTaskId||busy} placeholder={boundTaskId?t("conversations.composerPlaceholder"):t("conversations.composerNoTask")} onChange={e=>setDraft(e.target.value)} onKeyDown={event=>{if(event.key==="Enter"&&!event.shiftKey){event.preventDefault();void submit()}}}/><div className="composer-toolbar"><div><Button variant="ghost" size="icon-sm" aria-label={t("conversations.attachAria")} disabled title={t("conversations.attachTitle")}><Paperclip size={17}/></Button></div><Button size="sm" disabled={!boundTaskId||busy||!draft.trim()} onClick={()=>void submit()}>{busy?t("conversations.submitting"):t("conversations.sendTurn")}</Button></div></div><p className="composer-note"><ShieldCheck size={12}/>{boundTaskId?(session?t("conversations.idempotencyNote"):t("conversations.firstTurnNote")):t("conversations.noTaskNote")}</p></div></section>
 <aside className={cn("context-panel",context&&"mobile-open")}><div className="context-header"><h2>{t("conversations.sessionContext")}</h2></div><div className="context-section"><span className="context-label">{t("conversations.currentTask")}</span>{task?<button className="context-task" onClick={()=>p.navigate("tasks")}><strong>{task.goal}</strong><small>{t("conversations.taskMeta", { id: task.id, status: enumLabel(task.status), turns: task.turns===null?t("conversations.noTurns"):t("conversations.turnsValue", { count: task.turns }) })}</small></button>:<p className="muted-copy">{t("conversations.noLinkedTask")}</p>}</div><div className="context-section"><span className="context-label">{t("conversations.linkedOutput")}</span><button className="context-link" onClick={()=>p.navigate("evidence")}><Database size={16}/><span><strong>{t("conversations.evidence")}</strong><small>{t("conversations.evidenceSub")}</small></span></button><button className="context-link" onClick={()=>p.navigate("reports")}><FileText size={16}/><span><strong>{t("conversations.reports")}</strong><small>{t("conversations.reportsSub")}</small></span></button></div><div className="context-section"><span className="context-label">{t("conversations.agentModel")}</span><div className="context-definition"><span>{t("conversations.agent")}</span><strong>{session?.agent?enumLabel(session.agent):t("conversations.notReported")}</strong><span>{t("conversations.model")}</span><strong>{session?.model??t("conversations.notReported")}</strong><span>{t("conversations.usageLabel")}</span><strong>{sessionTokens===null?t("conversations.noUsageRecorded"):formatTokens(sessionTokens)}</strong><span>{t("conversations.turns")}</span><strong>{session?.turnCount??0}</strong></div></div></aside></div>
}

import {Database,FileText,MessageSquare,MoreHorizontal,Paperclip,Pencil,Plus,Search,ShieldCheck,Square} from "lucide-react";
import {useEffect,useState} from "react";
import {Button} from "@/components/ui/Button";
import {Badge,Empty,formatTokens,Notice,Status} from "@/components/workbench/Primitives";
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
 const task=p.data.tasks.find(t=>t.id===boundTaskId);const challenge=p.data.challenges.find(c=>c.id===(session?.challengeId??task?.challengeId));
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
   }catch(cause){if(!cancelled)setHistoryError(cause instanceof Error?`${cause.message}${"detail" in cause&&typeof cause.detail==="string"?` | ${cause.detail}`:""}`:"Turn history could not be read.")}
  })();
  return ()=>{cancelled=true;controller.abort()};
 },[historyVersion,sessionId,p]);
 const submit=async()=>{
  if(!boundTaskId||!draft.trim())return;
  setActionError("");
  // The key belongs to this operator action: it survives a retry of this send.
  const key=intentKey||crypto.randomUUID();setIntentKey(key);setBusy(true);
  try{await p.sendMessage(boundTaskId,draft.trim(),key,session?.id);setDraft("");setIntentKey("")}
  catch(cause){setActionError(cause instanceof Error?`${cause.message}${"detail" in cause&&typeof cause.detail==="string"?` | ${cause.detail}`:""}`:"The message was not accepted.")}
  finally{setBusy(false)}
 };
 const cancel=async(turn:Turn)=>{
  setActionError("");
  try{await p.cancelTurn(turn.id,crypto.randomUUID())}
  catch(cause){setActionError(cause instanceof Error?`${cause.message}${"detail" in cause&&typeof cause.detail==="string"?` | ${cause.detail}`:""}`:"The turn could not be cancelled.")}
 };
 const rename=async()=>{
  if(!session||!titleDraft.trim())return;
  setActionError("");
  try{await p.renameSession(session.id,titleDraft.trim(),crypto.randomUUID());setRenaming(false);setTitleDraft("")}
  catch(cause){setActionError(cause instanceof Error?cause.message:"The title could not be saved.")}
 };
 const list=<><div className="session-list-header"><div><h2>Conversations</h2><Badge>{p.data.sessions.length}</Badge></div><Button variant="ghost" size="icon-sm" aria-label="New conversation" onClick={p.newSession} title="Creates a Task; the Session appears with the first turn"><Plus size={17}/></Button></div><div className="session-search"><Search size={15}/><input aria-label="Search conversations" placeholder="Search conversations" value={search} onChange={e=>setSearch(e.target.value)}/></div><div className="session-list">{p.data.sessions.filter(s=>s.title.toLowerCase().includes(search.toLowerCase())).map(s=><button key={s.id} className={cn("session-item",s.id===session?.id&&"selected")} onClick={()=>{p.selectSession(s.id);setDrawer(false)}}><span className="session-title"><strong>{s.title}</strong><MoreHorizontal size={16}/></span><small>{p.data.challenges.find(c=>c.id===s.challengeId)?.title??"No challenge bound"}</small><span className="session-meta"><span className={cn("session-state",s.status)}/>{s.updatedAt}<span>{s.tokens===null?"No usage yet":formatTokens(s.tokens)}</span></span></button>)}{p.data.sessions.length===0&&<Empty title="No sessions yet" detail="A conversation is a Task. Send a message and the Session appears with the first turn."/>}</div></>;
 return <div className="conversations-layout"><aside className="sessions-panel">{list}</aside>{drawer&&<div className="drawer-layer md:hidden"><button className="drawer-scrim" aria-label="Close sessions" onClick={()=>setDrawer(false)}/><aside className="mobile-sessions">{list}</aside></div>}
 <section className="conversation-panel"><header className="conversation-header"><Button variant="ghost" size="icon-sm" className="md:hidden" aria-label="Show sessions" onClick={()=>setDrawer(true)}><MessageSquare size={18}/></Button><div className="conversation-title">{renaming?<span className="title-edit"><input aria-label="Session title" value={titleDraft} onChange={e=>setTitleDraft(e.target.value)}/><Button size="sm" onClick={()=>void rename()}>Save</Button><Button size="sm" variant="ghost" onClick={()=>setRenaming(false)}>Cancel</Button></span>:<><h1>{session?.title??pendingTask?.goal??"Conversations"}</h1><Button variant="ghost" size="icon-sm" aria-label="Rename session" disabled={!session} onClick={()=>{setRenaming(true);setTitleDraft(session?.title??"")}}><Pencil size={15}/></Button></>}<p>{challenge?.title??"No challenge bound"}<span>?</span>{session?.id??pendingTask?.id??"new task"}</p>{pendingTask&&!session&&<p>Session pending: it appears with the first turn of task {pendingTask.id}.</p>}{session&&<p>{session.turnCount} turns · last turn {session.lastTurnStatus??"none"}{session.lastFinishReason?` · ${session.lastFinishReason}`:""}</p>}</div><Button variant="ghost" size="icon-sm" aria-label="Conversation details" onClick={()=>setContext(!context)}><Database size={17}/></Button></header>
 <div className="message-scroll"><div className="message-column">
 {historyError&&<Notice tone="error">Turn history could not be read: {historyError}</Notice>}
 {actionError&&<Notice tone="error">{actionError}</Notice>}
 {approvals.map(a=><div className="approval-box" key={a.id}><div className="approval-title"><ShieldCheck size={17}/><strong>Approval required</strong><Badge>{a.id}</Badge></div><p><code>{a.tool}</code> ? {a.action}</p><small>{a.reason}</small><div className="approval-actions"><Button size="sm" onClick={()=>void p.decideApproval(a,"approved")}>Approve</Button><Button size="sm" variant="outline" onClick={()=>void p.decideApproval(a,"rejected")}>Reject</Button><span className="approval-binding">Decision binds to arguments_sha256 <code>{a.argumentsSha256.slice(0,12)}…</code></span></div></div>)}
 {turns.map(turn=><div className="turn" key={turn.id}>
  <div className="turn-user"><span className="turn-meta">Turn {turn.turnNo} · {turn.role} · {turn.createdAt??"started"}</span><p>{turn.inputSummary}</p></div>
  {(messages[turn.id]??[]).map(message=><div className={cn("turn-message",message.role==="assistant"?"assistant":"tool")} key={message.id}><span className="turn-meta">{message.role}{message.truncated?" · truncated by the backend":""}</span><pre>{message.content}</pre></div>)}
  <div className="turn-footer"><Status value={turn.status}/>{turn.finishReason&&<span className="turn-meta">finish: {turn.finishReason}</span>}{turn.cancelRequested&&<span className="turn-meta">cancel requested</span>}<span className="turn-meta">{turn.usage.totalTokens!==null?`${turn.usage.totalTokens} tokens${turn.usage.model?` · ${turn.usage.model}`:""}${turn.usage.provider?` · ${turn.usage.provider}`:""}`:"usage not projected"}</span>{turn.toolRunIds.length>0&&<Button size="sm" variant="ghost" onClick={()=>p.selectToolRun(turn.toolRunIds[0])}>{turn.toolRunIds.length} tool run{turn.toolRunIds.length===1?"":"s"}</Button>}{turn.status==="running"&&<Button size="sm" variant="outline" onClick={()=>void cancel(turn)}><Square size={13}/>Stop</Button>}</div>
 </div>)}
 {turns.length===0&&!historyError&&<Empty title={boundTaskId?"Ready for the first turn":"No conversation selected"} detail={boundTaskId?"Send a message to start the first turn; the Session appears with it.":"Choose a conversation, or start a new one from the + button."}/>}</div></div>
 <div className="composer-wrap"><div className="composer"><textarea aria-label="Message Cobble" rows={2} value={draft} disabled={!boundTaskId||busy} placeholder={boundTaskId?"Describe the next step for this task…":"No task is bound, so a turn cannot be submitted."} onChange={e=>setDraft(e.target.value)} onKeyDown={event=>{if(event.key==="Enter"&&!event.shiftKey){event.preventDefault();void submit()}}}/><div className="composer-toolbar"><div><Button variant="ghost" size="icon-sm" aria-label="Attach files" disabled title="Attachment upload uses the Challenge import route; inline message attachments are not served"><Paperclip size={17}/></Button></div><Button size="sm" disabled={!boundTaskId||busy||!draft.trim()} onClick={()=>void submit()}>{busy?"Submitting…":"Send turn"}</Button></div></div><p className="composer-note"><ShieldCheck size={12}/>{boundTaskId?(session?"The turn is submitted to the backend with one Idempotency-Key per message.":"The first turn creates the Session bound to this task."):"No task is bound to this conversation."}</p></div></section>
 <aside className={cn("context-panel",context&&"mobile-open")}><div className="context-header"><h2>Session context</h2></div><div className="context-section"><span className="context-label">Current task</span>{task?<button className="context-task" onClick={()=>p.navigate("tasks")}><strong>{task.goal}</strong><small>{task.id} ? {task.status} ? {task.turns===null?"no turns":`${task.turns} turns`}</small></button>:<p className="muted-copy">No linked task in the projection.</p>}</div><div className="context-section"><span className="context-label">Linked output</span><button className="context-link" onClick={()=>p.navigate("evidence")}><Database size={16}/><span><strong>Evidence</strong><small>Case-scoped browser</small></span></button><button className="context-link" onClick={()=>p.navigate("reports")}><FileText size={16}/><span><strong>Reports</strong><small>Persisted report artifacts</small></span></button></div><div className="context-section"><span className="context-label">Agent & model</span><div className="context-definition"><span>Agent</span><strong>{session?.agent??"Not reported"}</strong><span>Model</span><strong>{session?.model??"Not reported"}</strong><span>Usage</span><strong>{sessionTokens===null?"No usage recorded":formatTokens(sessionTokens)}</strong><span>Turns</span><strong>{session?.turnCount??0}</strong></div></div></aside></div>
}

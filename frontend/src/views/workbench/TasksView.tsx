import {ArrowLeft,ArrowRight,CirclePause,CirclePlay,CircleStop,RotateCcw,Search} from "lucide-react";
import {useState} from "react";
import {Button} from "@/components/ui/Button";
import {Empty,formatTokens,Notice,PageHeader,Status} from "@/components/workbench/Primitives";
import type {Task,WorkbenchData} from "@/lib/workbench-types";
export type TaskControlAction="pause"|"resume"|"cancel"|"retry";
/**
 * Task control is driven by the flags the backend returns for this task, not by
 * its status string: `can_pause` and friends are the backend's own answer about
 * what the current state permits, so a control is offered exactly when it will
 * work and the reason a task cannot be steered is never guessed here.
 */
export function TasksView({data,taskControl,pending,error}:{data:WorkbenchData;selectSession:(id:string)=>void;taskControl:(id:string,action:TaskControlAction)=>Promise<void>;pending:string;error:string}){
 const[q,setQ]=useState("");const[status,setStatus]=useState("all");const[page,setPage]=useState(0);
 const rows=data.tasks.filter(t=>(status==="all"||t.status===status)&&`${t.goal} ${t.id}`.toLowerCase().includes(q.toLowerCase()));const visible=rows.slice(page*4,page*4+4);
 const capability=data.capabilities.find(item=>item.key==="task.control");
 const control=(task:Task)=>[{action:"pause" as const,label:"Pause",icon:CirclePause,allowed:task.canPause},{action:"resume" as const,label:"Resume",icon:CirclePlay,allowed:task.canResume},{action:"cancel" as const,label:"Cancel",icon:CircleStop,allowed:task.canCancel},{action:"retry" as const,label:"Retry",icon:RotateCcw,allowed:task.canRetry}];
 return <div className="page"><PageHeader title="Tasks" description="Task state comes from the backend; every control is gated by the capability flags it returns."/>
 {capability&&!capability.available&&<Notice tone="error">Task control is blocked: {capability.reason} Endpoint: {capability.endpoint}{capability.requestId?` | request_id: ${capability.requestId}`:""}</Notice>}
 {error&&<Notice tone="error">{error}</Notice>}
 <div className="table-toolbar"><div className="filter-search"><Search size={16}/><input aria-label="Search tasks" placeholder="Search tasks or IDs" value={q} onChange={e=>{setQ(e.target.value);setPage(0)}}/></div><select aria-label="Filter task status" value={status} onChange={e=>{setStatus(e.target.value);setPage(0)}}><option value="all">All statuses</option>{["created","planning","dispatching","executing","checkpointing","reporting","waiting_approval","done","paused","failed","cancelled","interrupted"].map(x=><option key={x}>{x}</option>)}</select><span className="toolbar-count">{rows.length} tasks</span></div>
 <div className="data-table-wrap"><table className="data-table"><thead><tr><th>Task</th><th>Case</th><th>Status</th><th>Model</th><th>Turns</th><th>Tokens</th><th>Elapsed</th><th>Updated</th><th>Control</th></tr></thead><tbody>{visible.map(t=><tr key={t.id}><td><strong>{t.goal}</strong><span className="table-secondary">{t.id} ? {t.sessionId||"No session bound"}</span></td><td>{data.challenges.find(c=>c.id===t.challengeId)?.title??t.caseId}</td><td><Status value={t.status}/>{t.lastTurnStatus&&<span className="table-secondary">last turn: {t.lastTurnStatus}</span>}{t.error&&<span className="table-secondary">{t.error}</span>}</td><td>{t.model}</td><td>{t.turns===null?"No session bound":`${t.turns}${t.lastTurnStatus?` · ${t.lastTurnStatus}`:""}`}</td><td>{t.tokens===null?"Not reported":formatTokens(t.tokens)}</td><td>{t.duration}</td><td>{t.updatedAt}</td><td className="row-actions">{control(t).map(item=>{const Icon=item.icon;const busy=pending===`${t.id}:${item.action}`;return <Button key={item.action} size="icon-sm" variant="ghost" disabled={!item.allowed||!t.canPauseKnown||busy} aria-label={`${item.label} ${t.id}`} title={t.canPauseKnown?(item.allowed?item.label:`${item.label} is not permitted while the task is ${t.status}`):"This task's control flags were not returned by the backend"} onClick={()=>void taskControl(t.id,item.action)}><Icon size={15}/></Button>})}</td></tr>)}</tbody></table>{visible.length===0&&<Empty title="No tasks match" detail="Clear the search or select another status."/>}</div>
 <div className="pagination"><span>Showing {visible.length} of {rows.length}</span><div><Button variant="outline" size="sm" disabled={page===0} onClick={()=>setPage(page-1)}><ArrowLeft size={14}/>Previous</Button><Button variant="outline" size="sm" disabled={(page+1)*4>=rows.length} onClick={()=>setPage(page+1)}>Next<ArrowRight size={14}/></Button></div></div></div>
}

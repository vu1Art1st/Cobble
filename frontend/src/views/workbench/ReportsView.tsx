import {Download,FilePlus2,FileText,RotateCcw,X} from "lucide-react";
import {useRef,useState} from "react";
import {Button} from "@/components/ui/Button";
import {Badge,Empty,Field,Notice,PageHeader,shortId,Status} from "@/components/workbench/Primitives";
import {errorText} from "@/lib/workbench-api";
import {newIdempotencyKey} from "@/lib/workbench/http";
import {WorkbenchApiError} from "@/lib/workbench/http";
import type {LeaseObservation,WorkbenchData} from "@/lib/workbench-types";
interface Props{data:WorkbenchData;selectedId:string;selectReport:(id:string)=>void;selectEvidence:(id:string)=>void;selectSession:(id:string)=>void;retryReport:(id:string,idempotencyKey:string)=>Promise<void>;createReport:(taskId:string,agentId:string,title:string,evidenceIds:string[],idempotencyKey:string)=>Promise<string>;leaseEvents:Record<string,LeaseObservation>}
export function ReportsView(p:Props){
 const[pending,setPending]=useState(false);const[notice,setNotice]=useState("");const[error,setError]=useState("");const[creating,setCreating]=useState(false);
 const retryKeys=useRef<Record<string,string>>({});
 const r=p.data.reports.find(x=>x.id===p.selectedId)??p.data.reports[0];
 const task=p.data.tasks.find(item=>item.id===r?.taskId)??p.data.tasks[0];
 const[taskId,setTaskId]=useState(task?.id??"");const[agentId,setAgentId]=useState("");const[title,setTitle]=useState("Workbench report");
 const[createKey,setCreateKey]=useState(newIdempotencyKey);
 const reporter=p.data.agents.find(a=>a.readonly&&a.role==="reporter"&&a.enabled);
 const lease=r?p.leaseEvents[r.id]:undefined;
 /**
  * `report.in_progress` is the backend's "another process owns this run" answer,
  * not a failure of this page. It is rendered as a state, and its hint carries
  * the live holder and expiry the read contract does not expose.
  */
 const run=async(operation:()=>Promise<void>)=>{setPending(true);setError("");setNotice("");try{await operation()}catch(cause){if(cause instanceof WorkbenchApiError&&cause.code==="report.in_progress"){setNotice(`Already in progress: ${cause.hint??cause.message}`)}else{setError(errorText(cause))}}finally{setPending(false)}};
 const retry=async(id:string,message:string)=>{const key=retryKeys.current[id]??newIdempotencyKey();retryKeys.current[id]=key;await p.retryReport(id,key);delete retryKeys.current[id];setNotice(message)};
 const download=()=>{if(!r)return;const url=URL.createObjectURL(new Blob([r.content],{type:"text/markdown"}));const a=document.createElement("a");a.href=url;a.download=`${r.id}-v${r.version??"current"}.md`;a.click();URL.revokeObjectURL(url)};
 return <div className="page"><PageHeader title="Reports" description="Persisted, versioned Markdown artifacts from the backend." action={<Button disabled={!task||!reporter} title={!task?"A backend task is required":!reporter?"An enabled read-only reporter AgentProfile is required":undefined} onClick={()=>{setTaskId(task?.id??"");setAgentId(reporter?.id??"");setCreateKey(newIdempotencyKey());setCreating(true)}}><FilePlus2 size={15}/>Generate report</Button>}/>
 {notice&&<Notice tone="success">{notice}</Notice>}{error&&<Notice tone="error">{error}</Notice>}
 <div className="report-layout"><aside className="report-list"><div className="list-heading">All reports<Badge>{p.data.reports.length}</Badge></div>{p.data.reports.map(x=><button key={x.id} className={r?.id===x.id?"selected":""} onClick={()=>p.selectReport(x.id)}><span className="report-icon"><FileText size={17}/></span><span><strong>{x.title}</strong><small>Version {x.version??"none"} ? Attempt {x.attemptCount} ? {x.updatedAt}</small></span><Status value={x.status}/></button>)}{p.data.reports.length===0&&<Empty title="No reports" detail="Generate a report from a backend task and an enabled read-only Reporter profile."/>}</aside>
 <section className="report-document">{r?<><header className="report-document-header"><div><span className="eyebrow">{r.id} ? VERSION {r.version??"none"} ? {r.generationMode??"PENDING MODE"} ? ATTEMPT {r.attemptCount}</span><h2>{r.title}</h2>{r.sessionId&&<button className="text-button" onClick={()=>p.selectSession(r.sessionId)}>Open source session</button>}</div><Status value={r.status}/></header>
 {(r.status==="queued"||r.status==="running")&&<Notice><strong>{r.status==="queued"?"Report queued.":"Report generation is running."}</strong> The durable event stream refreshes this view as the worker advances the Report. A second generation request is refused with <code>report.in_progress</code>; this page does not start another run.</Notice>}
 <section className="panel lease-panel"><h3>Lease and attempts</h3><p className="muted-copy">One report attempt has one owner across control-plane processes. The holder below is observed from the durable stream; the backend exposes no lease read route, so an expiry can only be quoted from the refusal hint of a conflicting run.</p>
 <table className="data-table"><tbody>
  <tr><th>Status</th><td><Status value={r.status}/></td></tr>
  <tr><th>Attempts</th><td>{r.attemptCount}</td></tr>
  <tr><th>Lease holder</th><td>{lease?lease.holder:"Not observed: no lease transition or conflicting run has been seen"}</td></tr>
  <tr><th>Lease expiry</th><td>{lease?"Not projected: there is no lease read route; a conflicting run quotes it in its hint":"Not projected: there is no lease read route"}</td></tr>
  <tr><th>Last observed transition</th><td>{lease?`${lease.kind} · ${lease.holder}${lease.displacedAttempt!==null?` · displaced attempt ${lease.displacedAttempt}`:""} · ${lease.observedAt}`:"None on this stream"}</td></tr>
 </tbody></table>
 {r.status==="queued"||r.status==="running"?<p className="muted-copy">Lease state: in progress.</p>:null}
 </section>
 {r.status==="failed"&&<div className="report-failed"><Notice tone="error"><strong>Generation failed</strong><br/>{r.error??"The backend did not persist failure details."}</Notice><Button disabled={pending} onClick={()=>void run(()=>retry(r.id,"Retry queued. The durable event stream will refresh the Report."))}><RotateCcw size={15}/>{pending?"Retrying?":"Retry report"}</Button><p>The previous successful Artifact remains available.</p></div>}
 {r.contentError&&<Notice tone="error">{r.contentError}</Notice>}{r.content&&<><div className="report-references"><span>Grounded in</span>{r.evidenceIds.map(id=><button key={id} onClick={()=>p.selectEvidence(id)}>{shortId(id)}</button>)}</div><article className="markdown-preview">{r.content.split("\n").map((line,i)=>line.startsWith("# ")?<h1 key={i}>{line.slice(2)}</h1>:line.startsWith("## ")?<h2 key={i}>{line.slice(3)}</h2>:line.startsWith("- ")?<li key={i}>{line.slice(2)}</li>:line?<p key={i}>{line}</p>:<br key={i}/>)}</article></>}
 {r.status==="completed"&&r.version!==null&&r.version>0&&<Button variant="outline" disabled={pending} onClick={()=>void run(()=>retry(r.id,"Regeneration queued. The durable event stream will refresh the new revision."))}><RotateCcw size={15}/>Regenerate revision</Button>}
 </>:<Empty title="No report selected" detail="Choose a report or generate one from a backend task."/>}</section></div>
 <div className="editor-footer"><span/>{r?.status==="completed"&&<Button variant="outline" onClick={download}><Download size={15}/>Export Markdown</Button>}</div>
 {creating&&<div className="modal-layer"><button className="drawer-scrim" aria-label="Cancel report generation" onClick={()=>setCreating(false)}/><form className="dialog" onSubmit={e=>{e.preventDefault();void run(async()=>{const id=await p.createReport(taskId,agentId,title,[],createKey);setCreateKey(newIdempotencyKey());p.selectReport(id);setCreating(false);setNotice("Report queued. The durable worker and event stream will advance it to a terminal state.")})}}><div className="dialog-heading"><div><h2>Generate report</h2><p>The backend returns 202, runs the Reporter asynchronously, and persists each terminal revision.</p></div><Button type="button" variant="ghost" size="icon-sm" aria-label="Close" onClick={()=>setCreating(false)}><X size={17}/></Button></div><Field label="Title"><input required value={title} onChange={e=>{setTitle(e.target.value);setCreateKey(newIdempotencyKey())}}/></Field><Field label="Task"><select value={taskId} onChange={e=>{setTaskId(e.target.value);setCreateKey(newIdempotencyKey())}}>{p.data.tasks.map(item=><option value={item.id} key={item.id}>{item.goal}</option>)}</select></Field><Field label="Reporter"><select value={agentId} onChange={e=>{setAgentId(e.target.value);setCreateKey(newIdempotencyKey())}}>{p.data.agents.filter(a=>a.readonly&&a.role==="reporter"&&a.enabled).map(a=><option value={a.id} key={a.id}>{a.name}</option>)}</select></Field><div className="dialog-actions"><Button type="button" variant="outline" onClick={()=>setCreating(false)}>Cancel</Button><Button type="submit" disabled={pending||!taskId||!agentId}>Generate</Button></div></form></div>}
 </div>
}

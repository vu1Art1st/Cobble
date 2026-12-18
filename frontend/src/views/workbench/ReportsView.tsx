import {Download,FilePlus2,FileText,RotateCcw,X} from "lucide-react";
import {useRef,useState} from "react";
import {Button} from "@/components/ui/Button";
import {Badge,Empty,Field,Notice,PageHeader,shortId,Status} from "@/components/workbench/Primitives";
import {errorText} from "@/lib/workbench-api";
import {newIdempotencyKey} from "@/lib/workbench/http";
import {WorkbenchApiError} from "@/lib/workbench/http";
import {enumLabel,formatDateTime,t} from "@/i18n";
import type {LeaseObservation,WorkbenchData} from "@/lib/workbench-types";
interface Props{data:WorkbenchData;selectedId:string;selectReport:(id:string)=>void;selectEvidence:(id:string)=>void;selectSession:(id:string)=>void;retryReport:(id:string,idempotencyKey:string)=>Promise<void>;createReport:(taskId:string,agentId:string,title:string,evidenceIds:string[],idempotencyKey:string)=>Promise<string>;leaseEvents:Record<string,LeaseObservation>}
export function ReportsView(p:Props){
 const[pending,setPending]=useState(false);const[notice,setNotice]=useState("");const[error,setError]=useState("");const[creating,setCreating]=useState(false);
 const retryKeys=useRef<Record<string,string>>({});
 const r=p.data.reports.find(x=>x.id===p.selectedId)??p.data.reports[0];
 const task=p.data.tasks.find(item=>item.id===r?.taskId)??p.data.tasks[0];
 const[taskId,setTaskId]=useState(task?.id??"");const[agentId,setAgentId]=useState("");const[title,setTitle]=useState(t("reports.defaultTitle"));
 const[createKey,setCreateKey]=useState(newIdempotencyKey);
 const reporter=p.data.agents.find(a=>a.readonly&&a.role==="reporter"&&a.enabled);
 const lease=r?p.leaseEvents[r.id]:undefined;
 const modeLabel=(value:string|null)=>value===null?t("reports.pendingMode"):value==="deterministic_fallback"?t("enum.mode.deterministic_fallback"):enumLabel(value);
 /**
  * `report.in_progress` is the backend's "another process owns this run" answer,
  * not a failure of this page. It is rendered as a state, and its hint carries
  * the live holder and expiry the read contract does not expose.
  */
 const run=async(operation:()=>Promise<void>)=>{setPending(true);setError("");setNotice("");try{await operation()}catch(cause){if(cause instanceof WorkbenchApiError&&cause.code==="report.in_progress"){setNotice(t("reports.alreadyInProgress", { hint: cause.hint??errorText(cause) }))}else{setError(errorText(cause))}}finally{setPending(false)}};
 const retry=async(id:string,message:string)=>{const key=retryKeys.current[id]??newIdempotencyKey();retryKeys.current[id]=key;await p.retryReport(id,key);delete retryKeys.current[id];setNotice(message)};
 const download=()=>{if(!r)return;const url=URL.createObjectURL(new Blob([r.content],{type:"text/markdown"}));const a=document.createElement("a");a.href=url;a.download=`${r.id}-v${r.version??"current"}.md`;a.click();URL.revokeObjectURL(url)};
 return <div className="page"><PageHeader title={t("reports.title")} description={t("reports.description")} action={<Button disabled={!task||!reporter} title={!task?t("reports.generateTaskRequired"):!reporter?t("reports.generateReporterRequired"):undefined} onClick={()=>{setTaskId(task?.id??"");setAgentId(reporter?.id??"");setCreateKey(newIdempotencyKey());setCreating(true)}}><FilePlus2 size={15}/>{t("reports.generate")}</Button>}/>
 {notice&&<Notice tone="success">{notice}</Notice>}{error&&<Notice tone="error">{error}</Notice>}
 <div className="report-layout"><aside className="report-list"><div className="list-heading">{t("reports.allReports")}<Badge>{p.data.reports.length}</Badge></div>{p.data.reports.map(x=><button key={x.id} className={r?.id===x.id?"selected":""} onClick={()=>p.selectReport(x.id)}><span className="report-icon"><FileText size={17}/></span><span><strong>{x.title}</strong><small>{t("reports.reportMeta", { version: x.version??t("reports.versionNone"), attempt: x.attemptCount, updatedAt: x.updatedAt })}</small></span><Status value={x.status}/></button>)}{p.data.reports.length===0&&<Empty title={t("reports.noReports")} detail={t("reports.noReportsDetail")}/>}</aside>
 <section className="report-document">{r?<><header className="report-document-header"><div><span className="eyebrow">{t("reports.documentMeta", { id: r.id, version: r.version??t("reports.versionNone"), mode: modeLabel(r.generationMode), attempt: r.attemptCount })}</span><h2>{r.title}</h2>{r.sessionId&&<button className="text-button" onClick={()=>p.selectSession(r.sessionId)}>{t("reports.openSourceSession")}</button>}</div><Status value={r.status}/></header>
 {(r.status==="queued"||r.status==="running")&&<Notice><strong>{r.status==="queued"?t("reports.queued"):t("reports.running")}</strong> {t("reports.liveNotice")}</Notice>}
 <section className="panel lease-panel"><h3>{t("reports.lease.title")}</h3><p className="muted-copy">{t("reports.lease.description")}</p>
 <table className="data-table"><tbody>
  <tr><th>{t("reports.lease.status")}</th><td><Status value={r.status}/></td></tr>
  <tr><th>{t("reports.lease.attempts")}</th><td>{r.attemptCount}</td></tr>
  <tr><th>{t("reports.lease.holder")}</th><td>{lease?lease.holder:t("reports.lease.holderObserved")}</td></tr>
  <tr><th>{t("reports.lease.expiry")}</th><td>{lease?t("reports.lease.expiryHint"):t("reports.lease.holderNotProjected")}</td></tr>
  <tr><th>{t("reports.lease.transition")}</th><td>{lease?t("reports.leaseTransition", { kind: enumLabel(lease.kind), holder: lease.holder, displaced: lease.displacedAttempt!==null?t("reports.leaseTransitionDisplaced", { attempt: lease.displacedAttempt }):"", observedAt: formatDateTime(lease.observedAt) }):t("reports.lease.noneOnStream")}</td></tr>
 </tbody></table>
 {r.status==="queued"||r.status==="running"?<p className="muted-copy">{t("reports.lease.inProgress")}</p>:null}
 </section>
 {r.status==="failed"&&<div className="report-failed"><Notice tone="error"><strong>{t("reports.failed")}</strong><br/>{r.error??t("reports.failedDetail")}</Notice><Button disabled={pending} onClick={()=>void run(()=>retry(r.id,t("reports.retryQueued")))}><RotateCcw size={15}/>{pending?t("reports.retrying"):t("reports.retry")}</Button><p>{t("reports.previousArtifact")}</p></div>}
 {r.contentError&&<Notice tone="error">{r.contentError}</Notice>}{r.content&&<><div className="report-references"><span>{t("reports.groundedIn")}</span>{r.evidenceIds.map(id=><button key={id} onClick={()=>p.selectEvidence(id)}>{shortId(id)}</button>)}</div><article className="markdown-preview">{r.content.split("\n").map((line,i)=>line.startsWith("# ")?<h1 key={i}>{line.slice(2)}</h1>:line.startsWith("## ")?<h2 key={i}>{line.slice(3)}</h2>:line.startsWith("- ")?<li key={i}>{line.slice(2)}</li>:line?<p key={i}>{line}</p>:<br key={i}/>)}</article></>}
 {r.status==="completed"&&r.version!==null&&r.version>0&&<Button variant="outline" disabled={pending} onClick={()=>void run(()=>retry(r.id,t("reports.regenerationQueued")))}><RotateCcw size={15}/>{t("reports.regenerate")}</Button>}
 </>:<Empty title={t("reports.noSelected")} detail={t("reports.noSelectedDetail")}/>}</section></div>
 <div className="editor-footer"><span/>{r?.status==="completed"&&<Button variant="outline" onClick={download}><Download size={15}/>{t("reports.exportMarkdown")}</Button>}</div>
 {creating&&<div className="modal-layer"><button className="drawer-scrim" aria-label={t("reports.cancelGenerationAria")} onClick={()=>setCreating(false)}/><form className="dialog" onSubmit={e=>{e.preventDefault();void run(async()=>{const id=await p.createReport(taskId,agentId,title,[],createKey);setCreateKey(newIdempotencyKey());p.selectReport(id);setCreating(false);setNotice(t("reports.generationQueued"))})}}><div className="dialog-heading"><div><h2>{t("reports.generateTitle")}</h2><p>{t("reports.generateDialogDescription")}</p></div><Button type="button" variant="ghost" size="icon-sm" aria-label={t("common.close")} onClick={()=>setCreating(false)}><X size={17}/></Button></div><Field label={t("reports.field.title")}><input required value={title} onChange={e=>{setTitle(e.target.value);setCreateKey(newIdempotencyKey())}}/></Field><Field label={t("reports.field.task")}><select value={taskId} onChange={e=>{setTaskId(e.target.value);setCreateKey(newIdempotencyKey())}}>{p.data.tasks.map(item=><option value={item.id} key={item.id}>{item.goal}</option>)}</select></Field><Field label={t("reports.field.reporter")}><select value={agentId} onChange={e=>{setAgentId(e.target.value);setCreateKey(newIdempotencyKey())}}>{p.data.agents.filter(a=>a.readonly&&a.role==="reporter"&&a.enabled).map(a=><option value={a.id} key={a.id}>{a.name}</option>)}</select></Field><div className="dialog-actions"><Button type="button" variant="outline" onClick={()=>setCreating(false)}>{t("common.cancel")}</Button><Button type="submit" disabled={pending||!taskId||!agentId}>{t("reports.generateSubmit")}</Button></div></form></div>}
 </div>
}

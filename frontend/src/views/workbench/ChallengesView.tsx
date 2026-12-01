import {FileUp,FlaskConical,Send,Search,ShieldCheck} from "lucide-react";
import {useState} from "react";
import {Button} from "@/components/ui/Button";
import {Badge,Empty,Notice,PageHeader,Status} from "@/components/workbench/Primitives";
import {errorText} from "@/lib/workbench-api";
import type {ChallengeImportRequest,BundleFileRequest} from "@/lib/workbench/contracts";
import type {CandidateFlag,FlagLedger,FlagSubmission,WorkbenchData} from "@/lib/workbench-types";
interface Props{
 data:WorkbenchData;selectSession:(id:string)=>void;newSession:(id:string)=>void;
 importBundle:(request:ChallengeImportRequest,idempotencyKey:string)=>Promise<{challenge:{id:string};case_id:string;attachment_ids:string[]}>;
 getFlagLedger:(challengeId:string,signal?:AbortSignal)=>Promise<FlagLedger>;
 createCandidate:(challengeId:string,request:{source_fact_id:number;flag:string;body:string},idempotencyKey:string)=>Promise<CandidateFlag>;
 groundCandidate:(challengeId:string,candidateId:number,idempotencyKey:string)=>Promise<{grounded:boolean;status:string;candidate:CandidateFlag}>;
 rejectCandidate:(challengeId:string,candidateId:number,reason:string,idempotencyKey:string)=>Promise<CandidateFlag>;
 submitFlag:(challengeId:string,candidateId:number,idempotencyKey:string)=>Promise<FlagSubmission>;
 reload:()=>Promise<void>;
}
/** Read one file as the base64 the import route takes. */
const readFile=(file:File)=>new Promise<BundleFileRequest>((resolve,reject)=>{const reader=new FileReader();reader.onerror=()=>reject(new Error(`Could not read ${file.name}`));reader.onload=()=>{const text=typeof reader.result==="string"?reader.result:"";resolve({filename:file.name,mime_type:file.type||"application/octet-stream",content_base64:text.slice(text.indexOf(",")+1)})};reader.readAsDataURL(file)});
/** Core's verdict for a candidate is the only thing that makes it submittable. */
const groundedStatuses=new Set(["grounded_direct","verified_replay","grounded_literal"]);
/**
 * Challenges: the durable Project/Challenge facts, the real bundle import route,
 * and core's flag ledger - now a write path.
 *
 * Every flag write is a real core operation, made under one Idempotency-Key per
 * operator intent. The screen never decides an outcome: grounding, rejection and
 * the platform's verdict all come back from core and are rendered as returned.
 */
export function ChallengesView(p:Props){
 const data=p.data;
 const[q,setQ]=useState("");const[env,setEnv]=useState("production");
 const[open,setOpen]=useState(false);const[busy,setBusy]=useState(false);const[error,setError]=useState("");const[done,setDone]=useState("");
 const[title,setTitle]=useState("");const[caseName,setCaseName]=useState("");const[category,setCategory]=useState("");const[score,setScore]=useState("0");const[flagFormat,setFlagFormat]=useState("");const[projectId,setProjectId]=useState("");const[files,setFiles]=useState<File[]>([]);
 const[ledgerId,setLedgerId]=useState("");const[ledger,setLedger]=useState<FlagLedger|null>(null);const[ledgerError,setLedgerError]=useState("");
 // Phase 4A write state. Each pending operation owns one key; a retry reuses it.
 const[sourceFact,setSourceFact]=useState("");const[flagDraft,setFlagDraft]=useState("");const[bodyDraft,setBodyDraft]=useState("");
 const[writeKey,setWriteKey]=useState("");const[writeBusy,setWriteBusy]=useState(false);
 const[writeError,setWriteError]=useState("");const[writeDone,setWriteDone]=useState("");
 const[rejectFor,setRejectFor]=useState<number|null>(null);const[rejectReason,setRejectReason]=useState("");
 const[submission,setSubmission]=useState<FlagSubmission|null>(null);
 const rows=data.challenges.filter(c=>c.environment===env&&`${c.title} ${c.source} ${c.project} ${c.category}`.toLowerCase().includes(q.toLowerCase()));
 const project=data.projects.find(item=>item.id===(projectId||(data.projects[0]?.id??"")));
 const activeChallenge=data.challenges.find(c=>c.id===ledgerId)??null;
 const submit=async()=>{
  setError("");setDone("");
  if(!project){setError("A Challenge must belong to a Project, and no Project is available.");return}
  if(!title.trim()||!caseName.trim()){setError("Title and case name are required: core records the case the bundle is imported into.");return}
  setBusy(true);
  try{
   // Files are read for this one intent; the key is minted once for it.
   const encoded=await Promise.all(files.map(readFile));
   const result=await p.importBundle({project_id:project.id,case_name:caseName.trim(),title:title.trim(),category:category.trim(),score:Number(score)||0,flag_format:flagFormat.trim(),files:encoded},crypto.randomUUID());
   setDone(`Imported ${result.challenge.id} with ${result.attachment_ids.length} attachment(s) into case ${result.case_id}.`);
   setOpen(false);setTitle("");setCaseName("");setCategory("");setScore("0");setFlagFormat("");setFiles([]);await p.reload();
  }catch(cause){setError(errorText(cause))}
  finally{setBusy(false)}
 };
 const openLedger=async(id:string)=>{
  setLedgerId(id);setLedger(null);setLedgerError("");
  setWriteError("");setWriteDone("");setRejectFor(null);setSubmission(null);
  try{setLedger(await p.getFlagLedger(id))}
  catch(cause){setLedgerError(errorText(cause))}
 };
 /** Refresh the ledger after a write so the screen shows core's row, not ours. */
 const refreshLedger=async(id:string)=>{
  try{setLedger(await p.getFlagLedger(id))}catch(cause){setLedgerError(errorText(cause))}
  await p.reload();
 };
 /**
  * One write intent. The key is minted before the call and reused by a retry, so
  * a transport failure replays rather than creating a second fact.
  */
 const write=async(operation:(key:string)=>Promise<string>)=>{
  setWriteError("");setWriteDone("");setSubmission(null);
  const key=writeKey||crypto.randomUUID();setWriteKey(key);setWriteBusy(true);
  try{const message=await operation(key);setWriteKey("");setWriteDone(message);await refreshLedger(ledgerId)}
  catch(cause){setWriteError(errorText(cause))}
  finally{setWriteBusy(false)}
 };
 const recordCandidate=()=>void write(async key=>{
  const fact=Number(sourceFact);
  if(!Number.isInteger(fact)||fact<=0){throw new Error("source_fact_id must be the positive id of the fact the literal came from; core refuses a literal with no provenance.")}
  if(!flagDraft.trim()){throw new Error("A flag literal is required.")}
  const candidate=await p.createCandidate(ledgerId,{source_fact_id:fact,flag:flagDraft.trim(),body:bodyDraft.trim()},key);
  setFlagDraft("");setBodyDraft("");setSourceFact("");
  return `Core recorded candidate #${candidate.id} (status ${candidate.status}).`;
 });
 const ground=(candidate:CandidateFlag)=>void write(async key=>{
  const result=await p.groundCandidate(ledgerId,candidate.id,key);
  return `Core answered: ${result.status} (grounded=${result.grounded}).`;
 });
 const reject=()=>void write(async key=>{
  if(rejectFor===null){throw new Error("Choose a candidate to reject.")}
  const candidate=await p.rejectCandidate(ledgerId,rejectFor,rejectReason.trim(),key);
  setRejectFor(null);setRejectReason("");
  return `Core rejected candidate #${candidate.id} (status ${candidate.status}).`;
 });
 const submitToPlatform=(candidate:CandidateFlag)=>void write(async key=>{
  const row=await p.submitFlag(ledgerId,candidate.id,key);
  setSubmission(row);
  return `The platform answered for candidate #${candidate.id}: ${row.status}, score ${row.score}.`;
 });
 return <div className="page"><PageHeader title="Challenges" description="Project and Challenge facts from core, bundle import, and core's writable flag ledger." action={<Button onClick={()=>setOpen(!open)}><FileUp size={15}/>Import bundle</Button>}/>
 <Notice>Project, category, score, flag format, linked cases and attachments come from the durable Challenge DTO. The ledger below is core's own candidate and submission record; it is now writable through the Phase 4 routes.</Notice>
 {error&&<Notice tone="error">{error}</Notice>}{done&&<Notice>{done}</Notice>}
 {open&&<section className="panel"><h3>Import a bundle</h3><p>Files are read in the browser and posted as base64 to <code>POST /api/v1/workbench/challenges/import-bundle</code>, which creates the Case, the Challenge and the attachments in core.</p>
 <div className="form-grid">
  <label>Project<select aria-label="Import project" value={project?.id??""} onChange={e=>setProjectId(e.target.value)}>{data.projects.map(item=><option key={item.id} value={item.id}>{item.name} · {item.environment}</option>)}</select></label>
  <label>Case name<input aria-label="Case name" value={caseName} onChange={e=>setCaseName(e.target.value)} placeholder="e.g. web-01"/></label>
  <label>Title<input aria-label="Challenge title" value={title} onChange={e=>setTitle(e.target.value)}/></label>
  <label>Category<input aria-label="Category" value={category} onChange={e=>setCategory(e.target.value)} placeholder="e.g. web"/></label>
  <label>Score<input aria-label="Score" type="number" min={0} value={score} onChange={e=>setScore(e.target.value)}/></label>
  <label>Flag format<input aria-label="Flag format" value={flagFormat} onChange={e=>setFlagFormat(e.target.value)} placeholder="e.g. flag{...}"/></label>
  <label>Attachments<input aria-label="Bundle files" type="file" multiple onChange={e=>setFiles(Array.from(e.target.files??[]))}/></label>
 </div>
 <div className="panel-actions"><Button disabled={busy||!data.projects.length} onClick={()=>void submit()}>{busy?"Importing…":"Import"}</Button><Button variant="ghost" onClick={()=>setOpen(false)}>Cancel</Button></div>
 {!data.projects.length&&<Notice tone="error">No Project is projected for this environment, so a bundle cannot be imported.</Notice>}</section>}
 <div className="table-toolbar"><div className="filter-search"><Search size={16}/><input aria-label="Search challenges" placeholder="Search challenges" value={q} onChange={e=>setQ(e.target.value)}/></div><select aria-label="Filter environment" value={env} onChange={e=>setEnv(e.target.value)}><option value="production">Production</option><option value="test">Test</option></select></div>
 <div className="challenge-list">{rows.map(c=><article className="challenge-row" key={c.id}><div className="challenge-main"><div className="challenge-title-line"><h2>{c.title}</h2><Status value={c.status}/></div><p>{c.source}<span>?</span>challenge {c.id}</p><div className="challenge-tags"><span>{c.project}</span><span>{c.category||"Uncategorized"}</span><span>{c.points===null?"Score not projected":`${c.points} pts`}</span><code>{c.flagFormat||"No flag format"}</code><span>{c.attachments??0} attachments</span></div></div><div className="challenge-submission"><span>Latest submission</span><strong>{c.submission}</strong><small>{c.caseIds.length} linked case{c.caseIds.length===1?"":"s"}</small></div><div className="challenge-actions"><Button size="sm" variant="ghost" onClick={()=>void openLedger(c.id)}><FlaskConical size={14}/>Ledger</Button><Button size="icon-sm" variant="ghost" aria-label={`Submit a flag for ${c.title}`} title={c.externalId?"Open the ledger to submit a grounded candidate":"This Challenge has no external_id, so core would refuse a submission with submission.provider_unavailable"} onClick={()=>void openLedger(c.id)}><Send size={15}/></Button></div></article>)}
 {rows.length===0&&<Empty title="No challenges in this environment" detail="Import a bundle, or select the other environment."/>}</div>
 {ledgerId&&<section className="panel"><h3>Flag ledger <code>{ledgerId}</code></h3>
 {ledgerError&&<Notice tone="error">{ledgerError}</Notice>}
 {writeError&&<Notice tone="error">{writeError}</Notice>}{writeDone&&<Notice tone="success">{writeDone}</Notice>}
 {submission&&<Notice tone={submission.status==="accepted"?"success":"error"}><strong>Core recorded submission #{submission.id}.</strong> The platform answered <strong>{submission.status}</strong> for <code>{submission.flag}</code>, score <strong>{submission.score}</strong>. This result comes from core, not from this page.</Notice>}
 {activeChallenge&&!activeChallenge.externalId&&<Notice>This Challenge has no <code>external_id</code>, so core will refuse a submission with <code>submission.provider_unavailable</code> instead of inventing a verdict.</Notice>}
 {ledger&&<>
  <h4>Record a candidate</h4>
  <p className="muted-copy">A candidate must name the fact its literal came from. <code>source_fact_id</code> is the positive id of that fact; core's verification path is the only thing that decides whether the candidate is grounded.</p>
  <div className="form-grid">
   <label>Source fact id<input aria-label="Source fact id" type="number" min={1} value={sourceFact} onChange={e=>setSourceFact(e.target.value)} placeholder="fact id"/></label>
   <label>Flag literal<input aria-label="Flag literal" value={flagDraft} onChange={e=>setFlagDraft(e.target.value)} placeholder={activeChallenge?.flagFormat||"flag{...}"}/></label>
   <label>Note<input aria-label="Candidate note" value={bodyDraft} onChange={e=>setBodyDraft(e.target.value)} placeholder="where it came from"/></label>
  </div>
  <div className="panel-actions"><Button disabled={writeBusy} onClick={()=>void recordCandidate()}>{writeBusy?"Writing…":"Record candidate"}</Button></div>
  <h4>Candidates <Badge>{ledger.candidates.length}</Badge></h4>
  {ledger.candidates.length===0?<p>Core recorded no candidate flags for this Challenge.</p>:<table className="data-table"><thead><tr><th>Flag</th><th>Status</th><th>Direct</th><th>Derivations</th><th>Source fact</th><th>Actions</th></tr></thead><tbody>{ledger.candidates.map(c=>{const grounded=groundedStatuses.has(c.status);return <tr key={c.id}><td><code>{c.flag}</code><span className="table-secondary">{c.body}</span></td><td><Status value={c.status}/></td><td>{c.directVerified?"Verified in core":"Not directly verified"}</td><td>{c.derivations.length===0?"None":c.derivations.map(d=>`${d.relation} (${d.confidence})`).join(", ")}</td><td>{c.sourceFactId}</td><td className="row-actions"><Button size="sm" variant="ghost" disabled={writeBusy||c.status==="rejected"} title={c.status==="rejected"?"Core already rejected this candidate":undefined} onClick={()=>ground(c)}><ShieldCheck size={14}/>Ground</Button><Button size="sm" variant="ghost" disabled={writeBusy||c.status==="rejected"} title={c.status==="rejected"?"Core already rejected this candidate":undefined} onClick={()=>{setRejectFor(c.id);setRejectReason("")}}>Reject</Button><Button size="sm" variant="ghost" disabled={writeBusy||!grounded} title={grounded?"Submit this grounded candidate to the platform":"Core only submits a grounded candidate; ground it first"} onClick={()=>void submitToPlatform(c)}><Send size={14}/>Submit</Button></td></tr>})}</tbody></table>}
  {rejectFor!==null&&<div className="panel"><h4>Reject candidate #{rejectFor}</h4><p className="muted-copy">The reason is stored with the candidate; core records the rejection and refuses later submissions of it.</p><div className="form-grid"><label>Reason<input aria-label="Rejection reason" value={rejectReason} onChange={e=>setRejectReason(e.target.value)} placeholder="why this literal is refused"/></label></div><div className="panel-actions"><Button disabled={writeBusy} onClick={()=>void reject()}>Confirm reject</Button><Button variant="ghost" onClick={()=>setRejectFor(null)}>Cancel</Button></div></div>}
  <h4>Submissions <Badge>{ledger.submissions.length}</Badge></h4>
  {ledger.submissions.length===0?<p>Core recorded no submissions for this Challenge.</p>:<table className="data-table"><thead><tr><th>Flag</th><th>Status</th><th>Score</th></tr></thead><tbody>{ledger.submissions.map(row=><tr key={row.id}><td><code>{row.flag}</code></td><td><Status value={row.status}/></td><td>{row.score}</td></tr>)}</tbody></table>}
 </>}
 </section>}
 </div>
}

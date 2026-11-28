import {FileUp,FlaskConical,Send,Search} from "lucide-react";
import {useState} from "react";
import {Button} from "@/components/ui/Button";
import {Badge,Empty,Notice,PageHeader,Status} from "@/components/workbench/Primitives";
import type {ChallengeImportRequest,BundleFileRequest} from "@/lib/workbench/contracts";
import type {FlagLedger,WorkbenchData} from "@/lib/workbench-types";
interface Props{
 data:WorkbenchData;selectSession:(id:string)=>void;newSession:(id:string)=>void;
 importBundle:(request:ChallengeImportRequest,idempotencyKey:string)=>Promise<{challenge:{id:string};case_id:string;attachment_ids:string[]}>;
 getFlagLedger:(challengeId:string,signal?:AbortSignal)=>Promise<FlagLedger>;
 reload:()=>Promise<void>;
}
/** Read one file as the base64 the import route takes. */
const readFile=(file:File)=>new Promise<BundleFileRequest>((resolve,reject)=>{const reader=new FileReader();reader.onerror=()=>reject(new Error(`Could not read ${file.name}`));reader.onload=()=>{const text=typeof reader.result==="string"?reader.result:"";resolve({filename:file.name,mime_type:file.type||"application/octet-stream",content_base64:text.slice(text.indexOf(",")+1)})};reader.readAsDataURL(file)});
/**
 * Challenges: the durable Project/Challenge facts, the real bundle import route,
 * and core's flag ledger. Importing a bundle is a genuine write - the file
 * contents are posted as base64 and the response is the Challenge core created.
 * The flag ledger is a read; creating, grounding or rejecting a candidate and
 * submitting a flag are the writes the backend does not serve, so those controls
 * name the endpoint that is missing instead of failing as if they were broken.
 */
export function ChallengesView(p:Props){
 const data=p.data;
 const[q,setQ]=useState("");const[env,setEnv]=useState("production");
 const[open,setOpen]=useState(false);const[busy,setBusy]=useState(false);const[error,setError]=useState("");const[done,setDone]=useState("");
 const[title,setTitle]=useState("");const[caseName,setCaseName]=useState("");const[category,setCategory]=useState("");const[score,setScore]=useState("0");const[flagFormat,setFlagFormat]=useState("");const[projectId,setProjectId]=useState("");const[files,setFiles]=useState<File[]>([]);
 const[ledgerId,setLedgerId]=useState("");const[ledger,setLedger]=useState<FlagLedger|null>(null);const[ledgerError,setLedgerError]=useState("");
 const rows=data.challenges.filter(c=>c.environment===env&&`${c.title} ${c.source} ${c.project} ${c.category}`.toLowerCase().includes(q.toLowerCase()));
 const project=data.projects.find(item=>item.id===(projectId||(data.projects[0]?.id??"")));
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
  }catch(cause){setError(cause instanceof Error?`${cause.message}${"detail" in cause&&typeof cause.detail==="string"?` | ${cause.detail}`:""}`:"The bundle import failed.")}
  finally{setBusy(false)}
 };
 const openLedger=async(id:string)=>{
  setLedgerId(id);setLedger(null);setLedgerError("");
  try{setLedger(await p.getFlagLedger(id))}
  catch(cause){setLedgerError(cause instanceof Error?cause.message:"The flag ledger could not be read.")}
 };
 const blockedFor=(key:string)=>data.capabilities.find(item=>item.key===key);
 return <div className="page"><PageHeader title="Challenges" description="Project and Challenge facts from core, bundle import, and core's flag ledger." action={<Button onClick={()=>setOpen(!open)}><FileUp size={15}/>Import bundle</Button>}/>
 <Notice>Project, category, score, flag format, linked cases and attachments come from the durable Challenge DTO. The ledger below is core's own candidate and submission record.</Notice>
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
 <div className="challenge-list">{rows.map(c=><article className="challenge-row" key={c.id}><div className="challenge-main"><div className="challenge-title-line"><h2>{c.title}</h2><Status value={c.status}/></div><p>{c.source}<span>?</span>challenge {c.id}</p><div className="challenge-tags"><span>{c.project}</span><span>{c.category||"Uncategorized"}</span><span>{c.points===null?"Score not projected":`${c.points} pts`}</span><code>{c.flagFormat||"No flag format"}</code><span>{c.attachments??0} attachments</span></div></div><div className="challenge-submission"><span>Latest submission</span><strong>{c.submission}</strong><small>{c.caseIds.length} linked case{c.caseIds.length===1?"":"s"}</small></div><div className="challenge-actions"><Button size="sm" variant="ghost" onClick={()=>void openLedger(c.id)}><FlaskConical size={14}/>Ledger</Button><Button size="icon-sm" variant="ghost" disabled aria-label={`Submission unavailable for ${c.title}`} title={`No route writes a submission: ${blockedFor("flag.submission")?.endpoint??"POST /api/v1/challenges/{challenge_id}/submissions"}`}><Send size={15}/></Button></div></article>)}
 {rows.length===0&&<Empty title="No challenges in this environment" detail="Import a bundle, or select the other environment."/>}</div>
 {ledgerId&&<section className="panel"><h3>Flag ledger <code>{ledgerId}</code></h3>
 {ledgerError&&<Notice tone="error">{ledgerError}</Notice>}
 {ledger&&<>
  <h4>Candidates <Badge>{ledger.candidates.length}</Badge></h4>
  {ledger.candidates.length===0?<p>Core recorded no candidate flags for this Challenge.</p>:<table className="data-table"><thead><tr><th>Flag</th><th>Status</th><th>Direct</th><th>Derivations</th><th>Source fact</th></tr></thead><tbody>{ledger.candidates.map(c=><tr key={c.id}><td><code>{c.flag}</code><span className="table-secondary">{c.body}</span></td><td><Status value={c.status}/></td><td>{c.directVerified?"Verified in core":"Not directly verified"}</td><td>{c.derivations.length===0?"None":c.derivations.map(d=>`${d.relation} (${d.confidence})`).join(", ")}</td><td>{c.sourceFactId}</td></tr>)}</tbody></table>}
  <h4>Submissions <Badge>{ledger.submissions.length}</Badge></h4>
  {ledger.submissions.length===0?<p>Core recorded no submissions for this Challenge.</p>:<table className="data-table"><thead><tr><th>Flag</th><th>Status</th><th>Score</th></tr></thead><tbody>{ledger.submissions.map(row=><tr key={row.id}><td><code>{row.flag}</code></td><td><Status value={row.status}/></td><td>{row.score}</td></tr>)}</tbody></table>}
  <Notice>Creating, grounding or rejecting a candidate, and submitting a flag, are the writes this backend does not serve. Candidate writes: <code>{blockedFor("flag.candidate_write")?.endpoint}</code>{blockedFor("flag.candidate_write")?.reason?` (${blockedFor("flag.candidate_write")?.reason})`:""}. Submissions: <code>{blockedFor("flag.submission")?.endpoint}</code>{blockedFor("flag.submission")?.reason?` (${blockedFor("flag.submission")?.reason})`:""}.</Notice>
 </>}
 </section>}
 </div>
}

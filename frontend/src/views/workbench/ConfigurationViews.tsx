import {Bot,CirclePlus,History,PlugZap,RefreshCw,Save,Server,ThumbsDown,ThumbsUp,Trash2,Wrench} from "lucide-react";
import {useEffect,useState} from "react";
import {Button} from "@/components/ui/Button";
import {Badge,Empty,Field,Notice,PageHeader,Status} from "@/components/workbench/Primitives";
import {errorText} from "@/lib/workbench-api";import {newIdempotencyKey} from "@/lib/workbench/http";
import type {AgentProfile,McpServer,ModelProfile,ValidationResult,WorkbenchData} from "@/lib/workbench-types";
import {dateLabel,failureText,jsonText} from "@/lib/workbench/contracts";
import type {ConfigurationVersionDto,GlobalAuditDto,McpToolCallRequest,McpToolDecisionDto,ToolCallResultDto,ToolDefinitionDto} from "@/lib/workbench/contracts";
type SaveState="idle"|"saving"|"saved"|"error";
const unavailable=(value:number|null)=>value===null?"Not projected":String(value);
const probeFailure=(result:ValidationResult)=>result.errors.length?result.errors.join(" | "):"The probe failed without a stable error code.";
const toolName=(value:Record<string,unknown>)=>typeof value.name==="string"?value.name:"Unnamed tool";
/**
 * Configuration resources are revisioned, and the backend serves the history,
 * a rollback to a named revision and a delete that refuses while the resource is
 * still in use. All three are real writes, so the panel offers them and reports
 * the backend's refusal instead of a generic failure.
 */
export interface ConfigLifecycle{
 listVersions:(id:string,signal?:AbortSignal)=>Promise<ConfigurationVersionDto[]>;
 deleteProfile:(id:string,revision:number,idempotencyKey:string)=>Promise<void>;
 rollbackProfile:(id:string,revision:number,expectedRevision:number,idempotencyKey:string)=>Promise<unknown>;
 reload:()=>Promise<void>;
}
function LifecyclePanel({kind,id,revision,lifecycle}:{kind:string;id:string;revision:number;lifecycle:ConfigLifecycle}){
 const[versions,setVersions]=useState<ConfigurationVersionDto[]|null>(null);const[busy,setBusy]=useState(false);const[error,setError]=useState("");const[done,setDone]=useState("");
 const canAct=Boolean(id)&&id!=="new";
 const load=async()=>{setError("");try{setVersions(await lifecycle.listVersions(id))}catch(cause){setError(errorText(cause))}};
 const rollback=async(target:number)=>{setBusy(true);setError("");setDone("");try{await lifecycle.rollbackProfile(id,target,revision,crypto.randomUUID());setDone(`Rolled ${kind} back to revision ${target}.`);await lifecycle.reload();await load()}catch(cause){setError(errorText(cause))}finally{setBusy(false)}};
 const remove=async()=>{setBusy(true);setError("");setDone("");try{await lifecycle.deleteProfile(id,revision,crypto.randomUUID());setDone(`Deleted ${kind} ${id}.`);await lifecycle.reload()}catch(cause){setError(`Delete refused: ${errorText(cause)}`)}finally{setBusy(false)}};
 return <div className="lifecycle-panel"><div className="section-heading"><div><h3>Revision history and lifecycle</h3><p>Rollback writes a new revision from a stored one. Delete is refused while the resource is in use.</p></div><Button variant="outline" size="sm" disabled={!canAct} onClick={()=>void load()}><History size={14}/>Load revisions</Button></div>
 {error&&<Notice tone="error">{error}</Notice>}{done&&<Notice tone="success">{done}</Notice>}
 {versions&&<table className="data-table"><thead><tr><th>Revision</th><th>Created</th><th>Validated</th><th/></tr></thead><tbody>{versions.map(version=><tr key={version.revision}><td><strong>{version.revision}</strong>{version.revision===revision&&<span className="table-secondary">current</span>}</td><td>{version.created_at}</td><td>{Object.keys(version.validation).length?"yes":"no"}</td><td><Button size="sm" variant="ghost" disabled={busy||version.revision===revision} onClick={()=>void rollback(version.revision)}>Roll back</Button></td></tr>)}</tbody></table>}
 <div className="panel-actions"><Button variant="outline" size="sm" disabled={!canAct||busy} onClick={()=>void remove()}><Trash2 size={14}/>Delete {kind}</Button></div></div>
}

/**
 * The tool catalog: native actions from the checksum-locked Cobble catalog and
 * MCP tools discovered for review. Authority comes from the backend's
 * `execution_allowed` and `allowlist_status`, so a discovered MCP tool is shown
 * as reviewable-but-not-executable rather than looking callable, and observed
 * ToolRun counts stay separate from the catalog's declarations.
 */
export function ToolsView({data,listToolDefinitions,getMcpTool,decideMcpTool,callMcpTool,getGlobalAudit,focusRunId,onClearFocus,onChanged}:{
 data:WorkbenchData;
 listToolDefinitions:(signal?:AbortSignal)=>Promise<ToolDefinitionDto[]>;
 getMcpTool:(definitionId:string,signal?:AbortSignal)=>Promise<McpToolDecisionDto>;
 decideMcpTool:(definitionId:string,decision:"approved"|"rejected",reason:string,etag:string,idempotencyKey:string)=>Promise<McpToolDecisionDto>;
 callMcpTool:(request:McpToolCallRequest,idempotencyKey:string)=>Promise<ToolCallResultDto>;
 getGlobalAudit:(signal?:AbortSignal)=>Promise<GlobalAuditDto>;
 focusRunId:string;onClearFocus:()=>void;onChanged:()=>Promise<void>;
}){
 const[definitions,setDefinitions]=useState<ToolDefinitionDto[]|null>(null);const[error,setError]=useState("");const[source,setSource]=useState("all");const[review,setReview]=useState("all");
 const[busy,setBusy]=useState("");const[decisionError,setDecisionError]=useState("");const[decisionDone,setDecisionDone]=useState("");const[rejectReason,setRejectReason]=useState("");
 const[audit,setAudit]=useState<GlobalAuditDto|null>(null);const[auditError,setAuditError]=useState("");
 const[caseId,setCaseId]=useState(data.cases[0]?.id??"");const[targetId,setTargetId]=useState("");const[argsText,setArgsText]=useState("{}");
 const[execBusy,setExecBusy]=useState(false);const[execError,setExecError]=useState("");const[execResult,setExecResult]=useState<ToolCallResultDto|null>(null);const[execKey,setExecKey]=useState("");
 const load=async(signal?:AbortSignal)=>{try{setDefinitions(await listToolDefinitions(signal));setError("")}catch(cause){if(!signal?.aborted)setError(errorText(cause))}};
 const loadAudit=async(signal?:AbortSignal)=>{try{setAudit(await getGlobalAudit(signal));setAuditError("")}catch(cause){if(!signal?.aborted)setAuditError(errorText(cause))}};
 useEffect(()=>{const controller=new AbortController();void load(controller.signal);void loadAudit(controller.signal);return()=>controller.abort()},[listToolDefinitions,getGlobalAudit]);
 const catalog=definitions??[];
 const rows=catalog.filter(item=>(source==="all"||item.source===source)&&(review==="all"||item.allowlist_status===review));
 const executable=catalog.filter(item=>item.execution_allowed).length;
 const pending=catalog.filter(item=>item.allowlist_status==="pending").length;
 const approved=catalog.filter(item=>item.source==="mcp"&&item.allowlist_status==="approved"&&item.execution_allowed);
 const target=approved.find(item=>item.id===targetId)??approved[0];
 const focused=data.toolRuns.find(run=>run.id===focusRunId);
 /**
  * A decision reads the definition first and sends its etag verbatim as
  * `If-Match`: the token pins the decision to the schema the reviewer actually
  * saw, and a rediscovery that changed it makes the token stale instead of
  * silently approving different arguments.
  */
 const decide=async(item:ToolDefinitionDto,decision:"approved"|"rejected")=>{
  setDecisionError("");setDecisionDone("");setBusy(`${item.id}:${decision}`);
  try{
   if(decision==="rejected"&&!rejectReason.trim())throw new Error("A rejection requires a reason; the backend refuses one without it.");
   const current=await getMcpTool(item.id);
   const result=await decideMcpTool(item.id,decision,rejectReason.trim(),current.etag,newIdempotencyKey());
   setRejectReason("");
   // Refresh before announcing the result: the notice means the row on screen
   // already shows core's new allowlist state, not that a request returned.
   await load();await loadAudit();await onChanged();
   setDecisionDone(`Core recorded ${decision} for ${item.name} (changed=${result.changed}, etag ${result.etag}).`);
  }catch(cause){setDecisionError(errorText(cause))}
  finally{setBusy("")}
 };
 /**
  * Execution is core's. The page parses the operator's JSON locally only to
  * refuse a malformed body before sending it; it never invents a result.
  */
 const execute=async(item:ToolDefinitionDto)=>{
  setExecError("");setExecResult(null);
  if(!caseId){setExecError("Executing a governed tool needs a Case; none is projected for this environment.");return}
  let parsed:Record<string,unknown>;
  try{const value=JSON.parse(argsText) as unknown;if(!value||typeof value!=="object"||Array.isArray(value))throw new Error("not an object");parsed=value as Record<string,unknown>}
  catch{setExecError("Arguments must be a JSON object. Nothing was executed.");return}
  const key=execKey||newIdempotencyKey();setExecKey(key);setExecBusy(true);
  try{setExecResult(await callMcpTool({case_id:caseId,definition_id:item.id,tool_name:item.name,arguments:parsed},key));setExecKey("");await onChanged()}
  catch(cause){setExecError(errorText(cause))}
  finally{setExecBusy(false)}
 };
 return <div className="page"><PageHeader title="Tools" description="The governed tool catalog, its allowlist state machine, and the runs Cobble recorded."/>
 {error&&<Notice tone="error">The tool catalog could not be read: {error}</Notice>}
 <div className="config-summary"><div><strong>{definitions===null?"Loading…":catalog.length}</strong><span>Catalog definitions</span></div><div><strong>{definitions===null?"Loading…":executable}</strong><span>Execution allowed</span></div><div><strong>{definitions===null?"Loading…":pending}</strong><span>Awaiting allowlist review</span></div><div><strong>{data.toolRuns.length}</strong><span>Observed runs</span></div></div>
 <Notice>A discovered MCP tool starts <code>pending</code> and is not executable. Approval is a decision bound to the reviewed <code>schema_sha256</code>; only an approved tool runs, and every run is persisted and audited.</Notice>
 {decisionError&&<Notice tone="error">{decisionError}</Notice>}{decisionDone&&<Notice tone="success">{decisionDone}</Notice>}
 <div className="table-toolbar"><div className="segmented-control">{["all","native","mcp"].map(v=><button className={source===v?"active":""} key={v} onClick={()=>setSource(v)}>{v==="all"?"All sources":v.toUpperCase()}</button>)}</div><select aria-label="Filter allowlist state" value={review} onChange={e=>setReview(e.target.value)}><option value="all">All allowlist states</option>{["pending","approved","rejected"].map(v=><option key={v} value={v}>{v}</option>)}</select><input aria-label="Reject reason" className="reject-reason" placeholder="Reason (required to reject)" value={rejectReason} onChange={e=>setRejectReason(e.target.value)}/><span className="toolbar-count">{rows.length} definitions</span></div>
 <div className="data-table-wrap"><table className="data-table"><thead><tr><th>Tool</th><th>Source</th><th>Namespace</th><th>Risk</th><th>Allowlist</th><th>Execution</th><th>Timeout</th><th>Schema</th><th>Review</th></tr></thead><tbody>{rows.map(item=><tr key={item.id}><td><strong>{item.name}</strong><span className="table-secondary">{item.description}</span></td><td><Badge>{item.source}</Badge>{item.server_id&&<span className="table-secondary">{item.server_id}</span>}</td><td>{item.namespace}<span className="table-secondary">{item.category}</span></td><td><Status value={item.risk}/></td><td><Status value={item.allowlist_status}/></td><td>{item.execution_allowed?"Core allows execution":"Not executable"}{item.writer?" · writer":""}{item.idempotent===false?" · not idempotent":""}</td><td>{item.timeout_ms===null?"Not declared":`${item.timeout_ms} ms`}</td><td>{item.schema_sha256?<code>{item.schema_sha256.slice(0,12)}…</code>:"No schema hash"}</td><td className="row-actions">{item.source!=="mcp"?"Native allowlist":item.allowlist_status==="pending"?<><Button size="sm" variant="ghost" disabled={Boolean(busy)} onClick={()=>void decide(item,"approved")}><ThumbsUp size={14}/>Approve</Button><Button size="sm" variant="ghost" disabled={Boolean(busy)} onClick={()=>void decide(item,"rejected")}><ThumbsDown size={14}/>Reject</Button></>:item.allowlist_status==="approved"?<span className="table-secondary">Approved{item.approved_by?` by ${item.approved_by}`:""}; reversing it needs a rediscovery</span>:<span className="table-secondary">Rejected: {item.rejection_reason??"no reason recorded"}; rediscover to review again</span>}</td></tr>)}</tbody></table>{definitions!==null&&rows.length===0&&<Empty title="No definitions match" detail="Clear the source or allowlist filter."/>}</div>
 <section className="panel"><h3>Execute an approved MCP tool</h3><p>Execution runs through ToolBroker and core as a first-class tool run: persisted, audited and evidence-bearing. A pending or rejected tool is listed above but cannot be called.</p>
 {approved.length===0?<Empty title="No executable MCP tools" detail="Approve a discovered MCP tool first; approval is a decision, not a formality."/>:<><div className="form-grid"><Field label="Case"><select aria-label="Execution case" value={caseId} onChange={e=>{setCaseId(e.target.value);setExecKey("")}}>{data.cases.map(item=><option key={item.id} value={item.id}>{item.name}</option>)}</select></Field><Field label="Approved tool"><select aria-label="Approved tool" value={target?.id??""} onChange={e=>{setTargetId(e.target.value);setExecKey("")}}>{approved.map(item=><option key={item.id} value={item.id}>{item.name} · {item.server_id??"mcp"}</option>)}</select></Field><div className="full-field"><Field label="Arguments (JSON)" hint="Sent verbatim to the reviewed tool schema; core records the run."><textarea aria-label="Tool arguments" rows={4} value={argsText} onChange={e=>{setArgsText(e.target.value);setExecKey("")}}/></Field></div></div>
 <div className="panel-actions"><Button disabled={execBusy||!target} onClick={()=>target&&void execute(target)}>{execBusy?"Executing…":"Execute tool"}</Button></div></>}
 {execError&&<Notice tone="error">{execError}</Notice>}
 {execResult&&<div className="execution-result"><Notice tone={execResult.ok?"success":"error"}><strong>Core answered: {execResult.status} (ok={String(execResult.ok)}).</strong> Run <code>{execResult.run_id}</code>. {execResult.summary}</Notice>
 <table className="data-table"><tbody><tr><th>Result size</th><td>{execResult.original_size} bytes</td></tr><tr><th>Truncated</th><td>{execResult.truncated?"Yes: core capped the payload":"No"}</td></tr><tr><th>Preview</th><td>{execResult.preview.length?<pre className="result-preview">{execResult.preview.join("\n")}</pre>:"No preview"}</td></tr><tr><th>Usage</th><td><code>{jsonText(execResult.usage)}</code></td></tr><tr><th>Failure</th><td>{execResult.error?failureText(execResult.error):"None"}</td></tr><tr><th>Arguments</th><td><code>{argsText.length>400?`${argsText.slice(0,400)}…`:argsText}</code></td></tr></tbody></table></div>}
 </section>
 <section className="panel"><h3>Global audit chain <Badge>{audit?.verification.event_count??0}</Badge></h3><p>MCP decisions belong to no Case, so core records them in the global append-only chain. The verification below is core's own answer about that chain.</p>
 {auditError?<Notice tone="error">{auditError}</Notice>:audit?<>{<Notice tone={audit.verification.ok?"success":"error"}>{audit.verification.ok?`Chain verified across ${audit.verification.event_count} event(s); last seq ${audit.verification.last_seq}.`:`Chain verification failed at seq ${audit.verification.first_bad_seq??"unknown"}: ${audit.verification.reason??"no reason reported"}`}</Notice>}{audit.events.length===0?<p>No global event has been recorded yet.</p>:<div className="data-table-wrap"><table className="data-table"><thead><tr><th>Seq</th><th>Kind</th><th>Actor</th><th>Recorded</th><th>Hash</th></tr></thead><tbody>{audit.events.slice(-10).reverse().map(event=><tr key={event.id}><td>{event.seq}</td><td><strong>{event.kind}</strong></td><td>{event.actor}</td><td>{dateLabel(event.created_at)}</td><td><code>{event.event_hash.slice(0,12)}…</code></td></tr>)}</tbody></table></div>}</>:null}
 </section>
 <section className="panel"><h3>Observed runs <Badge>{data.toolRuns.length}</Badge></h3><p>Catalog entries declare what Cobble may call; these rows are what it actually ran, read from the ToolRun projection.</p>
 {focusRunId&&<div className="focused-run"><Notice>{focused?`Showing tool run ${focusRunId} (${focused.tool} · ${focused.status}).`:`Tool run ${focusRunId} is not in the current backend projection; it may predate the loaded cases.`}</Notice><Button size="sm" variant="outline" onClick={onClearFocus}>Show all runs</Button></div>}
 {data.toolRuns.length===0?<Empty title="No observed runs" detail="No governed tool run is projected for the loaded cases."/>:<div className="data-table-wrap"><table className="data-table"><thead><tr><th>Run</th><th>Tool</th><th>Action</th><th>Status</th><th>Elapsed</th><th>Request</th><th>Summary</th></tr></thead><tbody>{data.toolRuns.filter(run=>!focusRunId||run.id===focusRunId).map(run=><tr key={run.id} className={run.id===focusRunId?"selected":""}><td><code>{run.id}</code></td><td>{run.tool}</td><td>{run.action}</td><td><Status value={run.status}/></td><td>{run.elapsedMs===null?"Not projected":`${run.elapsedMs} ms`}</td><td><code>{run.requestSha.slice(0,12)}…</code></td><td>{run.summary||run.error||"No summary recorded"}{run.truncated?" · truncated":""}</td></tr>)}</tbody></table></div>}
 </section></div>
}
export function ModelsView({data,saveModel,testModel,lifecycle}:{data:WorkbenchData;saveModel:(m:ModelProfile,k?:string,requestKey?:string)=>Promise<{id:string}>;testModel:(id:string)=>Promise<ValidationResult>;lifecycle:ConfigLifecycle}){
 const[id,setId]=useState(data.models[0]?.id??"");const selected=data.models.find(m=>m.id===id)??data.models[0];
 const[draft,setDraft]=useState(selected);const[key,setKey]=useState("");const[state,setState]=useState<SaveState>("idle");const[testing,setTesting]=useState(false);const[testResult,setTestResult]=useState("");const[error,setError]=useState("");const[saveKey,setSaveKey]=useState(newIdempotencyKey);
 const create=()=>setDraft({id:"new",name:"New profile",provider:"openai-compatible",baseUrl:"",model:"",credentialHint:"No credential configured",contextWindow:32768,maxTokens:4096,reasoning:"medium",timeout:60,retries:2,isDefault:false,enabled:true,revision:0,status:"unknown"});
 useEffect(()=>{setDraft(selected);setKey("");setState(current=>current==="saved"?current:"idle");setTestResult("")},[selected]);
 if(!draft)return <div className="page"><PageHeader title="Model profiles" description="Provider connections, generation limits and bounded live probes." action={<Button onClick={create}><CirclePlus size={15}/>New profile</Button>}/><Empty title="No model profiles" detail="Create a profile to connect a provider." action={<Button onClick={create}><CirclePlus size={15}/>Create profile</Button>}/></div>;
 const update=<K extends keyof ModelProfile>(k:K,v:ModelProfile[K])=>setDraft({...draft,[k]:v});
 const save=async()=>{setState("saving");setError("");try{const saved=await saveModel(draft,key||undefined,saveKey);setId(saved.id);setKey("");setSaveKey(newIdempotencyKey());setState("saved")}catch(cause){setError(errorText(cause));setState("error")}};
 const test=async()=>{setTesting(true);setTestResult("");try{const result=await testModel(draft.id);setTestResult(result.valid&&result.healthy?"Provider probe succeeded. The models endpoint responded and the one-token inference completed.":`Provider probe failed: ${probeFailure(result)}`)}catch(cause){setTestResult(errorText(cause))}finally{setTesting(false)}};
 return <div className="page"><PageHeader title="Model profiles" description="Provider connections, generation limits and bounded live probes." action={<Button onClick={create}><CirclePlus size={15}/>New profile</Button>}/>
 <div className="configuration-layout"><aside className="config-list"><div className="list-heading">Profiles<Badge>{data.models.length}</Badge></div>{data.models.map(m=><button key={m.id} className={draft.id===m.id?"selected":""} onClick={()=>setId(m.id)}><span className="config-icon">{m.provider.slice(0,1)}</span><span><strong>{m.name}</strong><small>{m.model}</small></span><Status value="unknown"/></button>)}</aside>
 <section className="config-editor"><div className="editor-heading"><div><h2>{draft.name}</h2><p>Credentials are write-only and never included in GET responses.</p></div><Badge tone="blue">Revision {draft.revision||"new"}</Badge></div>
 <div className="form-grid"><Field label="Profile name"><input value={draft.name} onChange={e=>update("name",e.target.value)}/></Field><Field label="Provider"><input value={draft.provider} onChange={e=>update("provider",e.target.value)}/></Field><Field label="Base URL"><input value={draft.baseUrl} onChange={e=>update("baseUrl",e.target.value)}/></Field><Field label="Model"><input value={draft.model} onChange={e=>update("model",e.target.value)}/></Field><Field label="API key" hint={draft.credentialHint}><input type="password" autoComplete="new-password" value={key} onChange={e=>setKey(e.target.value)} placeholder="Leave blank to keep current key"/></Field><Field label="Reasoning effort"><select value={draft.reasoning} onChange={e=>update("reasoning",e.target.value as ModelProfile["reasoning"])}><option>low</option><option>medium</option><option>high</option></select></Field><Field label="Context window"><input type="number" value={draft.contextWindow} onChange={e=>update("contextWindow",+e.target.value)}/></Field><Field label="Maximum output tokens"><input type="number" value={draft.maxTokens} onChange={e=>update("maxTokens",+e.target.value)}/></Field><Field label="Idle timeout (seconds)"><input type="number" value={draft.timeout} onChange={e=>update("timeout",+e.target.value)}/></Field><Field label="Retries"><input type="number" value={draft.retries} onChange={e=>update("retries",+e.target.value)}/></Field></div>
 {state==="saved"&&<Notice tone="success">Profile saved. API key field cleared.</Notice>}{state==="error"&&<Notice tone="error">Save failed. Your edits are preserved.<br/>{error}</Notice>}{testResult&&<Notice>{testResult}</Notice>}
 <div className="editor-footer"><span className="muted-copy">Validation performs a real models request and one-token inference. Global default is not provided by the backend.</span><div><Button variant="outline" disabled={testing||!draft.revision} onClick={()=>void test()}><PlugZap size={15}/>{testing?"Probing?":"Run provider probe"}</Button><Button disabled={state==="saving"} onClick={()=>void save()}><Save size={15}/>Save profile</Button></div></div><LifecyclePanel kind="model profile" id={draft.id} revision={draft.revision} lifecycle={lifecycle}/></section></div></div>
}

export function McpView({data,saveMcp,discoverMcp,lifecycle}:{data:WorkbenchData;saveMcp:(s:McpServer,requestKey?:string)=>Promise<{id:string}>;discoverMcp:(id:string)=>Promise<ValidationResult>;lifecycle:ConfigLifecycle}){
 const[id,setId]=useState(data.mcp[0]?.id??"");const selected=data.mcp.find(s=>s.id===id)??data.mcp[0];const[draft,setDraft]=useState(selected);const[state,setState]=useState<SaveState>("idle");const[testing,setTesting]=useState(false);const[testResult,setTestResult]=useState("");const[discoveredTools,setDiscoveredTools]=useState<Record<string,unknown>[]>([]);const[error,setError]=useState("");const[saveKey,setSaveKey]=useState(newIdempotencyKey);
 const create=()=>setDraft({id:"new",name:"New MCP server",transport:"http",endpoint:"",enabled:true,status:"unknown",tools:[],calls:null,failureRate:null,revision:0,commandConfigured:false});
 useEffect(()=>{setDraft(selected);setState(current=>current==="saved"?current:"idle");setTestResult("");setDiscoveredTools([])},[selected]);
 if(!draft)return <div className="page"><PageHeader title="MCP servers" description="Connect external tools through Cobble ToolBroker governance." action={<Button onClick={create}><CirclePlus size={15}/>New server</Button>}/><Empty title="No MCP servers" detail="Add an HTTP, SSE or stdio connection." action={<Button onClick={create}><CirclePlus size={15}/>Create server</Button>}/></div>;
 const save=async()=>{setState("saving");setError("");try{const saved=await saveMcp(draft,saveKey);setId(saved.id);setSaveKey(newIdempotencyKey());setState("saved")}catch(cause){setError(errorText(cause));setState("error")}};
 const discover=async()=>{setTesting(true);setTestResult("");try{const result=await discoverMcp(draft.id);setDiscoveredTools(result.tools);setTestResult(result.valid&&result.healthy?`MCP discovery succeeded. ${result.tools.length} tool${result.tools.length===1?"":"s"} were normalized and remain pending allowlist review.`:`MCP discovery failed: ${probeFailure(result)}`)}catch(cause){setTestResult(errorText(cause))}finally{setTesting(false)}};
 return <div className="page"><PageHeader title="MCP servers" description="Connect external tools through Cobble ToolBroker governance." action={<Button onClick={create}><CirclePlus size={15}/>New server</Button>}/><div className="configuration-layout"><aside className="config-list"><div className="list-heading">Servers<Badge>{data.mcp.length}</Badge></div>{data.mcp.map(s=><button key={s.id} className={draft.id===s.id?"selected":""} onClick={()=>setId(s.id)}><span className="config-icon"><Server size={16}/></span><span><strong>{s.name}</strong><small>{s.transport}</small></span><Status value="unknown"/></button>)}</aside>
 <section className="config-editor"><div className="editor-heading"><div><h2>{draft.name}</h2><p>Discovery performs JSON-RPC initialize and tools/list. Listed tools remain non-executable until allowlist approval.</p></div><label className="toggle-label"><input type="checkbox" checked={draft.enabled} onChange={e=>setDraft({...draft,enabled:e.target.checked})}/>Enabled</label></div>
 <div className="form-grid"><Field label="Server name"><input value={draft.name} onChange={e=>setDraft({...draft,name:e.target.value})}/></Field><Field label="Transport"><select value={draft.transport} onChange={e=>setDraft({...draft,transport:e.target.value as McpServer["transport"]})}><option>stdio</option><option>http</option><option>sse</option></select></Field><div className="full-field"><Field label={draft.transport==="stdio"?"Command status":"Endpoint URL"}><input value={draft.endpoint} disabled={draft.transport==="stdio"&&draft.commandConfigured} onChange={e=>setDraft({...draft,endpoint:e.target.value})}/></Field></div></div>
 <div className="connection-stats"><div><span>Handshake</span><Status value="not performed"/></div><div><span>Governed calls</span><strong>{unavailable(draft.calls)}</strong></div><div><span>Failure rate</span><strong>{draft.failureRate===null?"Not projected":`${draft.failureRate}%`}</strong></div></div>
 {state==="saved"&&<Notice tone="success">Server configuration saved.</Notice>}{state==="error"&&<Notice tone="error">{error}</Notice>}{testResult&&<Notice>{testResult}</Notice>}<div className="editor-footer"><Button variant="outline" disabled={testing||!draft.revision} onClick={()=>void discover()}><RefreshCw size={15}/>{testing?"Discovering?":"Run MCP discovery"}</Button><Button onClick={()=>void save()}><Save size={15}/>Save server</Button></div><LifecyclePanel kind="MCP server" id={draft.id} revision={draft.revision} lifecycle={lifecycle}/>
 <div className="discovered-tools"><div className="section-heading"><div><h3>Discovered tools</h3><p>Persisted as pending; none are executable</p></div><Badge>{discoveredTools.length}</Badge></div>{discoveredTools.length?<div>{discoveredTools.map((tool,index)=><code key={`${toolName(tool)}-${index}`}>{toolName(tool)}</code>)}</div>:<Empty title="No discovery result" detail="Run MCP discovery to execute a real JSON-RPC handshake and tools/list request."/>}</div></section></div></div>
}

export function AgentsView({data,saveAgent,lifecycle}:{data:WorkbenchData;saveAgent:(a:AgentProfile,requestKey?:string)=>Promise<{id:string}>;lifecycle:ConfigLifecycle}){
 const[id,setId]=useState(data.agents[0]?.id??"");const selected=data.agents.find(a=>a.id===id)??data.agents[0];const[draft,setDraft]=useState(selected);const[state,setState]=useState<SaveState>("idle");const[error,setError]=useState("");const[saveKey,setSaveKey]=useState(newIdempotencyKey);
 const create=()=>setDraft({id:"new",name:"New agent",role:"reporter",description:"Backend AgentProfile",modelId:data.models[0]?.id??"",prompt:"Use only supplied evidence.",tools:[],tokenBudget:20000,timeout:600,concurrency:1,subagents:0,readonly:true,version:0,revision:0,enabled:true});
 useEffect(()=>{setDraft(selected);setState(current=>current==="saved"?current:"idle")},[selected]);
 if(!draft)return <div className="page"><PageHeader title="Agent profiles" description="Roles, prompts, model bindings and execution budgets." action={<Button disabled={!data.models[0]} onClick={create}><CirclePlus size={15}/>New agent</Button>}/><Empty title="No agent profiles" detail="Create a role to define model and tool policy." action={<Button disabled={!data.models[0]} onClick={create}><CirclePlus size={15}/>Create agent</Button>}/></div>;
 const save=async()=>{setState("saving");setError("");try{const saved=await saveAgent(draft,saveKey);setId(saved.id);setSaveKey(newIdempotencyKey());setState("saved")}catch(cause){setError(errorText(cause));setState("error")}};
 return <div className="page"><PageHeader title="Agent profiles" description="Roles, prompts, model bindings and execution budgets." action={<Button disabled={!data.models[0]} onClick={create}><CirclePlus size={15}/>New agent</Button>}/><div className="configuration-layout"><aside className="config-list"><div className="list-heading">Agents<Badge>{data.agents.length}</Badge></div>{data.agents.map(a=><button key={a.id} className={draft.id===a.id?"selected":""} onClick={()=>setId(a.id)}><span className="config-icon"><Bot size={16}/></span><span><strong>{a.name}</strong><small>{a.role}</small></span><Badge>{a.readonly?"Read only":"Executable"}</Badge></button>)}</aside>
 <section className="config-editor"><div className="editor-heading"><div><h2>{draft.name}</h2><p>Backend AgentProfile</p></div><Badge tone="blue">Revision {draft.revision}</Badge></div><div className="form-grid"><Field label="Agent name"><input value={draft.name} onChange={e=>setDraft({...draft,name:e.target.value})}/></Field><Field label="Role"><input value={draft.role} onChange={e=>setDraft({...draft,role:e.target.value})}/></Field><Field label="Model profile"><select value={draft.modelId} onChange={e=>setDraft({...draft,modelId:e.target.value})}>{data.models.map(m=><option value={m.id} key={m.id}>{m.name}</option>)}</select></Field><Field label="Permission mode"><select value={draft.readonly?"read_only":"executable"} onChange={e=>setDraft({...draft,readonly:e.target.value==="read_only"})}><option value="read_only">Read only</option><option value="executable">Governed execution</option></select></Field><div className="full-field"><Field label="System prompt"><textarea rows={5} value={draft.prompt} onChange={e=>setDraft({...draft,prompt:e.target.value})}/></Field></div><Field label="Token budget"><input type="number" value={draft.tokenBudget} onChange={e=>setDraft({...draft,tokenBudget:+e.target.value})}/></Field><Field label="Timeout (seconds)"><input type="number" value={draft.timeout} onChange={e=>setDraft({...draft,timeout:+e.target.value})}/></Field><Field label="Concurrency"><input type="number" value={draft.concurrency} onChange={e=>setDraft({...draft,concurrency:+e.target.value})}/></Field><Field label="Maximum subagents"><input type="number" value={draft.subagents} onChange={e=>setDraft({...draft,subagents:+e.target.value})}/></Field></div>
 <div className="permission-list"><span>Tool allowlist</span>{draft.tools.length?draft.tools.map(tool=><code key={tool}>{tool}</code>):<small>No tools allowed</small>}</div>{state==="saved"&&<Notice tone="success">Agent profile saved as a new revision.</Notice>}{state==="error"&&<Notice tone="error">{error}</Notice>}<div className="editor-footer"><span className="budget-preview">Budget: {draft.tokenBudget.toLocaleString()} tokens</span><Button onClick={()=>void save()}><Save size={15}/>Save new revision</Button></div><LifecyclePanel kind="agent profile" id={draft.id} revision={draft.revision} lifecycle={lifecycle}/></section></div></div>
}

import {Bot,CirclePlus,History,PlugZap,RefreshCw,Save,Server,ThumbsDown,ThumbsUp,Trash2,Wrench} from "lucide-react";
import {useEffect,useState} from "react";
import {Button} from "@/components/ui/Button";
import {Badge,Empty,Field,Notice,PageHeader,Status} from "@/components/workbench/Primitives";
import {errorText} from "@/lib/workbench-api";
import {newIdempotencyKey} from "@/lib/workbench/http";
import {dateLabel,failureText,jsonText} from "@/lib/workbench/contracts";
import {enumLabel,errorMessage,formatNumber,t} from "@/i18n";
import type {AgentProfile,McpServer,ModelProfile,ValidationResult,WorkbenchData} from "@/lib/workbench-types";
import type {ConfigurationVersionDto,GlobalAuditDto,McpToolCallRequest,McpToolDecisionDto,ToolCallResultDto,ToolDefinitionDto} from "@/lib/workbench/contracts";
type SaveState="idle"|"saving"|"saved"|"error";
const unavailable=(value:number|null)=>value===null?t("common.notProjected"):String(value);
const probeFailure=(result:ValidationResult)=>result.errors.length?result.errors.map(code=>errorMessage(code)).join(" | "):t("api.probeFailedWithoutCode");
const toolName=(value:Record<string,unknown>)=>typeof value.name==="string"?value.name:t("tools.unnamedTool");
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
 const rollback=async(target:number)=>{setBusy(true);setError("");setDone("");try{await lifecycle.rollbackProfile(id,target,revision,crypto.randomUUID());setDone(t("config.lifecycle.rolledBack", { kind, revision: target }));await lifecycle.reload();await load()}catch(cause){setError(errorText(cause))}finally{setBusy(false)}};
 const remove=async()=>{setBusy(true);setError("");setDone("");try{await lifecycle.deleteProfile(id,revision,crypto.randomUUID());setDone(t("config.lifecycle.deleted", { kind, id }));await lifecycle.reload()}catch(cause){setError(t("config.lifecycle.deleteRefused", { error: errorText(cause) }))}finally{setBusy(false)}};
 return <div className="lifecycle-panel"><div className="section-heading"><div><h3>{t("config.lifecycle.title")}</h3><p>{t("config.lifecycle.description")}</p></div><Button variant="outline" size="sm" disabled={!canAct} onClick={()=>void load()}><History size={14}/>{t("config.lifecycle.load")}</Button></div>
 {error&&<Notice tone="error">{error}</Notice>}{done&&<Notice tone="success">{done}</Notice>}
 {versions&&<table className="data-table"><thead><tr><th>{t("config.lifecycle.col.revision")}</th><th>{t("config.lifecycle.col.created")}</th><th>{t("config.lifecycle.col.validated")}</th><th/></tr></thead><tbody>{versions.map(version=><tr key={version.revision}><td><strong>{version.revision}</strong>{version.revision===revision&&<span className="table-secondary">{t("config.lifecycle.current")}</span>}</td><td>{dateLabel(version.created_at)}</td><td>{Object.keys(version.validation).length?t("common.yes"):t("common.no")}</td><td><Button size="sm" variant="ghost" disabled={busy||version.revision===revision} onClick={()=>void rollback(version.revision)}>{t("config.lifecycle.rollback")}</Button></td></tr>)}</tbody></table>}
 <div className="panel-actions"><Button variant="outline" size="sm" disabled={!canAct||busy} onClick={()=>void remove()}><Trash2 size={14}/>{t("config.lifecycle.delete", { kind })}</Button></div></div>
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
   if(decision==="rejected"&&!rejectReason.trim())throw new Error(t("tools.rejectionNeedsReason"));
   const current=await getMcpTool(item.id);
   const result=await decideMcpTool(item.id,decision,rejectReason.trim(),current.etag,newIdempotencyKey());
   setRejectReason("");
   // Refresh before announcing the result: the notice means the row on screen
   // already shows core's new allowlist state, not that a request returned.
   await load();await loadAudit();await onChanged();
   setDecisionDone(t("tools.decisionRecorded", { name: item.name, decision: enumLabel(decision), changed: String(result.changed), etag: result.etag }));
  }catch(cause){setDecisionError(errorText(cause))}
  finally{setBusy("")}
 };
 /**
  * Execution is core's. The page parses the operator's JSON locally only to
  * refuse a malformed body before sending it; it never invents a result.
  */
 const execute=async(item:ToolDefinitionDto)=>{
  setExecError("");setExecResult(null);
  if(!caseId){setExecError(t("tools.executionNeedsCase"));return}
  let parsed:Record<string,unknown>;
  try{const value=JSON.parse(argsText) as unknown;if(!value||typeof value!=="object"||Array.isArray(value))throw new Error("not an object");parsed=value as Record<string,unknown>}
  catch{setExecError(t("tools.argumentsMustBeObject"));return}
  const key=execKey||newIdempotencyKey();setExecKey(key);setExecBusy(true);
  try{setExecResult(await callMcpTool({case_id:caseId,definition_id:item.id,tool_name:item.name,arguments:parsed},key));setExecKey("");await onChanged()}
  catch(cause){setExecError(errorText(cause))}
  finally{setExecBusy(false)}
 };
 return <div className="page"><PageHeader title={t("tools.title")} description={t("tools.description")}/>
 {error&&<Notice tone="error">{t("tools.catalogReadFailed", { error })}</Notice>}
 <div className="config-summary"><div><strong>{definitions===null?t("tools.loading"):catalog.length}</strong><span>{t("tools.catalogDefinitions")}</span></div><div><strong>{definitions===null?t("tools.loading"):executable}</strong><span>{t("tools.executionAllowed")}</span></div><div><strong>{definitions===null?t("tools.loading"):pending}</strong><span>{t("tools.awaitingReview")}</span></div><div><strong>{data.toolRuns.length}</strong><span>{t("tools.observedRuns")}</span></div></div>
 <Notice>{t("tools.notice")}</Notice>
 {decisionError&&<Notice tone="error">{decisionError}</Notice>}{decisionDone&&<Notice tone="success">{decisionDone}</Notice>}
 <div className="table-toolbar"><div className="segmented-control">{["all","native","mcp"].map(v=><button className={source===v?"active":""} key={v} onClick={()=>setSource(v)}>{v==="all"?t("tools.allSources"):enumLabel(v)}</button>)}</div><select aria-label={t("tools.filterAria")} value={review} onChange={e=>setReview(e.target.value)}><option value="all">{t("tools.allAllowlistStates")}</option>{["pending","approved","rejected"].map(v=><option key={v} value={v}>{enumLabel(v)}</option>)}</select><input aria-label={t("tools.rejectReasonAria")} className="reject-reason" placeholder={t("tools.rejectReasonPlaceholder")} value={rejectReason} onChange={e=>setRejectReason(e.target.value)}/><span className="toolbar-count">{t("tools.definitionsCount", { count: rows.length })}</span></div>
 <div className="data-table-wrap"><table className="data-table"><thead><tr><th>{t("tools.col.tool")}</th><th>{t("tools.col.source")}</th><th>{t("tools.col.namespace")}</th><th>{t("tools.col.risk")}</th><th>{t("tools.col.allowlist")}</th><th>{t("tools.col.execution")}</th><th>{t("tools.col.timeout")}</th><th>{t("tools.col.schema")}</th><th>{t("tools.col.review")}</th></tr></thead><tbody>{rows.map(item=><tr key={item.id}><td><strong>{item.name}</strong><span className="table-secondary">{item.description}</span></td><td><Badge>{enumLabel(item.source)}</Badge>{item.server_id&&<span className="table-secondary">{item.server_id}</span>}</td><td>{item.namespace}<span className="table-secondary">{item.category}</span></td><td><Status value={item.risk}/></td><td><Status value={item.allowlist_status}/></td><td>{item.execution_allowed?t("tools.coreAllows"):t("tools.notExecutable")}{item.writer?` · ${t("tools.writer")}`:""}{item.idempotent===false?` · ${t("tools.notIdempotent")}`:""}</td><td>{item.timeout_ms===null?t("tools.notDeclared"):t("common.milliseconds", { value: item.timeout_ms })}</td><td>{item.schema_sha256?<code>{item.schema_sha256.slice(0,12)}…</code>:t("tools.noSchemaHash")}</td><td className="row-actions">{item.source!=="mcp"?t("tools.nativeAllowlist"):item.allowlist_status==="pending"?<><Button size="sm" variant="ghost" disabled={Boolean(busy)} onClick={()=>void decide(item,"approved")}><ThumbsUp size={14}/>{t("tools.approve")}</Button><Button size="sm" variant="ghost" disabled={Boolean(busy)} onClick={()=>void decide(item,"rejected")}><ThumbsDown size={14}/>{t("tools.reject")}</Button></>:item.allowlist_status==="approved"?<span className="table-secondary">{t("tools.approvedByText", { by: item.approved_by?t("tools.approvedBySuffix", { name: item.approved_by }):"" })}</span>:<span className="table-secondary">{t("tools.rejectedReason", { reason: item.rejection_reason??t("tools.noReasonRecorded") })}</span>}</td></tr>)}</tbody></table>{definitions!==null&&rows.length===0&&<Empty title={t("tools.noDefinitions")} detail={t("tools.noDefinitionsDetail")}/>}</div>
 <section className="panel"><h3>{t("tools.executeTitle")}</h3><p>{t("tools.executeDescription")}</p>
 {approved.length===0?<Empty title={t("tools.noExecutable")} detail={t("tools.noExecutableDetail")}/>:<><div className="form-grid"><Field label={t("tools.field.case")}><select aria-label={t("tools.executionCaseAria")} value={caseId} onChange={e=>{setCaseId(e.target.value);setExecKey("")}}>{data.cases.map(item=><option key={item.id} value={item.id}>{item.name}</option>)}</select></Field><Field label={t("tools.field.approvedTool")}><select aria-label={t("tools.approvedToolAria")} value={target?.id??""} onChange={e=>{setTargetId(e.target.value);setExecKey("")}}>{approved.map(item=><option key={item.id} value={item.id}>{item.name} · {item.server_id??"MCP"}</option>)}</select></Field><div className="full-field"><Field label={t("tools.field.arguments")} hint={t("tools.field.argumentsHint")}><textarea aria-label={t("tools.argumentsAria")} rows={4} value={argsText} onChange={e=>{setArgsText(e.target.value);setExecKey("")}}/></Field></div></div>
 <div className="panel-actions"><Button disabled={execBusy||!target} onClick={()=>target&&void execute(target)}>{execBusy?t("tools.executing"):t("tools.execute")}</Button></div></>}
 {execError&&<Notice tone="error">{execError}</Notice>}
 {execResult&&<div className="execution-result"><Notice tone={execResult.ok?"success":"error"}><strong>{t("tools.coreAnswered", { status: enumLabel(execResult.status), ok: String(execResult.ok), runId: execResult.run_id })}</strong> {execResult.summary}</Notice>
 <table className="data-table"><tbody><tr><th>{t("tools.resultSize")}</th><td>{t("tools.bytes", { count: execResult.original_size })}</td></tr><tr><th>{t("tools.truncated")}</th><td>{execResult.truncated?t("tools.truncatedYes"):t("tools.truncatedNo")}</td></tr><tr><th>{t("tools.preview")}</th><td>{execResult.preview.length?<pre className="result-preview">{execResult.preview.join("\n")}</pre>:t("tools.noPreview")}</td></tr><tr><th>{t("tools.usage")}</th><td><code>{jsonText(execResult.usage)}</code></td></tr><tr><th>{t("tools.failure")}</th><td>{execResult.error?failureText(execResult.error):t("common.none")}</td></tr><tr><th>{t("tools.arguments")}</th><td><code>{argsText.length>400?`${argsText.slice(0,400)}…`:argsText}</code></td></tr></tbody></table></div>}
 </section>
 <section className="panel"><h3>{t("tools.globalAudit")} <Badge>{audit?.verification.event_count??0}</Badge></h3><p>{t("tools.globalAuditDescription")}</p>
 {auditError?<Notice tone="error">{auditError}</Notice>:audit?<>{<Notice tone={audit.verification.ok?"success":"error"}>{audit.verification.ok?t("tools.chainVerified", { count: audit.verification.event_count, seq: audit.verification.last_seq }):t("tools.chainFailed", { seq: audit.verification.first_bad_seq??t("common.unknown"), reason: audit.verification.reason??t("tools.noReasonReported") })}</Notice>}{audit.events.length===0?<p>{t("tools.noGlobalEvents")}</p>:<div className="data-table-wrap"><table className="data-table"><thead><tr><th>{t("tools.col.seq")}</th><th>{t("tools.col.kind")}</th><th>{t("tools.col.actor")}</th><th>{t("tools.col.recorded")}</th><th>{t("tools.col.hash")}</th></tr></thead><tbody>{audit.events.slice(-10).reverse().map(event=><tr key={event.id}><td>{event.seq}</td><td><strong>{event.kind}</strong></td><td>{event.actor}</td><td>{dateLabel(event.created_at)}</td><td><code>{event.event_hash.slice(0,12)}…</code></td></tr>)}</tbody></table></div>}</>:null}
 </section>
 <section className="panel"><h3>{t("tools.observedRunsTitle")} <Badge>{data.toolRuns.length}</Badge></h3><p>{t("tools.observedDescription")}</p>
 {focusRunId&&<div className="focused-run"><Notice>{focused?t("tools.showingRun", { id: focusRunId, tool: focused.tool, status: enumLabel(focused.status) }):t("tools.runMissing", { id: focusRunId })}</Notice><Button size="sm" variant="outline" onClick={onClearFocus}>{t("tools.showAllRuns")}</Button></div>}
 {data.toolRuns.length===0?<Empty title={t("tools.noObservedRuns")} detail={t("tools.noObservedRunsDetail")}/>:<div className="data-table-wrap"><table className="data-table"><thead><tr><th>{t("tools.col.run")}</th><th>{t("tools.col.tool2")}</th><th>{t("tools.col.action")}</th><th>{t("tools.col.status")}</th><th>{t("tools.col.elapsed")}</th><th>{t("tools.col.request")}</th><th>{t("tools.col.summary")}</th></tr></thead><tbody>{data.toolRuns.filter(run=>!focusRunId||run.id===focusRunId).map(run=><tr key={run.id} className={run.id===focusRunId?"selected":""}><td><code>{run.id}</code></td><td>{run.tool}</td><td>{run.action}</td><td><Status value={run.status}/></td><td>{run.elapsedMs===null?t("common.notProjected"):t("common.milliseconds", { value: run.elapsedMs })}</td><td><code>{run.requestSha.slice(0,12)}…</code></td><td>{run.summary||run.error||t("tools.noSummary")}{run.truncated?t("tools.truncatedSuffix"):""}</td></tr>)}</tbody></table></div>}
 </section></div>
}
export function ModelsView({data,saveModel,testModel,discoverModels,lifecycle}:{data:WorkbenchData;saveModel:(m:ModelProfile,k?:string,requestKey?:string)=>Promise<{id:string}>;testModel:(id:string)=>Promise<ValidationResult>;discoverModels:(id:string)=>Promise<string[]>;lifecycle:ConfigLifecycle}){
 const[id,setId]=useState(data.models[0]?.id??"");const selected=data.models.find(m=>m.id===id)??data.models[0];
 const[draft,setDraft]=useState(selected);const[key,setKey]=useState("");const[state,setState]=useState<SaveState>("idle");const[testing,setTesting]=useState(false);const[testResult,setTestResult]=useState("");const[error,setError]=useState("");const[saveKey,setSaveKey]=useState(newIdempotencyKey);
 const[discovered,setDiscovered]=useState<string[]>([]);const[discovering,setDiscovering]=useState(false);const[discoveryError,setDiscoveryError]=useState("");
 const create=()=>{setDiscovered([]);setDiscoveryError("");setDraft({id:"new",name:t("models.newProfileName"),provider:"openai-compatible",format:"openai",baseUrl:"",model:"",credentialHint:t("models.noCredential"),contextWindow:32768,maxTokens:4096,reasoning:"medium",thinkingType:"enabled",requestTimeout:600,timeout:60,retries:2,rateLimit:null,ratePerSecond:null,proxy:"",scope:"global",projectId:"",isDefault:false,enabled:true,revision:0,status:"unknown"})};
 useEffect(()=>{setDraft(selected);setKey("");setState(current=>current==="saved"?current:"idle");setTestResult("");setDiscovered([]);setDiscoveryError("")},[selected]);
 if(!draft)return <div className="page"><PageHeader title={t("models.title")} description={t("models.description")} action={<Button onClick={create}><CirclePlus size={15}/>{t("models.new")}</Button>}/><Empty title={t("models.noProfiles")} detail={t("models.noProfilesDetail")} action={<Button onClick={create}><CirclePlus size={15}/>{t("models.create")}</Button>}/></div>;
 const update=<K extends keyof ModelProfile>(k:K,v:ModelProfile[K])=>setDraft({...draft,[k]:v});
 const save=async()=>{setState("saving");setError("");try{const saved=await saveModel(draft,key||undefined,saveKey);setId(saved.id);setKey("");setSaveKey(newIdempotencyKey());setState("saved")}catch(cause){setError(errorText(cause));setState("error")}};
 const discover=async()=>{if(!draft.revision)return;setDiscovering(true);setDiscoveryError("");setDiscovered([]);try{setDiscovered(await discoverModels(draft.id))}catch(cause){setDiscoveryError(`${t("models.discoverFailed")} ${errorText(cause)}`)}finally{setDiscovering(false)}};
 const test=async()=>{setTesting(true);setTestResult("");try{
  const result=await testModel(draft.id);
  if(!result.valid||!result.healthy){setTestResult(t("models.probeFailed", { reason: probeFailure(result) }))}
  else{
   const details=result.details??{};
   const latency=typeof details.latency_ms==="number"?details.latency_ms:null;
   const reply=typeof details.reply==="string"?details.reply:"";
   const model=typeof details.model==="string"?details.model:draft.model;
   const parts=[t("models.probeSucceeded")];
   if(latency!==null)parts.push(reply?t("models.probeDetails",{latency,model,reply}):t("models.probeDetailsNoReply",{latency,model}));
   if(details.effective&&typeof details.effective==="object")parts.push(t("models.probeEffective",{params:JSON.stringify(details.effective)}));
   setTestResult(parts.join(" "));
  }
  await lifecycle.reload();
 }catch(cause){setTestResult(errorText(cause))}finally{setTesting(false)}};
 const credentialConfigured=Boolean(draft.credentialHint&&!draft.credentialHint.includes(t("models.noCredential")));
 const numberOrNull=(value:string)=>value.trim()===""?null:Number(value);
 return <div className="page"><PageHeader title={t("models.title")} description={t("models.description")} action={<Button onClick={create}><CirclePlus size={15}/>{t("models.new")}</Button>}/>
 <div className="configuration-layout"><aside className="config-list"><div className="list-heading">{t("models.profiles")}<Badge>{data.models.length}</Badge></div>{data.models.map(m=><button key={m.id} className={draft.id===m.id?"selected":""} onClick={()=>setId(m.id)}><span className="config-icon">{m.provider.slice(0,1)}</span><span><strong>{m.name}</strong><small>{m.model}</small></span><span className="config-status">{m.isDefault&&<Badge tone="blue">{t("models.defaultBadge")}</Badge>}<Status value={m.status}/></span></button>)}</aside>
 <section className="config-editor"><div className="editor-heading"><div><h2>{draft.name}</h2><p>{t("models.credentialsWriteOnly")}</p></div><Badge tone="blue">{draft.revision?t("common.revision", { revision: draft.revision }):t("common.revisionNew")}</Badge></div>
 <div className="form-grid"><Field label={t("models.field.name")}><input value={draft.name} onChange={e=>update("name",e.target.value)}/></Field><Field label={t("models.field.provider")}><input value={draft.provider} onChange={e=>update("provider",e.target.value)}/></Field>
 <Field label={t("models.field.format")}><select value={draft.format} onChange={e=>update("format",e.target.value as ModelProfile["format"])}><option value="openai">{t("models.format.openai")}</option><option value="anthropic">{t("models.format.anthropic")}</option><option value="openai-responses">{t("models.format.openaiResponses")}</option></select></Field>
 <Field label={t("models.field.baseUrl")}><input value={draft.baseUrl} onChange={e=>update("baseUrl",e.target.value)}/></Field>
 <Field label={t("models.field.model")}><div className="field-with-action"><input value={draft.model} onChange={e=>update("model",e.target.value)}/><Button variant="outline" size="sm" disabled={!draft.revision||discovering} onClick={()=>void discover()}>{discovering?t("models.discovering"):t("models.discover")}</Button></div></Field>
 {discovered.length>0&&<Field label={t("models.useDiscovered")}><select value={draft.model} onChange={e=>update("model",e.target.value)}>{discovered.map(item=><option key={item} value={item}>{item}</option>)}</select></Field>}
 <Field label={t("models.field.apiKey")} hint={draft.credentialHint}><input type="password" autoComplete="new-password" value={key} onChange={e=>setKey(e.target.value)} placeholder={credentialConfigured?t("models.apiKeyPlaceholderConfigured",{hint:draft.credentialHint}):t("models.apiKeyPlaceholderEmpty")}/></Field>
 <Field label={t("models.field.thinking")}><select value={draft.thinkingType} onChange={e=>update("thinkingType",e.target.value as ModelProfile["thinkingType"])}><option value="disabled">{t("models.thinking.disabled")}</option><option value="enabled">{t("models.thinking.enabled")}</option></select></Field>
 <Field label={t("models.field.reasoning")}><select value={draft.reasoning} disabled={draft.thinkingType==="disabled"} onChange={e=>update("reasoning",e.target.value as ModelProfile["reasoning"])}>{["low","medium","high"].map(value=><option key={value} value={value}>{enumLabel(value)}</option>)}</select></Field>
 <Field label={t("models.field.contextWindow")}><input type="number" value={draft.contextWindow} onChange={e=>update("contextWindow",+e.target.value)}/></Field><Field label={t("models.field.maxTokens")}><input type="number" value={draft.maxTokens} onChange={e=>update("maxTokens",+e.target.value)}/></Field>
 <Field label={t("models.field.requestTimeout")}><input type="number" min={1} value={draft.requestTimeout} onChange={e=>update("requestTimeout",+e.target.value)}/></Field><Field label={t("models.field.idleTimeout")}><input type="number" value={draft.timeout} onChange={e=>update("timeout",+e.target.value)}/></Field>
 <Field label={t("models.field.retries")}><input type="number" value={draft.retries} onChange={e=>update("retries",+e.target.value)}/></Field>
 <Field label={t("models.field.rateLimit")} hint={t("models.optional")}><input type="number" min={1} value={draft.rateLimit??""} onChange={e=>update("rateLimit",numberOrNull(e.target.value))}/></Field>
 <Field label={t("models.field.ratePerSecond")} hint={t("models.optional")}><input type="number" min={1} value={draft.ratePerSecond??""} onChange={e=>update("ratePerSecond",numberOrNull(e.target.value))}/></Field>
 <Field label={t("models.field.proxy")} hint={t("models.optional")}><input value={draft.proxy} onChange={e=>update("proxy",e.target.value)} placeholder="http://127.0.0.1:8080"/></Field>
 <Field label={t("models.field.scope")} hint={draft.revision?t("models.scopeLocked"):undefined}><select disabled={Boolean(draft.revision)} value={draft.scope} onChange={e=>update("scope",e.target.value as ModelProfile["scope"])}><option value="global">{t("models.scope.global")}</option><option value="project">{t("models.scope.project")}</option></select></Field>
 {draft.scope==="project"&&<Field label={t("models.field.projectId")}><input disabled={Boolean(draft.revision)} value={draft.projectId} onChange={e=>update("projectId",e.target.value)} placeholder="prj_..."/></Field>}
 <div className="full-field"><label className="toggle-label"><input type="checkbox" checked={draft.isDefault} onChange={e=>update("isDefault",e.target.checked)}/>{t("models.isDefault")}</label></div>
 </div>
 {state==="saved"&&<Notice tone="success">{t("models.saved")}</Notice>}{state==="error"&&<Notice tone="error">{t("models.saveFailed")}<br/>{error}</Notice>}{testResult&&<Notice>{testResult}</Notice>}
 {discoveryError&&<Notice tone="error">{discoveryError}</Notice>}{discovered.length>0&&<Notice>{t("models.discovered",{count:discovered.length})}</Notice>}
 {draft.lastError&&<Notice tone="error">{t("models.lastError",{error:errorMessage(draft.lastError)})}</Notice>}
 {draft.cooldownUntil&&<p className="muted-copy">{t("models.cooldown",{time:draft.cooldownUntil})}</p>}
 <div className="editor-footer"><span className="muted-copy">{t("models.validationNote")}</span><div><Button variant="outline" disabled={testing||!draft.revision} onClick={()=>void test()}><PlugZap size={15}/>{testing?t("models.probing"):t("models.runProbe")}</Button><Button disabled={state==="saving"} onClick={()=>void save()}><Save size={15}/>{t("models.saveProfile")}</Button></div></div><LifecyclePanel kind={t("config.kind.model")} id={draft.id} revision={draft.revision} lifecycle={lifecycle}/></section></div></div>
}

export function McpView({data,saveMcp,discoverMcp,lifecycle}:{data:WorkbenchData;saveMcp:(s:McpServer,requestKey?:string)=>Promise<{id:string}>;discoverMcp:(id:string)=>Promise<ValidationResult>;lifecycle:ConfigLifecycle}){
 const[id,setId]=useState(data.mcp[0]?.id??"");const selected=data.mcp.find(s=>s.id===id)??data.mcp[0];const[draft,setDraft]=useState(selected);const[state,setState]=useState<SaveState>("idle");const[testing,setTesting]=useState(false);const[testResult,setTestResult]=useState("");const[discoveredTools,setDiscoveredTools]=useState<Record<string,unknown>[]>([]);const[error,setError]=useState("");const[saveKey,setSaveKey]=useState(newIdempotencyKey);
 const create=()=>setDraft({id:"new",name:t("mcp.newServerName"),transport:"http",endpoint:"",enabled:true,status:"unknown",tools:[],calls:null,failureRate:null,revision:0,commandConfigured:false});
 useEffect(()=>{setDraft(selected);setState(current=>current==="saved"?current:"idle");setTestResult("");setDiscoveredTools([])},[selected]);
 if(!draft)return <div className="page"><PageHeader title={t("mcp.title")} description={t("mcp.description")} action={<Button onClick={create}><CirclePlus size={15}/>{t("mcp.new")}</Button>}/><Empty title={t("mcp.noServers")} detail={t("mcp.noServersDetail")} action={<Button onClick={create}><CirclePlus size={15}/>{t("mcp.create")}</Button>}/></div>;
 const save=async()=>{setState("saving");setError("");try{const saved=await saveMcp(draft,saveKey);setId(saved.id);setSaveKey(newIdempotencyKey());setState("saved")}catch(cause){setError(errorText(cause));setState("error")}};
 const discover=async()=>{setTesting(true);setTestResult("");try{const result=await discoverMcp(draft.id);setDiscoveredTools(result.tools);setTestResult(result.valid&&result.healthy?t("mcp.discoverySucceeded", { count: result.tools.length }):t("mcp.discoveryFailed", { reason: probeFailure(result) }));await lifecycle.reload()}catch(cause){setTestResult(errorText(cause))}finally{setTesting(false)}};
 return <div className="page"><PageHeader title={t("mcp.title")} description={t("mcp.description")} action={<Button onClick={create}><CirclePlus size={15}/>{t("mcp.new")}</Button>}/><div className="configuration-layout"><aside className="config-list"><div className="list-heading">{t("mcp.servers")}<Badge>{data.mcp.length}</Badge></div>{data.mcp.map(s=><button key={s.id} className={draft.id===s.id?"selected":""} onClick={()=>setId(s.id)}><span className="config-icon"><Server size={16}/></span><span><strong>{s.name}</strong><small>{enumLabel(s.transport)}</small></span><Status value={s.status}/></button>)}</aside>
 <section className="config-editor"><div className="editor-heading"><div><h2>{draft.name}</h2><p>{t("mcp.discoveryDescription")}</p></div><label className="toggle-label"><input type="checkbox" checked={draft.enabled} onChange={e=>setDraft({...draft,enabled:e.target.checked})}/>{t("mcp.enabled")}</label></div>
 <div className="form-grid"><Field label={t("mcp.field.name")}><input value={draft.name} onChange={e=>setDraft({...draft,name:e.target.value})}/></Field><Field label={t("mcp.field.transport")}><select value={draft.transport} onChange={e=>setDraft({...draft,transport:e.target.value as McpServer["transport"]})}>{["stdio","http","sse"].map(value=><option key={value} value={value}>{enumLabel(value)}</option>)}</select></Field><div className="full-field"><Field label={draft.transport==="stdio"?t("mcp.field.commandStatus"):t("mcp.field.endpoint")}><input value={draft.endpoint} disabled={draft.transport==="stdio"&&draft.commandConfigured} onChange={e=>setDraft({...draft,endpoint:e.target.value})}/></Field></div></div>
 <div className="connection-stats"><div><span>{t("mcp.handshake")}</span><Status value="not performed"/></div><div><span>{t("mcp.governedCalls")}</span><strong>{unavailable(draft.calls)}</strong></div><div><span>{t("mcp.failureRate")}</span><strong>{draft.failureRate===null?t("mcp.notProjected"):`${draft.failureRate}%`}</strong></div></div>
 {state==="saved"&&<Notice tone="success">{t("mcp.saved")}</Notice>}{state==="error"&&<Notice tone="error">{error}</Notice>}{testResult&&<Notice>{testResult}</Notice>}<div className="editor-footer"><Button variant="outline" disabled={testing||!draft.revision} onClick={()=>void discover()}><RefreshCw size={15}/>{testing?t("mcp.discovering"):t("mcp.runDiscovery")}</Button><Button onClick={()=>void save()}><Save size={15}/>{t("mcp.saveServer")}</Button></div><LifecyclePanel kind={t("config.kind.mcp")} id={draft.id} revision={draft.revision} lifecycle={lifecycle}/>
 {draft.lastError&&<Notice tone="error">{t("models.lastError",{error:errorMessage(draft.lastError)})}</Notice>}
 <div className="discovered-tools"><div className="section-heading"><div><h3>{t("mcp.discoveredTools")}</h3><p>{t("mcp.discoveredSubtitle")}</p></div><Badge>{discoveredTools.length}</Badge></div>{discoveredTools.length?<div>{discoveredTools.map((tool,index)=><code key={`${toolName(tool)}-${index}`}>{toolName(tool)}</code>)}</div>:<Empty title={t("mcp.noDiscoveryResult")} detail={t("mcp.noDiscoveryResultDetail")}/>}</div></section></div></div>
}

export function AgentsView({data,saveAgent,lifecycle}:{data:WorkbenchData;saveAgent:(a:AgentProfile,requestKey?:string)=>Promise<{id:string}>;lifecycle:ConfigLifecycle}){
 const[id,setId]=useState(data.agents[0]?.id??"");const selected=data.agents.find(a=>a.id===id)??data.agents[0];const[draft,setDraft]=useState(selected);const[state,setState]=useState<SaveState>("idle");const[error,setError]=useState("");const[saveKey,setSaveKey]=useState(newIdempotencyKey);
 const create=()=>setDraft({id:"new",name:t("agents.newName"),role:"reporter",description:t("agents.backendProfile"),modelId:data.models[0]?.id??"",prompt:t("agents.defaultPrompt"),tools:[],tokenBudget:20000,timeout:600,concurrency:1,subagents:0,readonly:true,version:0,revision:0,enabled:true});
 useEffect(()=>{setDraft(selected);setState(current=>current==="saved"?current:"idle")},[selected]);
 if(!draft)return <div className="page"><PageHeader title={t("agents.title")} description={t("agents.description")} action={<Button disabled={!data.models[0]} onClick={create}><CirclePlus size={15}/>{t("agents.new")}</Button>}/><Empty title={t("agents.noAgents")} detail={t("agents.noAgentsDetail")} action={<Button disabled={!data.models[0]} onClick={create}><CirclePlus size={15}/>{t("agents.create")}</Button>}/></div>;
 const save=async()=>{setState("saving");setError("");try{const saved=await saveAgent(draft,saveKey);setId(saved.id);setSaveKey(newIdempotencyKey());setState("saved")}catch(cause){setError(errorText(cause));setState("error")}};
 return <div className="page"><PageHeader title={t("agents.title")} description={t("agents.description")} action={<Button disabled={!data.models[0]} onClick={create}><CirclePlus size={15}/>{t("agents.new")}</Button>}/><div className="configuration-layout"><aside className="config-list"><div className="list-heading">{t("agents.list")}<Badge>{data.agents.length}</Badge></div>{data.agents.map(a=><button key={a.id} className={draft.id===a.id?"selected":""} onClick={()=>setId(a.id)}><span className="config-icon"><Bot size={16}/></span><span><strong>{a.name}</strong><small>{enumLabel(a.role)}</small></span><Badge>{a.readonly?t("agents.readOnly"):t("agents.executable")}</Badge></button>)}</aside>
 <section className="config-editor"><div className="editor-heading"><div><h2>{draft.name}</h2><p>{t("agents.backendProfile")}</p></div><Badge tone="blue">{draft.revision?t("common.revision", { revision: draft.revision }):t("common.revisionNew")}</Badge></div><div className="form-grid"><Field label={t("agents.field.name")}><input value={draft.name} onChange={e=>setDraft({...draft,name:e.target.value})}/></Field><Field label={t("agents.field.role")}><input value={draft.role} onChange={e=>setDraft({...draft,role:e.target.value})}/></Field><Field label={t("agents.field.model")}><select value={draft.modelId} onChange={e=>setDraft({...draft,modelId:e.target.value})}>{data.models.map(m=><option value={m.id} key={m.id}>{m.name}</option>)}</select></Field><Field label={t("agents.field.permission")}><select value={draft.readonly?"read_only":"executable"} onChange={e=>setDraft({...draft,readonly:e.target.value==="read_only"})}><option value="read_only">{t("agents.permission.readOnly")}</option><option value="executable">{t("agents.permission.executable")}</option></select></Field><div className="full-field"><Field label={t("agents.field.systemPrompt")}><textarea rows={5} value={draft.prompt} onChange={e=>setDraft({...draft,prompt:e.target.value})}/></Field></div><Field label={t("agents.field.tokenBudget")}><input type="number" value={draft.tokenBudget} onChange={e=>setDraft({...draft,tokenBudget:+e.target.value})}/></Field><Field label={t("agents.field.timeout")}><input type="number" value={draft.timeout} onChange={e=>setDraft({...draft,timeout:+e.target.value})}/></Field><Field label={t("agents.field.concurrency")}><input type="number" value={draft.concurrency} onChange={e=>setDraft({...draft,concurrency:+e.target.value})}/></Field><Field label={t("agents.field.maxSubagents")}><input type="number" value={draft.subagents} onChange={e=>setDraft({...draft,subagents:+e.target.value})}/></Field></div>
 <div className="permission-list"><span>{t("agents.toolAllowlist")}</span>{draft.tools.length?draft.tools.map(tool=><code key={tool}>{tool}</code>):<small>{t("agents.noTools")}</small>}</div>{state==="saved"&&<Notice tone="success">{t("agents.saved")}</Notice>}{state==="error"&&<Notice tone="error">{error}</Notice>}<div className="editor-footer"><span className="budget-preview">{t("agents.budgetPreview", { tokens: formatNumber(draft.tokenBudget) })}</span><Button onClick={()=>void save()}><Save size={15}/>{t("agents.saveRevision")}</Button></div><LifecyclePanel kind={t("config.kind.agent")} id={draft.id} revision={draft.revision} lifecycle={lifecycle}/></section></div></div>
}

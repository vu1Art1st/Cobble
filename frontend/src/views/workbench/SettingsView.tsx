import {useState} from "react";
import {Button} from "@/components/ui/Button";
import {Notice,PageHeader} from "@/components/workbench/Primitives";
import type {Settings,WorkbenchData} from "@/lib/workbench-types";
/**
 * The Settings screen reports what the backend enforces and nothing else.
 *
 * The backend accepts exactly one writable field and answers every other field
 * with a reason and the interface that owns it. Rendering an input for those
 * would be a save that changes nothing, so they are shown as statements, and the
 * only control on the page is the one the backend will actually apply.
 */
export function SettingsView({data,settingsError,save,reload}:{data:WorkbenchData;settingsError:string;save:(values:Record<string,number>,expectedRevision:number,idempotencyKey:string)=>Promise<void>;reload:()=>Promise<void>}){
 const settings:Settings|null=data.settings;
 const[retentionText,setRetentionText]=useState<string|null>(null);
 const[key,setKey]=useState("");
 const[busy,setBusy]=useState(false);
 const[error,setError]=useState("");
 const[done,setDone]=useState("");
 if(settingsError)return <div className="page"><PageHeader title="Settings" description="Workspace settings are read from the backend."/><Notice tone="error">Workspace settings could not be read: {settingsError}</Notice></div>;
 if(!settings)return <div className="page"><PageHeader title="Settings" description="Workspace settings are read from the backend."/><Notice>The backend did not return workspace settings for this environment.</Notice></div>;
 const retention=settings.fields.find(field=>field.field==="retentionDays");
 const writable=settings.fields.filter(field=>field.writable);
 const others=settings.fields.filter(field=>!field.writable);
 const current=retentionText??String(settings.values.retentionDays??"");
 const submit=async()=>{
  setError("");setDone("");
  const parsed=Number(current);
  if(!Number.isInteger(parsed)){setError("Retention must be a whole number of days.");return}
  // The key is minted from this operator action, not from a render, so pressing
  // the button twice after a timeout reuses the same intent.
  const idempotencyKey=key||crypto.randomUUID();setKey(idempotencyKey);setBusy(true);
  try{await save({retentionDays:parsed},settings.revision,idempotencyKey);setRetentionText(null);setKey("");setDone(`Saved as revision ${settings.revision+1}.`);await reload()}
  catch(cause){setError(cause instanceof Error?`${cause.message}${"detail" in cause&&typeof cause.detail==="string"?` | ${cause.detail}`:""}`:"The settings write failed.")}
  finally{setBusy(false)}
 };
 return <div className="page"><PageHeader title="Settings" description={`Workspace settings for the ${settings.environment} environment. Revision ${settings.revision}, updated ${settings.updatedAt}.`}/>
 {error&&<Notice tone="error">{error}</Notice>}{done&&<Notice>{done}</Notice>}
 <section className="panel"><h3>Enforced by this backend</h3>
 {writable.length===0&&<p>This backend enforces no writable workspace settings.</p>}
 {writable.map(field=><div className="setting-row" key={field.field}><label htmlFor={`setting-${field.field}`}><strong>{field.field}</strong><small>Applies to the Idempotency-Key reservation window of every new write.</small></label><div className="setting-control"><input id={`setting-${field.field}`} type="number" min={1} max={365} value={current} onChange={event=>setRetentionText(event.target.value)}/><Button disabled={busy} onClick={()=>void submit()}>{busy?"Saving…":"Save"}</Button></div></div>)}
 </section>
 <section className="panel"><h3>Not writable here</h3>
 <p>Each of these is owned by another interface. The backend refuses a write to them instead of accepting a value it does not enforce.</p>
 <table className="data-table"><thead><tr><th>Field</th><th>Status</th><th>Owner / reason</th></tr></thead><tbody>
 {others.map(field=><tr key={field.field}><td><strong>{field.field}</strong></td><td>{field.writable?"Writable":"Refused by the backend"}</td><td>{field.owner||field.reason}</td></tr>)}
 </tbody></table></section>
 <section className="panel"><h3>Backend capabilities</h3>
 <table className="data-table"><thead><tr><th>Capability</th><th>State</th><th>Endpoint</th><th>Detail</th></tr></thead><tbody>
 {data.capabilities.map(item=><tr key={item.key}><td><strong>{item.label}</strong></td><td>{item.available===null?"Not exercised":item.available?"Available":"Blocked"}</td><td><code>{item.endpoint}</code></td><td>{item.available===true?"":`${item.reason}${item.requestId?` | request_id: ${item.requestId}`:""}`}</td></tr>)}
 </tbody></table></section></div>
}

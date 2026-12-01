import {X} from "lucide-react";
import {useState} from "react";
import {Button} from "@/components/ui/Button";
import {Field,Notice} from "@/components/workbench/Primitives";
import {errorText} from "@/lib/workbench-api";
import {newIdempotencyKey} from "@/lib/workbench/http";
import type {CaseSummary,Challenge,Project} from "@/lib/workbench-types";
interface Props{
 open:boolean;cases:CaseSummary[];challenges:Challenge[];projects:Project[];activeProjectId:string;
 onClose:()=>void;onCreate:(caseId:string,goal:string,idempotencyKey:string)=>Promise<{id:string}>;
}
/**
 * "New conversation" creates a Task, not a Session.
 *
 * A Session is bound by the runtime on the first turn (contract §15.5): there is
 * no route that creates an empty one, and there will not be. The dialog therefore
 * asks for the two things a Task needs - the Case it belongs to and its goal - and
 * says plainly when the Session appears. It never pretends a Session exists.
 */
export function NewConversationDialog({open,cases,challenges,projects,activeProjectId,onClose,onCreate}:Props){
 const scoped=cases.filter(item=>!activeProjectId||item.projectId===activeProjectId);
 const[caseId,setCaseId]=useState("");
 const[goal,setGoal]=useState("");
 const[busy,setBusy]=useState(false);
 const[error,setError]=useState("");
 // The key belongs to this intent: it survives a retry of the same submission and
 // is rotated only when the operator changes what is being created.
 const[key,setKey]=useState(newIdempotencyKey);
 if(!open)return null;
 const selected=scoped.find(item=>item.id===caseId)??scoped[0];
 const label=(item:CaseSummary)=>{
  const challenge=challenges.find(value=>value.id===item.challengeId);
  const project=projects.find(value=>value.id===item.projectId);
  return `${item.name} · ${challenge?.title??item.challengeId} · ${project?.name??item.projectId}`;
 };
 const submit=async()=>{
  if(!selected||!goal.trim())return;
  setBusy(true);setError("");
  try{await onCreate(selected.id,goal.trim(),key);setGoal("");setCaseId("");setKey(newIdempotencyKey());onClose()}
  catch(cause){setError(errorText(cause))}
  finally{setBusy(false)}
 };
 return <div className="modal-layer"><button className="drawer-scrim" aria-label="Cancel new conversation" onClick={onClose}/><form className="dialog" onSubmit={event=>{event.preventDefault();void submit()}}><div className="dialog-heading"><div><h2>New conversation</h2><p>A conversation is a Task inside a Case. The Session appears with the first turn.</p></div><Button type="button" variant="ghost" size="icon-sm" aria-label="Close" onClick={onClose}><X size={17}/></Button></div>
 {scoped.length===0?<Notice tone="error">No Case exists in this project, so no conversation can be opened. A Case is created with a Challenge bundle import; the Challenges page can import one.</Notice>:<>
  <Field label="Case"><select aria-label="Conversation case" value={selected?.id??""} onChange={event=>{setCaseId(event.target.value);setKey(newIdempotencyKey())}}>{scoped.map(item=><option key={item.id} value={item.id}>{label(item)}</option>)}</select></Field>
  <Field label="Goal" hint="The goal is the task fact core stores; the runtime plans the first turn from it."><input aria-label="Conversation goal" required value={goal} onChange={event=>{setGoal(event.target.value);setKey(newIdempotencyKey())}} placeholder="e.g. Recover the flag from the attached archive"/></Field>
 </>}
 {error&&<Notice tone="error">{error}</Notice>}
 <div className="dialog-actions"><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" disabled={busy||!selected||!goal.trim()}>{busy?"Creating…":"Create task"}</Button></div></form></div>;
}

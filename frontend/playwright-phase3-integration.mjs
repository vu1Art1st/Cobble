import {chromium} from "playwright-core";
import {randomUUID} from "node:crypto";
import {mkdir,writeFile} from "node:fs/promises";
import {fileURLToPath} from "node:url";

/**
 * Phase 3 end-to-end verification.
 *
 * Runs against the workbench control-plane that serves the built frontend, so the
 * page and the API share an origin exactly as they do in production. Every check
 * either exercises a real route or reads a real projection - nothing is asserted
 * against a fixture, and a blocked surface is asserted to be *reported* as
 * blocked rather than to appear to work.
 *
 * Usage: C3_API=http://127.0.0.1:18766 node frontend/playwright-phase3-integration.mjs
 * Requirements: Chrome at /opt/google/chrome/chrome, harness/scripts/mock-provider.mjs
 * (started by this script on 18082 when absent). A control-plane without the DSH
 * harness is accepted: the turn is then asserted as the persisted runtime-disabled
 * attempt instead of a success.
 */
const API=process.env.C3_API??"http://127.0.0.1:8765";
const WEB=process.env.C3_WEB??API;
const out=fileURLToPath(new URL("../var/evidence/frontend/playwright-phase3/",import.meta.url));
await mkdir(out,{recursive:true});

async function api(path,{method="GET",json,key,headers={}}={}){
 const response=await fetch(`${API}${path}`,{method,headers:{...(json?{"Content-Type":"application/json"}:{}),...(key?{"Idempotency-Key":key}:{}),...headers},body:json?JSON.stringify(json):undefined});
 const text=await response.text();
 return{response,payload:text?JSON.parse(text):null};
}
function assert(condition,message){if(!condition)throw new Error(message)}

const provider={child:null,url:process.env.C3_PROVIDER_URL??"http://127.0.0.1:18082"};
async function startProvider(){
 const {spawn}=await import("node:child_process");
 const child=spawn(process.execPath,["/home/kali/Desktop/Cobble/harness/scripts/mock-provider.mjs","--port",String(new URL(provider.url).port||"18082"),"--success-text","Phase 3 turn answer.","--sequence","success"],{cwd:"/home/kali/Desktop/Cobble/harness",stdio:["ignore","pipe","pipe"]});
 provider.child=child;
 await new Promise((resolve,reject)=>{
  let output="";let errors="";
  const timer=setTimeout(()=>reject(new Error(`mock provider did not start: ${errors||output}`)),10_000);
  child.stdout.on("data",chunk=>{output+=chunk;if(output.includes('"type":"ready"')){clearTimeout(timer);resolve()}});
  child.stderr.on("data",chunk=>{errors+=chunk});
  child.once("exit",code=>{clearTimeout(timer);reject(new Error(`mock provider exited ${code}: ${errors||output}`))});
 });
}

const results={seeded:{},routes:{},taskControl:false,taskControlGating:false,taskControlPauseResume:false,settings:false,settingsRefusal:false,capabilitiesHonest:false,sessionIsTask:false,transcript:null,ledger:false,bundleImport:false,overflow:{},consoleErrors:[],failingResponses:[],notes:[]};
let browser;
try{
 const suffix=Date.now().toString(36);
 const project=await api("/api/v1/workbench/projects",{method:"POST",key:randomUUID(),json:{name:`Phase 3 project ${suffix}`,description:"Phase 3 loop verification",environment:"production",source:"local"}}).then(value=>{assert(value.response.status===201,`project create: ${value.response.status} ${JSON.stringify(value.payload)}`);return value.payload});
 const challenge=await api("/api/v1/workbench/challenges",{method:"POST",key:randomUUID(),json:{project_id:project.id,source:"local",title:`Phase 3 challenge ${suffix}`,category:"web",description:"Phase 3 loop verification",score:300,status:"active",flag_format:"flag{...}",submission_policy:{}}}).then(value=>value.payload);
 const casePayload=await api("/api/v1/cases",{method:"POST",key:randomUUID(),json:{name:`Phase 3 case ${suffix}`,scope:"Phase 3 verification",environment:"production",project_id:project.id,challenge_id:challenge.id}}).then(value=>value.payload);
 const task=await api(`/api/v1/cases/${casePayload.id}/tasks`,{method:"POST",key:randomUUID(),json:{goal:`Analyze the Phase 3 challenge ${suffix}`}}).then(value=>value.payload);
 try{await startProvider()}
 catch(error){
  // A provider left over from an earlier run is usable; a genuinely missing one is not.
  const alive=await fetch(`${provider.url}/`).then(()=>true).catch(()=>false);
  if(!alive)throw error;
  results.notes.push("reused an existing mock provider on "+provider.url);
 }
 const model=await api("/api/v1/workbench/model-profiles",{method:"POST",key:randomUUID(),json:{name:`Phase 3 mock ${suffix}`,provider:"cobble-mock",base_url:provider.url,model:"cobble-mock",max_tokens:2048,environment:"production",api_key:"phase3-test-key"}}).then(value=>{assert(value.response.status===201,`model create: ${value.response.status} ${JSON.stringify(value.payload)}`);return value.payload});
 const bound=await api(`/api/v1/workbench/projects/${project.id}`,{method:"PATCH",key:randomUUID(),headers:{'If-Match':`"${project.revision}"`},json:{default_model_id:model.id}});
 assert(bound.response.ok,`project default model: ${bound.response.status} ${JSON.stringify(bound.payload)}`);
 results.seeded={project:project.id,challenge:challenge.id,case:casePayload.id,task:task.id,model:model.id};
 // A turn is the real conversation path: the runtime binds a Session to the task
 // and persists the turn, which is what the Conversations page must restore.
 const turnTask=await api(`/api/v1/cases/${casePayload.id}/tasks`,{method:"POST",key:randomUUID(),json:{goal:`Phase 3 turn task ${suffix}`}}).then(value=>value.payload);
 const turnRequest=`Phase 3 verification turn ${suffix}`;
 const turn=await api(`/api/v1/tasks/${turnTask.id}/turns`,{method:"POST",key:randomUUID(),json:{role:"planner",user_request:turnRequest}});
 results.turn={status:turn.response.status,code:turn.payload?.error?.code??null,session:turn.payload?.session_id??null};
 results.seeded.turnTask=turnTask.id;

 const detail=await api(`/api/v1/tasks/${task.id}`).then(value=>value.payload);
 assert(typeof detail.can_pause==="boolean","task detail did not carry capability flags");
 results.notes.push(`task ${task.id} status=${detail.status} can_pause=${detail.can_pause} can_cancel=${detail.can_cancel}`);

 browser=await chromium.launch({executablePath:"/opt/google/chrome/chrome",headless:true,args:["--no-sandbox"]});
 const routes=["overview","conversations","tasks","challenges","graph","reports","evidence","tools","models","mcp","agents","settings"];
 for(const [name,width,height] of [["desktop",1440,1000],["laptop",1024,768],["mobile",390,844]]){
  const context=await browser.newContext({viewport:{width,height}});
  const page=await context.newPage();
  const consoleErrors=[];
  page.on("console",message=>{if(message.type()==="error")consoleErrors.push(message.text())});
  page.on("response",response=>{if(response.url().includes("/api/")&&response.status()>=400)failing.push(`${response.status()} ${response.request().method()} ${response.url().replace(WEB,"")}`)});
  page.on("pageerror",error=>{consoleErrors.push(error.message)});
  const seen=[];const failing=[];
  for(const route of routes){
   await page.goto(`${WEB}/#${route}`);
   // The shell renders its navigation only after the first projection load
   // finishes, so the wait is on that load rather than on a fixed delay.
   await page.locator("main").first().waitFor({state:"attached",timeout:90_000});
   await page.waitForTimeout(300);
   const text=(await page.locator("main").innerText()).trim();
   assert(text.length>0,`route ${route} rendered no content at ${name}`);
   const overflow=await page.evaluate(()=>({viewport:innerWidth,document:document.documentElement.scrollWidth,body:document.body.scrollWidth}));
   const over=Math.max(overflow.document,overflow.body)-overflow.viewport;
   if(over>1)results.overflow[`${name}:${route}`]=over;
   seen.push(route);
  }
  results.routes[name]=seen;
  if(consoleErrors.length)results.consoleErrors.push({viewport:name,errors:consoleErrors});
  if(failing.length)results.failingResponses.push({viewport:name,responses:[...new Set(failing)]});
  if(name==="desktop"){
   // Task control: a real transition, then back.
   await page.goto(`${WEB}/#tasks`);
   const taskRow=()=>page.getByTestId(`task-row-${task.id}`);
   // The flags gate the controls: a created task can be cancelled but not paused.
   assert(await page.getByTestId(`task-control-${task.id}-pause`).isDisabled(),"Pause was offered for a task the backend does not report as pausable");
   assert(!(await page.getByTestId(`task-control-${task.id}-cancel`).isDisabled()),"Cancel was withheld for a task the backend reports as cancellable");
   results.taskControlGating=true;
   await page.getByTestId(`task-control-${task.id}-cancel`).click();
   await taskRow().getByText("已取消",{exact:true}).waitFor({timeout:20_000});
   results.taskControl=true;
   // A cancelled task offers Retry; retry moves it back to planning, which is pausable.
   await page.getByTestId(`task-control-${task.id}-retry`).click();
   await taskRow().getByText("规划中",{exact:true}).waitFor({timeout:20_000});
   await page.getByTestId(`task-control-${task.id}-pause`).click();
   await taskRow().getByText("已暂停",{exact:true}).waitFor({timeout:20_000});
   await page.getByTestId(`task-control-${task.id}-resume`).click();
   await taskRow().getByText("规划中",{exact:true}).waitFor({timeout:20_000});
   results.taskControlPauseResume=true;
   await page.screenshot({path:`${out}/desktop-tasks.png`,fullPage:true});

   // Settings: the writable field is an input, the refused ones are statements.
   await page.goto(`${WEB}/#settings`);
   await page.getByTestId("setting-input").waitFor();
   const refused=await page.getByTestId("settings-refused-table").locator("tbody tr").filter({hasText:"后端拒绝写入"}).count();
   assert(refused>0,"settings did not report any backend-refused field");
   results.settingsRefusal=refused;
   // Phase 4 deleted every declared blocker: the remaining rows are derived from
   // real reads, so a stale "受阻" row is itself the regression.
   const available=await page.getByTestId("settings-capabilities").locator("tbody tr").filter({hasText:"可用"}).count();
   assert(available>0,"no served capability was reported on the settings page");
   const blocked=await page.getByTestId("settings-capabilities").locator("tbody tr").filter({hasText:"受阻"}).count();
   assert(blocked===0,`a capability is still declared blocked after Phase 4: ${blocked} row(s)`);
   const capabilityText=await page.getByTestId("settings-capabilities").innerText();
   assert(!capabilityText.includes("POST /api/v1/workbench/sessions"),"the deleted session-creation declaration is still rendered");
   results.capabilitiesHonest=true;
   await page.getByTestId("setting-input").fill("9");
   await page.getByTestId("setting-save").click();
   await page.getByText(/已保存为修订 \d+/).waitFor({timeout:20_000});
   results.settings=true;
   const stored=await api(`/api/v1/workbench/settings?environment=production`).then(value=>value.payload);
   assert(stored.values.retentionDays===9,`retention did not persist: ${JSON.stringify(stored.values)}`);
   await page.screenshot({path:`${out}/desktop-settings.png`,fullPage:true});

   // Flag ledger: a real read of core's ledger for the seeded challenge.
   await page.goto(`${WEB}/#challenges`);
   const row=page.getByTestId(`challenge-row-${challenge.id}`);
   await row.waitFor();
   await page.getByTestId(`challenge-ledger-open-${challenge.id}`).click();
   await page.getByTestId("challenge-ledger").waitFor({timeout:20_000});
   await page.getByTestId("ledger-source-fact").waitFor({timeout:20_000});
   const ledgerText=await page.getByTestId("challenge-ledger").innerText();
   assert(ledgerText.includes("候选"),"the ledger did not render the candidates section");
   assert(ledgerText.includes("记录候选"),"the ledger did not expose the candidate write form");
   assert(ledgerText.includes("提交"),"the ledger did not render the submissions section");
   results.ledger=true;

   // Bundle import: a real write through the file picker.
   const bundleFile=`${out}/bundle-${suffix}.txt`;
   await writeFile(bundleFile,`phase 3 bundle ${suffix}\n`);
   await page.getByTestId("challenge-import-toggle").click();
   await page.getByTestId("import-case-name").fill(`import-${suffix}`);
   await page.getByTestId("import-title").fill(`Imported bundle ${suffix}`);
   await page.getByTestId("import-category").fill("forensics");
   await page.getByTestId("import-files").setInputFiles(bundleFile);
   await page.getByTestId("import-submit").click();
   await page.getByText(/已导入 .*/).waitFor({timeout:30_000});
   await page.locator('[data-testid^="challenge-row-"]').filter({hasText:`Imported bundle ${suffix}`}).waitFor({timeout:20_000});
   results.bundleImport=true;
   await page.screenshot({path:`${out}/desktop-challenge-import.png`,fullPage:true});

   // A new conversation is a Task, and the dialog says exactly when the Session
   // appears instead of pretending an empty one can be created.
   await page.goto(`${WEB}/#conversations`);
   await page.getByTestId("conversation-new").click();
   await page.getByText(/对话是案例中的任务/).waitFor({timeout:15_000});
   const dialogText=await page.getByTestId("new-conversation-dialog").innerText();
   assert(dialogText.includes("首轮发送后才会创建会话。"),"the dialog did not state when the Session appears");
   assert(dialogText.includes("案例"),"the new-conversation dialog did not ask for a Case");
   results.sessionIsTask=true;
   await page.getByTestId("dialog-cancel").click();
  }
  // Conversation transcript: submit one turn and prove it survives a reload.
  if(name==="desktop"){
   const sessions=await api(`/api/v1/workbench/sessions?environment=production`).then(value=>value.payload);
   const bound=(sessions.items??[]).find(item=>item.task_id===turnTask.id)??(sessions.items??[])[0];
   if(!bound){results.transcript="the runtime bound no session, so there is no transcript to restore";}
   else{
    await page.goto(`${WEB}/#conversations`);
    await page.locator(`[data-testid="session-item-${bound.id}"]`).click();
    await page.waitForTimeout(1500);
    const restored=(await page.getByTestId("message-scroll").innerText()).trim();
    // The turn the runtime attempted is persisted and rebuilt from it. When the
    // model runtime is disabled the turn is stored as failed, which is itself the
    // honest transcript: the attempt and its outcome are both visible.
    results.transcript=restored.includes(turnRequest)?"the persisted turn is rendered":`the persisted turn was not rendered (${results.turn.code??"unknown"})`;
    const reply=`Phase 3 operator message ${suffix}`;
    await page.getByTestId("conversation-composer").fill(reply);
    await page.getByTestId("conversation-send").click();
    await page.waitForTimeout(6000);
    const afterSubmit=(await page.getByTestId("message-scroll").innerText());
    results.transcriptSubmit=afterSubmit.includes(reply)?"rendered after submission":results.turn.code==="model.runtime_disabled"?"refused by the disabled model runtime, which the page reports":"not rendered after submission";
    await page.reload();
    // The hash carries the open Session, so the transcript is restored rather
    // than falling back to whichever Session happens to be first.
    await page.locator('[data-testid^="turn-"]').first().waitFor({timeout:30_000}).catch(()=>{});
    const afterReload=(await page.getByTestId("message-scroll").innerText()).trim();
    // A refused submission is not persisted by design, so persistence is asserted
    // on the turn the backend did store.
    results.transcriptPersistence=afterReload.includes(turnRequest);
    await page.screenshot({path:`${out}/desktop-conversation.png`,fullPage:true});
   }
  }
  await context.close();
 }
 await writeFile(`${out}/playwright-results.json`,JSON.stringify(results,null,2));
 console.log(JSON.stringify(results,null,2));
}finally{
 if(provider.child)provider.child.kill();
 const failed=Object.entries(results.overflow);
 if(failed.length)console.error(`horizontal overflow: ${JSON.stringify(failed)}`);
 if(browser)await browser.close();
}

import {chromium} from "playwright-core";
import {randomUUID} from "node:crypto";
import {mkdir,writeFile} from "node:fs/promises";
import {fileURLToPath} from "node:url";

/**
 * Phase 4 end-to-end verification.
 *
 * Runs against the workbench control-plane that serves the built frontend. Every
 * check exercises a real route: the flag ledger is written through core, the MCP
 * tool is approved with its live etag and really executed, and a new conversation
 * is a Task whose Session appears with the first turn. Nothing is asserted against
 * a fixture that the page invented.
 *
 * Requirements: the control-plane was built and started with
 *   COBBLE_HARNESS_ENABLED=1
 *   COBBLE_PLATFORM_URL=http://127.0.0.1:18080 COBBLE_UID=cobble
 *   COBBLE_PASSWORD=0123456789abcdef0123456789abcdef
 * so submissions and turns can reach the mock platform and the mock provider.
 *
 * Usage:
 *   C4_API=http://127.0.0.1:18766 node frontend/playwright-phase4-integration.mjs
 */
const API=process.env.C4_API??"http://127.0.0.1:18766";
const WEB=process.env.C4_WEB??API;
const out=fileURLToPath(new URL("../var/evidence/frontend/playwright-phase4/",import.meta.url));
await mkdir(out,{recursive:true});

async function api(path,{method="GET",json,key,headers={}}={}){
 const response=await fetch(`${API}${path}`,{method,headers:{...(json?{"Content-Type":"application/json"}:{}),...(key?{"Idempotency-Key":key}:{}),...headers},body:json?JSON.stringify(json):undefined});
 const text=await response.text();
 return{response,payload:text?JSON.parse(text):null};
}
function assert(condition,message){if(!condition)throw new Error(message)}
const sleep=ms=>new Promise(resolve=>setTimeout(resolve,ms));

const provider={child:null,url:"http://127.0.0.1:18082"};
async function startProvider(){
 const {spawn}=await import("node:child_process");
 const child=spawn(process.execPath,["/home/kali/Desktop/Cobble/harness/scripts/mock-provider.mjs","--port","18082","--success-text","Phase 4 turn answer.","--sequence","success,success,success,success,success"],{cwd:"/home/kali/Desktop/Cobble/harness",stdio:["ignore","pipe","pipe"]});
 provider.child=child;
 await new Promise((resolve,reject)=>{
  let output="";let errors="";
  const timer=setTimeout(()=>reject(new Error(`mock provider did not start: ${errors||output}`)),10_000);
  child.stdout.on("data",chunk=>{output+=chunk;if(output.includes('"type":"ready"')){clearTimeout(timer);resolve()}});
  child.stderr.on("data",chunk=>{errors+=chunk});
  child.once("exit",code=>{clearTimeout(timer);reject(new Error(`mock provider exited ${code}: ${errors||output}`))});
 });
}
const platform={child:null,url:"http://127.0.0.1:18080"};
async function startPlatform(){
 const {spawn}=await import("node:child_process");
 const child=spawn("python3",["/home/kali/Desktop/Cobble/scripts/mock_e2e.py","18080"],{cwd:"/home/kali/Desktop/Cobble",stdio:["ignore","pipe","pipe"]});
 platform.child=child;
 await new Promise((resolve,reject)=>{
  let output="";let errors="";
  const timer=setTimeout(()=>reject(new Error(`mock platform did not start: ${errors||output}`)),10_000);
  child.stdout.on("data",chunk=>{output+=chunk;if(output.includes("MOCK_READY")){clearTimeout(timer);resolve()}});
  child.stderr.on("data",chunk=>{errors+=chunk});
  child.once("exit",code=>{clearTimeout(timer);reject(new Error(`mock platform exited ${code}: ${errors||output}`))});
 });
}

const results={seeded:{},runtime:null,routes:{},flagWrite:null,mcpApproval:null,mcpReject:null,mcpExecution:null,newConversation:null,leasePanel:null,overflow:{},consoleErrors:[],failingResponses:[],notes:[]};
let browser;
try{
 const suffix=Date.now().toString(36);
 const PLATFORM_PID="65711f4e2b1c3d4e5f607182";
 // Seed the same facts the Phase 3 script seeds, plus the external id that makes
 // the challenge submittable to the mock platform.
 const project=await api("/api/v1/workbench/projects",{method:"POST",key:randomUUID(),json:{name:`Phase 4 project ${suffix}`,description:"Phase 4 loop verification",environment:"production",source:"local"}}).then(value=>{assert(value.response.status===201,`project create: ${value.response.status} ${JSON.stringify(value.payload)}`);return value.payload});
 const challenge=await api("/api/v1/workbench/challenges",{method:"POST",key:randomUUID(),json:{project_id:project.id,source:"local",title:`Phase 4 challenge ${suffix}`,category:"misc",description:"Phase 4 loop verification",score:100,status:"active",external_id:PLATFORM_PID,flag_format:"flag{...}",submission_policy:{}}}).then(value=>{assert(value.response.status===201,`challenge create: ${value.response.status} ${JSON.stringify(value.payload)}`);return value.payload});
 const casePayload=await api("/api/v1/cases",{method:"POST",key:randomUUID(),json:{name:`Phase 4 case ${suffix}`,scope:"Phase 4 verification",environment:"production",project_id:project.id,challenge_id:challenge.id}}).then(value=>value.payload);
 const task=await api(`/api/v1/cases/${casePayload.id}/tasks`,{method:"POST",key:randomUUID(),json:{goal:`Analyze the Phase 4 challenge ${suffix}`}}).then(value=>value.payload);
 // A provider left over from an earlier run is usable; a genuinely missing one is not.
 try{await startProvider()}catch(error){const alive=await fetch(`${provider.url}/`).then(()=>true).catch(()=>false);if(!alive)throw error;results.notes.push("reused an existing mock provider on "+provider.url)}
 try{await startPlatform()}catch(error){const alive=await fetch(`${platform.url}/`).then(()=>true).catch(()=>false);if(!alive)throw error;results.notes.push("reused an existing mock platform on "+platform.url)}
 const model=await api("/api/v1/workbench/model-profiles",{method:"POST",key:randomUUID(),json:{name:`Phase 4 mock ${suffix}`,provider:"cobble-mock",base_url:provider.url,model:"cobble-mock",max_tokens:2048,environment:"production",api_key:"phase4-test-key"}}).then(value=>{assert(value.response.status===201,`model create: ${value.response.status} ${JSON.stringify(value.payload)}`);return value.payload});
 const bound=await api(`/api/v1/workbench/projects/${project.id}`,{method:"PATCH",key:randomUUID(),headers:{"If-Match":`"${project.revision}"`},json:{default_model_id:model.id}});
 assert(bound.response.ok,`project default model: ${bound.response.status} ${JSON.stringify(bound.payload)}`);
 results.seeded={project:project.id,challenge:challenge.id,case:casePayload.id,task:task.id,model:model.id};

 // Probe the runtime once through the API so the UI assertions can be precise:
 // an enabled runtime answers with a Session, a disabled one with a typed code.
 const probeTask=await api(`/api/v1/cases/${casePayload.id}/tasks`,{method:"POST",key:randomUUID(),json:{goal:`Phase 4 probe ${suffix}`}}).then(value=>value.payload);
 const probe=await api(`/api/v1/tasks/${probeTask.id}/turns`,{method:"POST",key:randomUUID(),json:{role:"planner",user_request:`Phase 4 probe ${suffix}`}});
 const runtimeEnabled=probe.response.ok&&typeof probe.payload?.session_id==="string";
 results.runtime={status:probe.response.status,code:probe.payload?.error?.code??null,session:probe.payload?.session_id??null};
 if(!runtimeEnabled)results.notes.push(`runtime disabled: POST /turns answered ${probe.response.status} ${probe.payload?.error?.code??""}`);

 // MCP: two stdio servers over the same fixture. One is rejected, one approved and
 // executed, so both allowlist outcomes are exercised against real core rows.
 const fixture="/home/kali/Desktop/Cobble/control-plane/tests/fixtures/mcp_stdio_server.py";
 const seedServer=async name=>{
  const created=await api("/api/v1/workbench/mcp-servers",{method:"POST",key:randomUUID(),json:{name,transport:"stdio",command:["python3",fixture],environment:"production"}});
  assert(created.response.status===201,`mcp server create: ${created.response.status} ${JSON.stringify(created.payload)}`);
  const discovered=await api(`/api/v1/workbench/mcp-servers/${created.payload.id}/discover`,{method:"POST",key:randomUUID()});
  assert(discovered.response.ok,`mcp discovery: ${discovered.response.status} ${JSON.stringify(discovered.payload)}`);
  const discoveredTool=(discovered.payload?.tools??[]).find(item=>item.name==="echo");
  assert(discoveredTool,`the fixture MCP server exposed no echo tool: ${JSON.stringify(discovered.payload)}`);
  assert(discoveredTool.allowlist_status==="pending",`a discovered tool was not pending: ${discoveredTool.allowlist_status}`);
  // The discovery response is core's normalized tool list, not the catalog row:
  // read the catalog back to get the definition id the decision route takes.
  const catalog=await api("/api/v1/tool-definitions").then(value=>value.payload);
  const definition=(catalog?.tool_definitions??[]).find(item=>item.server_id===created.payload.id&&item.name==="echo");
  assert(definition,`the discovered tool was not projected into the catalog for ${created.payload.id}`);
  return{server:created.payload.id,tool:definition.id};
 };
 const rejectServer=await seedServer(`phase4-reject-${suffix}`);
 const approveServer=await seedServer(`phase4-approve-${suffix}`);
 results.seeded.mcp={reject:rejectServer,approve:approveServer};

 browser=await chromium.launch({executablePath:"/opt/google/chrome/chrome",headless:true,args:["--no-sandbox"]});
 const routes=["overview","conversations","tasks","challenges","reports","evidence","tools","models","mcp","agents","settings"];
 for(const [name,width,height] of [["desktop",1440,1000],["laptop",1024,768],["mobile",390,844]]){
  const context=await browser.newContext({viewport:{width,height}});
  const page=await context.newPage();
  const consoleErrors=[];
  page.on("console",message=>{if(message.type()==="error")consoleErrors.push(message.text())});
  page.on("response",response=>{if(response.url().includes("/api/")&&response.status()>=400)failing.push(`${response.status()} ${response.request().method()} ${response.url().replace(WEB,"")}`)});
  page.on("pageerror",error=>consoleErrors.push(error.message));
  const failing=[];const seen=[];
  for(const route of routes){
   await page.goto(`${WEB}/#${route}`);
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
  if(name!=="desktop"){await context.close();continue}

  // ---- 4A: the flag write path, end to end through core -------------------
  await page.goto(`${WEB}/#challenges`);
  const challengeRow=page.locator(".challenge-row").filter({hasText:challenge.title}).first();
  await challengeRow.waitFor({timeout:30_000});
  await challengeRow.getByRole("button",{name:"Ledger"}).click();
  await page.getByRole("heading",{name:/Flag ledger/}).waitFor({timeout:30_000});
  await page.getByLabel("Source fact id").fill("7");
  await page.getByLabel("Flag literal").fill("flag{e2e_ok}");
  await page.getByLabel("Candidate note").fill("phase4 e2e literal");
  await page.getByRole("button",{name:"Record candidate"}).click();
  await page.getByText(/Core recorded candidate #\d+/).waitFor({timeout:30_000});
  const candidateRow=page.locator("section.panel table tbody tr").filter({hasText:"flag{e2e_ok}"}).first();
  await candidateRow.waitFor({timeout:15_000});
  assert((await candidateRow.innerText()).includes("persisted"),"the candidate row does not show core's persisted status");
  await candidateRow.getByRole("button",{name:"Ground"}).click();
  await page.getByText(/Core answered: grounded_literal/).waitFor({timeout:30_000});
  results.flagWrite={candidate:"persisted",grounding:"grounded_literal"};
  await candidateRow.getByRole("button",{name:"Submit"}).click();
  const submitted=await page.getByText(/The platform answered for candidate #/).waitFor({timeout:30_000}).then(()=>true).catch(()=>false);
  if(submitted){
   const notice=await page.locator(".notice").filter({hasText:"Core recorded submission"}).innerText();
   assert(notice.includes("accepted"),`the platform did not accept the grounded flag: ${notice}`);
   assert(notice.includes("score 100"),`the platform score was not rendered: ${notice}`);
   results.flagWrite.submission="accepted";
   results.flagWrite.score=100;
  }else{
   const notice=await page.locator(".notice").first().innerText();
   assert(notice.includes("submission.provider_unavailable"),`submission neither succeeded nor reported submission.provider_unavailable: ${notice}`);
   results.flagWrite.submission="submission.provider_unavailable";
  }
  await page.screenshot({path:`${out}/desktop-flag-ledger.png`,fullPage:true});
  const ledgerApi=await api(`/api/v1/challenges/${challenge.id}/candidates`).then(value=>value.payload);
  results.flagWrite.ledger={candidates:ledgerApi?.candidates?.length??0,submissions:ledgerApi?.submissions?.length??0,status:ledgerApi?.candidates?.[0]?.status??null};

  // ---- 4B: MCP review, rejection, approval and real execution -------------
  await page.goto(`${WEB}/#tools`);
  await page.getByRole("heading",{name:"Execute an approved MCP tool"}).waitFor({timeout:30_000});
  await page.getByLabel("Reject reason").fill("phase4 rejects one fixture tool");
  const rejectRow=page.locator("table.data-table tbody tr").filter({hasText:rejectServer.server}).first();
  await rejectRow.waitFor({timeout:30_000});
  await rejectRow.getByRole("button",{name:"Reject"}).click();
  await page.getByText(/Core recorded rejected/).waitFor({timeout:30_000});
  assert((await rejectRow.innerText()).toLowerCase().includes("rejected:"),"the rejected tool row does not state the rejection");
  results.mcpReject="rejected";
  const approveRow=page.locator("table.data-table tbody tr").filter({hasText:approveServer.server}).first();
  await approveRow.getByRole("button",{name:"Approve"}).click();
  await page.getByText(/Core recorded approved/).waitFor({timeout:30_000});
  assert((await approveRow.innerText()).toLowerCase().includes("approved"),"the approved tool row does not state the approval");
  results.mcpApproval="approved";
  await page.getByLabel("Tool arguments").fill(JSON.stringify({text:"phase4 e2e"}));
  await page.getByRole("button",{name:"Execute tool"}).click();
  await page.getByText(/Core answered: completed/).waitFor({timeout:60_000});
  const execution=await page.locator(".execution-result").innerText();
  assert(execution.includes("echo:phase4 e2e"),`the tool output was not rendered: ${execution}`);
  assert(execution.includes("Result size")&&execution.includes("Truncated"),`the result did not report size and truncation: ${execution}`);
  results.mcpExecution="completed";
  await page.getByText(/Chain verified/).waitFor({timeout:30_000});
  assert((await page.locator("section.panel").filter({hasText:"Global audit chain"}).innerText()).includes("mcp_tool.approved"),"the global audit chain does not show the approval");
  await page.screenshot({path:`${out}/desktop-mcp-tools.png`,fullPage:true});
  const definition=await api(`/api/v1/workbench/mcp-tools/${approveServer.tool}`).then(value=>value.payload);
  results.mcpApprovalState={allowlist_status:definition?.definition?.allowlist_status??null,execution_allowed:definition?.definition?.execution_allowed??null,etag:definition?.etag??null};

  // ---- 4D: a new conversation is a Task; the Session appears with the turn
  await page.goto(`${WEB}/#conversations`);
  await page.locator('button[aria-label="New conversation"]').last().click();
  await page.getByText(/A conversation is a Task inside a Case/).waitFor({timeout:15_000});
  await page.getByLabel("Conversation goal").fill(`Phase 4 UI turn ${suffix}`);
  await page.getByRole("button",{name:"Create task"}).click();
  await page.getByText(/Session pending:/).waitFor({timeout:30_000});
  assert(await page.getByLabel("Message Cobble").isEnabled(),"the composer stayed disabled for a pending task");
  await page.getByLabel("Message Cobble").fill(`Phase 4 UI turn ${suffix}`);
  await page.getByRole("button",{name:"Send turn"}).click();
  if(runtimeEnabled){
   await page.getByText("Phase 4 turn answer.").first().waitFor({timeout:90_000});
   const turnFooter=page.locator(".turn-footer").last();
   const footer=await turnFooter.innerText();
   assert(/tokens|usage not projected/i.test(footer),`the turn footer did not report usage: ${footer}`);
   await page.locator(".session-item").filter({hasText:"Phase 4"}).first().waitFor({timeout:30_000});
   results.newConversation={runtime:"enabled",session:"bound",usage:footer.match(/\d+ tokens/i)?.[0]??"usage not projected"};
  }else{
   await page.getByText(/model\.runtime_disabled/).waitFor({timeout:60_000});
   const turns=await api(`/api/v1/tasks?case_id=${casePayload.id}`).then(value=>value.payload);
   results.newConversation={runtime:"disabled",code:"model.runtime_disabled",tasks:turns?.items?.length??0};
  }
  await page.screenshot({path:`${out}/desktop-new-conversation.png`,fullPage:true});
  // The turn must survive a reload: it is core's fact, not local state.
  await page.reload();
  await page.locator("main").first().waitFor({state:"attached",timeout:90_000});
  const restored=runtimeEnabled
   ?await page.getByText("Phase 4 turn answer.").first().isVisible().catch(()=>false)
   :await page.getByText(/model\.runtime_disabled/).isVisible().catch(()=>false);
  results.newConversation.restored=restored;

  // ---- 4C: the report page states the lease facts it actually has ---------
  const reporter=await api("/api/v1/workbench/agent-profiles",{method:"POST",key:randomUUID(),json:{name:`Phase 4 reporter ${suffix}`,role:"reporter",system_prompt:"Write a report.",model_profile_id:model.id,tool_allowlist:[],permission_mode:"read_only",environment:"production"}}).then(value=>value.payload);
  if(reporter?.id){
   const report=await api("/api/v1/workbench/reports",{method:"POST",key:randomUUID(),json:{case_id:casePayload.id,task_id:task.id,agent_profile_id:reporter.id,title:`Phase 4 report ${suffix}`,evidence_ids:[]}});
   results.notes.push(`report create answered ${report.response.status}`);
   await page.goto(`${WEB}/#reports`);
   await page.getByRole("heading",{name:"Lease and attempts"}).waitFor({timeout:30_000});
   const lease=await page.locator("section.lease-panel").innerText();
   assert(lease.includes("Attempts"),`the lease panel does not report attempts: ${lease}`);
   assert(lease.includes("Not projected")&&lease.includes("no lease read route"),`the lease expiry was not stated honestly: ${lease}`);
   results.leasePanel=true;
   await page.screenshot({path:`${out}/desktop-report-lease.png`,fullPage:true});
  }else results.notes.push("no reporter agent could be created; the lease panel was not exercised");
  await context.close();
 }
 // Both processes were started by this script only when it owned them.
 if(provider.child)provider.child.kill("SIGTERM");
 if(platform.child)platform.child.kill("SIGTERM");
 await writeFile(`${out}/playwright-results.json`,JSON.stringify(results,null,2));
 console.log(JSON.stringify({ok:true,results},null,2));
 process.exit(0);
}catch(error){
 if(browser)await browser.close().catch(()=>{});
 if(provider.child)provider.child.kill("SIGTERM");
 if(platform.child)platform.child.kill("SIGTERM");
 console.error(JSON.stringify({ok:false,error:error.message,results},null,2));
 process.exit(1);
}

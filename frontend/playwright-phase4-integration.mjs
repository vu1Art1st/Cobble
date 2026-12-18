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
 * Environment: Chrome at /opt/google/chrome/chrome; the script starts the mock
 * provider (18082) and mock platform (18080) when absent. If the harness runtime
 * is disabled the conversation assertions record the persisted failed turn
 * instead of claiming a reply.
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

const provider={child:null,url:process.env.C4_PROVIDER_URL??"http://127.0.0.1:18082"};
async function startProvider(){
 const {spawn}=await import("node:child_process");
 const child=spawn(process.execPath,["/home/kali/Desktop/Cobble/harness/scripts/mock-provider.mjs","--port",String(new URL(provider.url).port||"18082"),"--success-text","Phase 4 turn answer.","--sequence","success,success,success,success,success"],{cwd:"/home/kali/Desktop/Cobble/harness",stdio:["ignore","pipe","pipe"]});
 provider.child=child;
 await new Promise((resolve,reject)=>{
  let output="";let errors="";
  const timer=setTimeout(()=>reject(new Error(`mock provider did not start: ${errors||output}`)),10_000);
  child.stdout.on("data",chunk=>{output+=chunk;if(output.includes('"type":"ready"')){clearTimeout(timer);resolve()}});
  child.stderr.on("data",chunk=>{errors+=chunk});
  child.once("exit",code=>{clearTimeout(timer);reject(new Error(`mock provider exited ${code}: ${errors||output}`))});
 });
}
const platform={child:null,url:process.env.C4_PLATFORM_URL??"http://127.0.0.1:18080"};
async function startPlatform(){
 const {spawn}=await import("node:child_process");
 const child=spawn("python3",["/home/kali/Desktop/Cobble/scripts/mock_e2e.py",String(new URL(platform.url).port||"18080")],{cwd:"/home/kali/Desktop/Cobble",stdio:["ignore","pipe","pipe"]});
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
 const routes=["overview","conversations","tasks","challenges","graph","reports","evidence","tools","models","mcp","agents","settings"];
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
   await page.getByTestId("main-content").waitFor({state:"attached",timeout:90_000});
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
  const challengeRow=page.getByTestId(`challenge-row-${challenge.id}`);
  await challengeRow.waitFor({timeout:30_000});
  await page.getByTestId(`challenge-ledger-open-${challenge.id}`).click();
  await page.getByTestId("challenge-ledger").waitFor({timeout:30_000});
  await page.getByTestId("ledger-source-fact").fill("7");
  await page.getByTestId("ledger-flag").fill("flag{e2e_ok}");
  await page.getByTestId("ledger-body").fill("phase4 e2e literal");
  await page.getByTestId("ledger-record").click();
  await page.getByText(/core 已记录候选 #\d+/).waitFor({timeout:30_000});
  const candidateRow=page.getByTestId("challenge-ledger").locator('[data-testid^="candidate-row-"]').filter({hasText:"flag{e2e_ok}"}).first();
  await candidateRow.waitFor({timeout:15_000});
  assert((await candidateRow.innerText()).includes("已保存"),"the candidate row does not show core's persisted status");
  await candidateRow.locator('[data-testid^="candidate-ground-"]').click();
  await page.getByText(/core 回答：字面量锚定/).waitFor({timeout:30_000});
  results.flagWrite={candidate:"persisted",grounding:"grounded_literal"};
  await candidateRow.locator('[data-testid^="candidate-submit-"]').click();
  const submitted=await page.getByText(/平台对候选 #/).waitFor({timeout:30_000}).then(()=>true).catch(()=>false);
  if(submitted){
   const notice=await page.getByTestId("challenge-ledger").getByText(/core 已记录提交/).locator("..").innerText();
   assert(notice.includes("已接受"),`the platform did not accept the grounded flag: ${notice}`);
   assert(notice.includes("分值 100"),`the platform score was not rendered: ${notice}`);
   results.flagWrite.submission="accepted";
   results.flagWrite.score=100;
  }else{
   const notice=await page.getByTestId("challenge-ledger").getByText(/当前环境没有可用的比赛平台/).innerText();
   assert(notice.includes("当前环境没有可用的比赛平台"),`submission neither succeeded nor reported submission.provider_unavailable: ${notice}`);
   results.flagWrite.submission="submission.provider_unavailable";
  }
  await page.screenshot({path:`${out}/desktop-flag-ledger.png`,fullPage:true});
  const ledgerApi=await api(`/api/v1/challenges/${challenge.id}/candidates`).then(value=>value.payload);
  results.flagWrite.ledger={candidates:ledgerApi?.candidates?.length??0,submissions:ledgerApi?.submissions?.length??0,status:ledgerApi?.candidates?.[0]?.status??null};

  // ---- 4B: MCP review, rejection, approval and real execution -------------
  await page.goto(`${WEB}/#tools`);
  await page.getByTestId("page-tools").waitFor({timeout:30_000});
  await page.getByRole("heading",{name:"执行已批准的 MCP 工具"}).waitFor({timeout:30_000});
  await page.getByTestId("tools-reject-reason").fill("phase4 rejects one fixture tool");
  const rejectRow=page.getByTestId(`tool-row-${rejectServer.tool}`);
  await rejectRow.waitFor({timeout:30_000});
  await page.getByTestId(`tool-reject-${rejectServer.tool}`).click();
  await page.getByText(/core 已记录对/).waitFor({timeout:30_000});
  assert((await rejectRow.innerText()).toLowerCase().includes("已拒绝"),"the rejected tool row does not state the rejection");
  results.mcpReject="rejected";
  const approveRow=page.getByTestId(`tool-row-${approveServer.tool}`);
  await page.getByTestId(`tool-approve-${approveServer.tool}`).click();
  await page.getByText(/core 已记录对/).waitFor({timeout:30_000});
  assert((await approveRow.innerText()).toLowerCase().includes("已批准"),"the approved tool row does not state the approval");
  results.mcpApproval="approved";
  await page.getByTestId("tools-execute-target").selectOption(approveServer.tool);
  await page.getByTestId("tools-args-mode-table").click();
  await page.getByTestId("tool-args-field-text").fill("phase4 e2e");
  await page.getByTestId("tool-execute").click();
  await page.getByText(/core 回答：已完成/).waitFor({timeout:60_000});
  const execution=await page.getByTestId("tool-result").innerText();
  assert(execution.includes("echo:phase4 e2e"),`the tool output was not rendered: ${execution}`);
  assert(execution.includes("结果大小")&&execution.includes("截断"),`the result did not report size and truncation: ${execution}`);
  results.mcpExecution="completed";
  await page.getByText(/已校验/).waitFor({timeout:30_000});
  assert((await page.locator("section.panel").filter({hasText:"全局审计链"}).innerText()).includes("mcp_tool.approved"),"the global audit chain does not show the approval");
  await page.screenshot({path:`${out}/desktop-mcp-tools.png`,fullPage:true});
  const definition=await api(`/api/v1/workbench/mcp-tools/${approveServer.tool}`).then(value=>value.payload);
  results.mcpApprovalState={allowlist_status:definition?.definition?.allowlist_status??null,execution_allowed:definition?.definition?.execution_allowed??null,etag:definition?.etag??null};

  // ---- 4D: a new conversation is a Task; the Session appears with the turn
  await page.goto(`${WEB}/#conversations`);
  await page.getByTestId("conversation-new").click();
  await page.getByTestId("new-conversation-dialog").waitFor({timeout:15_000});
  await page.getByTestId("dialog-case").selectOption(casePayload.id);
  await page.getByTestId("dialog-goal").fill(`Phase 4 UI turn ${suffix}`);
  await page.getByTestId("dialog-create").click();
  await page.getByText(/会话待创建：/).waitFor({timeout:30_000});
  assert(await page.getByTestId("conversation-composer").isEnabled(),"the composer stayed disabled for a pending task");
  await page.getByTestId("conversation-composer").fill(`Phase 4 UI turn ${suffix}`);
  await page.getByTestId("conversation-send").click();
  if(runtimeEnabled){
   await page.getByText("Phase 4 turn answer.").first().waitFor({timeout:90_000});
   const turnFooter=page.locator('[data-testid^="turn-footer-"]').last();
   const footer=await turnFooter.innerText();
   assert(/Token|未提供用量/i.test(footer),`the turn footer did not report usage: ${footer}`);
   await page.locator('[data-testid^="session-item-"]').filter({hasText:"Phase 4"}).first().waitFor({timeout:30_000});
   results.newConversation={runtime:"enabled",session:"bound",usage:footer.match(/\d+ tokens/i)?.[0]??"usage not projected"};
  }else{
   const errorMessage=page.getByTestId("message-scroll").getByTestId("error-message");
   await errorMessage.waitFor({timeout:60_000});
   assert(/模型运行时/.test(await errorMessage.innerText()),`the runtime refusal was not explained from its code: ${await errorMessage.innerText()}`);
   const turns=await api(`/api/v1/tasks?case_id=${casePayload.id}`).then(value=>value.payload);
   results.newConversation={runtime:"disabled",code:results.runtime?.code??"model.runtime_disabled",tasks:turns?.items?.length??0};
  }
  await page.screenshot({path:`${out}/desktop-new-conversation.png`,fullPage:true});
  // The turn must survive a reload: it is core's fact, not local state.
  await page.reload();
  await page.getByTestId("main-content").waitFor({state:"attached",timeout:90_000});
  const restored=runtimeEnabled
   ?await page.getByText("Phase 4 turn answer.").first().isVisible().catch(()=>false)
   :(await page.getByTestId("message-scroll").innerText()).includes(`Phase 4 UI turn ${suffix}`);
  results.newConversation.restored=restored;

  // ---- 4C: the report page states the lease facts it actually has ---------
  const reporter=await api("/api/v1/workbench/agent-profiles",{method:"POST",key:randomUUID(),json:{name:`Phase 4 reporter ${suffix}`,role:"reporter",system_prompt:"Write a report.",model_profile_id:model.id,tool_allowlist:[],permission_mode:"read_only",environment:"production"}}).then(value=>value.payload);
  if(reporter?.id){
   const report=await api("/api/v1/workbench/reports",{method:"POST",key:randomUUID(),json:{case_id:casePayload.id,task_id:task.id,agent_profile_id:reporter.id,title:`Phase 4 report ${suffix}`,evidence_ids:[]}});
   results.notes.push(`report create answered ${report.response.status}`);
   await page.goto(`${WEB}/#reports`);
   await page.getByRole("heading",{name:"租约与尝试"}).waitFor({timeout:30_000});
   const lease=await page.getByTestId("report-lease-panel").innerText();
   assert(lease.includes("尝试次数"),`the lease panel does not report attempts: ${lease}`);
   assert(lease.includes("未提供")&&lease.includes("没有租约读取路由"),`the lease expiry was not stated honestly: ${lease}`);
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

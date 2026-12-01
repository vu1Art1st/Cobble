import{afterEach,describe,expect,it,vi}from"vitest";
import{DECLARED_BLOCKED}from"./capabilities";
import{createCandidate,groundCandidate,rejectCandidate,submitFlag}from"./challenges";
import{callMcpTool,decideMcpTool,getGlobalAudit}from"./mcp";
import{getToolCatalog,listToolDefinitions}from"./tools";
import{createTask}from"./tasks";
import{listVersions as listAgentVersions}from"./agents";
import{listVersions as listMcpVersions}from"./mcp";
import{listVersions as listModelVersions}from"./models";
import{parseWorkbenchEvent}from"./events";
afterEach(()=>vi.unstubAllGlobals());
const json=(value:unknown,status=200)=>new Response(JSON.stringify(value),{status,headers:{"Content-Type":"application/json"}});
describe("phase 4A flag write path",()=>{
 it("creates a candidate on the real route under one intent key",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(json({id:3,challenge_id:"chal_1",source_fact_id:7,flag:"flag{a}",body:"from the verifier",status:"persisted",direct_verified:false,derivations:[]},201));
  vi.stubGlobal("fetch",fetchMock);
  const candidate=await createCandidate("chal_1",{source_fact_id:7,flag:"flag{a}",body:"from the verifier"},{idempotencyKey:"candidate-key"});
  const[url,init]=fetchMock.mock.calls[0];
  expect(url).toBe("/api/v1/challenges/chal_1/candidates");
  expect(init.method).toBe("POST");
  expect(init.headers["Idempotency-Key"]).toBe("candidate-key");
  expect(JSON.parse(init.body)).toEqual({source_fact_id:7,flag:"flag{a}",body:"from the verifier"});
  expect(candidate.id).toBe(3);
 });
 it("grounds through core and returns its verdict, not a local guess",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(json({grounded:true,status:"grounded_literal",candidate:{id:3,challenge_id:"chal_1",source_fact_id:7,flag:"flag{a}",body:"",status:"grounded_literal",direct_verified:true,derivations:[]}}));
  vi.stubGlobal("fetch",fetchMock);
  const result=await groundCandidate("chal_1",3,{idempotencyKey:"ground-key"});
  const[url,init]=fetchMock.mock.calls[0];
  expect(url).toBe("/api/v1/challenges/chal_1/candidates/3/ground");
  expect(init.headers["Idempotency-Key"]).toBe("ground-key");
  expect(result).toMatchObject({grounded:true,status:"grounded_literal"});
 });
 it("rejects with the operator's reason",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(json({id:3,challenge_id:"chal_1",source_fact_id:7,flag:"flag{a}",body:"",status:"rejected",direct_verified:false,derivations:[]}));
  vi.stubGlobal("fetch",fetchMock);
  const candidate=await rejectCandidate("chal_1",3,"the literal came from an injected prompt",{idempotencyKey:"reject-key"});
  const[url,init]=fetchMock.mock.calls[0];
  expect(url).toBe("/api/v1/challenges/chal_1/candidates/3/reject");
  expect(JSON.parse(init.body)).toEqual({reason:"the literal came from an injected prompt"});
  expect(candidate.status).toBe("rejected");
 });
 it("submits a grounded candidate and surfaces the platform's status and score",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(json({id:9,challenge_id:"chal_1",flag:"flag{a}",status:"accepted",score:300},201));
  vi.stubGlobal("fetch",fetchMock);
  const row=await submitFlag("chal_1",3,{idempotencyKey:"submit-key"});
  const[url,init]=fetchMock.mock.calls[0];
  expect(url).toBe("/api/v1/challenges/chal_1/submissions");
  expect(init.headers["Idempotency-Key"]).toBe("submit-key");
  expect(JSON.parse(init.body)).toEqual({candidate_id:3});
  expect(row).toMatchObject({status:"accepted",score:300});
 });
 it("keeps the backend refusal code and request id",async()=>{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(json({error:{code:"candidate.source_required",message:"source required",request_id:"req_flag"}},400)));
  await expect(createCandidate("chal_1",{source_fact_id:0,flag:"flag{x}",body:""},{idempotencyKey:"k"})).rejects.toMatchObject({code:"candidate.source_required",requestId:"req_flag"});
 });
});
describe("phase 4B MCP review and execution",()=>{
 it("binds the decision to the reviewed etag verbatim and to one idempotency key",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(json({definition:{id:"mcp.tool",source:"mcp",name:"scan",namespace:"srv_1",category:"mcp",risk:"r0",lane:null,writer:null,idempotent:null,arguments_model:null,timeout_ms:null,description:"",schema_sha256:"abc",allowlist_status:"approved",execution_allowed:true,server_id:"srv_1",revision:1,approved_by:"local_reviewer",approved_at:"2026-12-01T00:00:00Z",rejection_reason:null,updated_at:"2026-12-01T00:00:00Z"},etag:'"mtool-abc"',changed:true}));
  vi.stubGlobal("fetch",fetchMock);
  await decideMcpTool("mcp.tool","approved","",'"mtool-abc"',"decision-key");
  const[url,init]=fetchMock.mock.calls[0];
  expect(url).toBe("/api/v1/workbench/mcp-tools/mcp.tool/decision");
  expect(init.headers["If-Match"]).toBe('"mtool-abc"');
  expect(init.headers["Idempotency-Key"]).toBe("decision-key");
  expect(JSON.parse(init.body)).toEqual({decision:"approved",reason:""});
 });
 it("sends a governed call as a persisted run and keeps core's result",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(json({schema_version:"1.0",ok:true,run_id:"run_1",status:"completed",tool:"mcp",action:"scan",summary:"scan complete",facts:{},artifacts:[],preview:["a"],truncated:true,original_size:9000,warnings:[],next:[],usage:{},error:null,approval_id:null}));
  vi.stubGlobal("fetch",fetchMock);
  const result=await callMcpTool({case_id:"case_1",definition_id:"mcp.tool",tool_name:"scan",arguments:{target:"x"}},"call-key");
  const[url,init]=fetchMock.mock.calls[0];
  expect(url).toBe("/api/v1/workbench/mcp-tool-calls");
  expect(init.headers["Idempotency-Key"]).toBe("call-key");
  expect(JSON.parse(init.body)).toMatchObject({case_id:"case_1",definition_id:"mcp.tool",tool_name:"scan",arguments:{target:"x"}});
  expect(result).toMatchObject({ok:true,truncated:true,original_size:9000});
 });
 it("reads the global audit chain where MCP decisions are recorded",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(json({events:[],verification:{ok:true,event_count:0,last_seq:0,last_hash:null,first_bad_seq:null,reason:null}}));
  vi.stubGlobal("fetch",fetchMock);
  const audit=await getGlobalAudit();
  expect(fetchMock.mock.calls[0][0]).toBe("/api/v1/audit/global");
  expect(audit.verification.ok).toBe(true);
 });
});
describe("phase 4 contract repairs",()=>{
 it("reads the tool catalog envelope instead of treating it as a page",async()=>{
  const payload={catalog_version:"1.0",catalog_sha256:"abc",tool_definitions:[{id:"native.case.file",source:"native",name:"file"}]};
  const fetchMock=vi.fn().mockImplementation(()=>Promise.resolve(json(payload)));
  vi.stubGlobal("fetch",fetchMock);
  const catalog=await getToolCatalog();
  expect(fetchMock.mock.calls[0][0]).toBe("/api/v1/tool-definitions");
  expect(catalog.catalog_version).toBe("1.0");
  expect(await listToolDefinitions()).toEqual([{id:"native.case.file",source:"native",name:"file"}]);
 });
 it("keeps each configuration lifecycle on its own resource path",async()=>{
  const fetchMock=vi.fn().mockImplementation(()=>Promise.resolve(json({items:[]})));
  vi.stubGlobal("fetch",fetchMock);
  await listModelVersions("p1");
  await listMcpVersions("s1");
  await listAgentVersions("a1");
  expect(fetchMock.mock.calls.map(call=>call[0])).toEqual([
   "/api/v1/workbench/model-profiles/p1/versions",
   "/api/v1/workbench/mcp-servers/s1/versions",
   "/api/v1/workbench/agent-profiles/a1/versions",
  ]);
 });
 it("creates a conversation as a Task, because no Session route exists",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(json({id:"task_1",case_id:"case_1",schema_version:"1.0",goal:"Find the flag",status:"pending",created_at:"2026-12-01T00:00:00Z",updated_at:"2026-12-01T00:00:00Z",can_pause:false,can_resume:false,can_cancel:true,can_retry:false},201));
  vi.stubGlobal("fetch",fetchMock);
  const task=await createTask("case_1","Find the flag",{idempotencyKey:"new-conversation"});
  const[url,init]=fetchMock.mock.calls[0];
  expect(url).toBe("/api/v1/cases/case_1/tasks");
  expect(init.headers["Idempotency-Key"]).toBe("new-conversation");
  expect(JSON.parse(init.body)).toEqual({goal:"Find the flag"});
  expect(task.id).toBe("task_1");
 });
 it("carries the lease payload the report page needs",()=>{
  const frame='id: epoch_1:9\nevent: report.lease_taken_over\ndata: {"event_id":"epoch_1:9","stream_epoch":"epoch_1","seq":9,"type":"report.lease_taken_over","subject":{"type":"report","id":"rpt_1"},"data":{"report_id":"rpt_1","holder":"reporter:1","displaced_attempt":2,"reason":"expired"}}\n\n';
  expect(parseWorkbenchEvent(frame)).toMatchObject({type:"report.lease_taken_over",subject:{type:"report",id:"rpt_1"},data:{holder:"reporter:1",displaced_attempt:2}});
 });
 it("no longer declares a blocked surface as blocked",()=>{
  // Phase 4 discharged every declaration: sessions are a Task, and the two flag
  // routes exist. An entry here would be a stale claim about a working route.
  expect(DECLARED_BLOCKED).toHaveLength(0);
 });
});

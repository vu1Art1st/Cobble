import {afterEach,describe,expect,it,vi} from "vitest";
import {detectCapabilities} from "./capabilities";
import {getFlagLedger,importBundle} from "./challenges";
import {mutateJson,request} from "./http";
import {saveSettings} from "./settings";
import {controlTask} from "./tasks";
afterEach(()=>vi.unstubAllGlobals());
describe("phase 3 write discipline",()=>{
 it("reuses one Idempotency-Key and the original body when a transport failure is retried",async()=>{
  const fetchMock=vi.fn()
   .mockRejectedValueOnce(new TypeError("network down"))
   .mockResolvedValueOnce(new Response(JSON.stringify({id:"tsk_1",status:"paused"}),{status:200,headers:{"Content-Type":"application/json"}}));
  vi.stubGlobal("fetch",fetchMock);
  const result=await mutateJson("POST","/api/v1/tasks/tsk_1/pause",{reason:"operator"}, {idempotencyKey:"intent-key"});
  expect(result).toMatchObject({status:"paused"});
  expect(fetchMock).toHaveBeenCalledTimes(2);
  const first=fetchMock.mock.calls[0][1];
  const second=fetchMock.mock.calls[1][1];
  // A retry is a replay of the same intent, never a second write.
  expect(first.headers["Idempotency-Key"]).toBe("intent-key");
  expect(second.headers["Idempotency-Key"]).toBe("intent-key");
  expect(second.body).toBe(first.body);
 });
 it("does not retry a backend answer, and keeps its code and request_id",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(new Response(JSON.stringify({error:{code:"task.not_pausable",message:"Cannot pause",request_id:"req_pause"}}),{status:400}));
  vi.stubGlobal("fetch",fetchMock);
  await expect(mutateJson("POST","/api/v1/tasks/tsk_1/pause",undefined,{idempotencyKey:"k"})).rejects.toMatchObject({code:"task.not_pausable",requestId:"req_pause"});
  expect(fetchMock).toHaveBeenCalledTimes(1);
 });
 it("sends PUT with the caller's key and an If-Match revision",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(new Response(JSON.stringify({revision:3}),{status:200,headers:{"Content-Type":"application/json"}}));
  vi.stubGlobal("fetch",fetchMock);
  await saveSettings({retentionDays:7},2,"production",{idempotencyKey:"settings-key"});
  const [url,init]=fetchMock.mock.calls[0];
  expect(url).toContain("/api/v1/workbench/settings?environment=production");
  expect(init.method).toBe("PUT");
  expect(init.headers["Idempotency-Key"]).toBe("settings-key");
  expect(JSON.parse(init.body)).toEqual({expected_revision:2,values:{retentionDays:7}});
 });
 it("mints a key for a control action so the operator's click is the intent",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(new Response(JSON.stringify({id:"tsk_1",status:"planning",can_pause:true,can_resume:false,can_cancel:true,can_retry:false}),{status:200,headers:{"Content-Type":"application/json"}}));
  vi.stubGlobal("fetch",fetchMock);
  const task=await controlTask("tsk_1","retry");
  // The control endpoint answers with the wire DTO, including the new flags.
  expect(task.can_retry).toBe(false);
  expect(task.can_pause).toBe(true);
  const [url,init]=fetchMock.mock.calls[0];
  expect(url).toBe("/api/v1/tasks/tsk_1/retry");
  expect(typeof init.headers["Idempotency-Key"]).toBe("string");
  expect(init.headers["Idempotency-Key"].length).toBeGreaterThan(8);
 });
});
describe("capability detection",()=>{
 it("reports an available capability when its endpoint answers",async()=>{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(new Response(JSON.stringify({items:[],next_cursor:null,has_more:false}),{status:200,headers:{"Content-Type":"application/json"}})));
  const [capability]=await detectCapabilities([{key:"task.control",label:"Task control",endpoint:"POST /x",reason:"unavailable",probe:signal=>request("/x",{}, {signal})}]);
  expect(capability).toMatchObject({key:"task.control",available:true,reason:""});
 });
 it("quotes the backend's own code and request_id when a capability is blocked",async()=>{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(new Response(JSON.stringify({error:{code:"http.not_found",message:"Resource was not found",request_id:"req_blocked"}}),{status:404})));
  const [capability]=await detectCapabilities([{key:"turn.history",label:"Turn history",endpoint:"GET /turns",reason:"history is not served",probe:signal=>request("/turns",{}, {signal})}]);
  expect(capability.available).toBe(false);
  expect(capability.endpoint).toBe("GET /turns");
  // The operator sees why, and the request_id to quote to the backend.
  expect(capability.reason).toBe("http.not_found: history is not served");
  expect(capability.requestId).toBe("req_blocked");
 });
});
describe("challenge bundle import and flag ledger",()=>{
 it("posts base64 bundle files to the real import route under one key",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(new Response(JSON.stringify({challenge:{id:"chal_1"},case_id:"case_1",attachment_ids:["att_1"],import_status:"completed"}),{status:202,headers:{"Content-Type":"application/json"}}));
  vi.stubGlobal("fetch",fetchMock);
  await importBundle({project_id:"prj_1",case_name:"web-01",title:"Warmup",category:"web",score:100,flag_format:"flag{...}",files:[{filename:"a.txt",mime_type:"text/plain",content_base64:"aGk="}]},{idempotencyKey:"import-key"});
  const [url,init]=fetchMock.mock.calls[0];
  expect(url).toBe("/api/v1/workbench/challenges/import-bundle");
  expect(init.headers["Idempotency-Key"]).toBe("import-key");
  expect(JSON.parse(init.body)).toMatchObject({project_id:"prj_1",case_name:"web-01",title:"Warmup",files:[{filename:"a.txt",content_base64:"aGk="}]});
 });
 it("reads the flag ledger from the compatibility route",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(new Response(JSON.stringify({challenge_id:"chal_1",candidates:[{id:1,challenge_id:"chal_1",source_fact_id:9,flag:"flag{a}",body:"",status:"proposed",direct_verified:true,derivations:[]}],submissions:[]}),{status:200,headers:{"Content-Type":"application/json"}}));
  vi.stubGlobal("fetch",fetchMock);
  const ledger=await getFlagLedger("chal_1");
  expect(fetchMock.mock.calls[0][0]).toBe("/api/v1/challenges/chal_1/candidates");
  expect(ledger.candidates[0]).toMatchObject({flag:"flag{a}",direct_verified:true});
 });
});

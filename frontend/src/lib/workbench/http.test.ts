import {afterEach,describe,expect,it,vi} from "vitest";
import {allPages,getJson,mutateJson,WorkbenchApiError} from "./http";
afterEach(()=>vi.unstubAllGlobals());
describe("workbench HTTP adapter",()=>{
 it("sends revision and idempotency headers and preserves API error identity",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(new Response(JSON.stringify({ok:false,error:{code:"resource.revision_conflict",message:"Revision mismatch",request_id:"req_conflict"}}),{status:409,headers:{"Content-Type":"application/json"}}));
  vi.stubGlobal("fetch",fetchMock);
  const operation=mutateJson("PATCH","/api/v1/workbench/model-profiles/mdp_1",{max_tokens:1},{revision:2,idempotencyKey:"retry-key"});
  await expect(operation).rejects.toMatchObject({status:409,code:"resource.revision_conflict",requestId:"req_conflict"});
  expect(fetchMock.mock.calls[0][1].headers).toMatchObject({"If-Match":"\"2\"","Idempotency-Key":"retry-key"});
 });
 it("preserves 401 responses instead of falling back to local state",async()=>{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(new Response(JSON.stringify({error:{code:"auth.required",message:"Authentication required",request_id:"req_auth"}}),{status:401})));
  await expect(getJson("/api/v1/workbench/sessions")).rejects.toMatchObject({status:401,code:"auth.required"});
 });
 it("follows opaque cursors without constructing them",async()=>{
  const fetchMock=vi.fn().mockResolvedValueOnce(new Response(JSON.stringify({items:[{id:"one"}],next_cursor:"opaque/next+value",has_more:true}))).mockResolvedValueOnce(new Response(JSON.stringify({items:[{id:"two"}],next_cursor:null,has_more:false})));
  vi.stubGlobal("fetch",fetchMock);
  await expect(allPages<{id:string}>("/api/v1/workbench/tasks")).resolves.toEqual([{id:"one"},{id:"two"}]);
  expect(fetchMock.mock.calls[1][0]).toContain("cursor=opaque%2Fnext%2Bvalue");
 });
 it("maps timeouts to a typed client error",async()=>{
  vi.useFakeTimers();
  vi.stubGlobal("fetch",vi.fn().mockImplementation((_url:string,init:RequestInit)=>new Promise((_resolve,reject)=>init.signal?.addEventListener("abort",()=>reject(new DOMException("aborted","AbortError"))))));
  const operation=getJson("/api/v1/workbench/dashboard",{timeoutMs:10});
  const assertion=expect(operation).rejects.toMatchObject({code:"client.timeout",status:0});
  await vi.advanceTimersByTimeAsync(20);
  await assertion;
  vi.useRealTimers();
 });
 it("does not treat malformed error payloads as a request ID",async()=>{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(new Response("not-json",{status:503})));
  await expect(getJson("/api/v1/workbench/dashboard")).rejects.toBeInstanceOf(WorkbenchApiError);
 });
});

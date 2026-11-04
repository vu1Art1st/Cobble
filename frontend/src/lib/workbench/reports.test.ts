import{afterEach,describe,expect,it,vi}from"vitest";
import{createReport,retryReport}from"./reports";
afterEach(()=>vi.unstubAllGlobals());
const queued={id:"rpt_1",case_id:"case_1",challenge_id:"ch_1",task_id:"task_1",session_id:null,agent_profile_id:"agent_1",title:"Report",status:"queued",version:null,artifact_id:null,evidence_ids:[],failure:null,generation_mode:null,attempt_count:1,created_at:"2026-11-04T00:00:00Z",updated_at:"2026-11-04T00:00:00Z",generated_at:null};
describe("report idempotency adapter",()=>{
 it("accepts 202 and reuses the same key and byte-identical body",async()=>{
  const fetchMock=vi.fn().mockImplementation(()=>Promise.resolve(new Response(JSON.stringify(queued),{status:202,headers:{"Content-Type":"application/json"}})));
  vi.stubGlobal("fetch",fetchMock);
  await createReport("case_1","task_1","agent_1","Report",[],"report-key");
  await createReport("case_1","task_1","agent_1","Report",[],"report-key");
  expect(fetchMock.mock.calls[0][1].headers).toMatchObject({"Idempotency-Key":"report-key"});
  expect(fetchMock.mock.calls[1][1].headers).toMatchObject({"Idempotency-Key":"report-key"});
  expect(fetchMock.mock.calls[0][1].body).toBe(fetchMock.mock.calls[1][1].body);
 });
 it("reuses the same retry key",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(new Response(JSON.stringify(queued),{status:202,headers:{"Content-Type":"application/json"}}));
  vi.stubGlobal("fetch",fetchMock);
  await retryReport("rpt_1","retry-key");
  expect(fetchMock.mock.calls[0][1].headers).toMatchObject({"Idempotency-Key":"retry-key"});
 });
});

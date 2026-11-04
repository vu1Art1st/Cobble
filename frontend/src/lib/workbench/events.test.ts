import{afterEach,describe,expect,it,vi}from"vitest";
import{parseWorkbenchEvent,subscribeWorkbench}from"./events";
afterEach(()=>{vi.unstubAllGlobals();vi.useRealTimers()});
const frame=(id:string,epoch:string,seq:number,type="report.completed")=>`id: ${id}\nevent: ${type}\ndata: {"event_id":"${id}","stream_epoch":"${epoch}","seq":${seq},"type":"${type}"}\n\n`;
describe("workbench event stream",()=>{
 it("parses standard SSE id and event fields",()=>{
  expect(parseWorkbenchEvent(frame("epoch_1:7","epoch_1",7))).toEqual({event_id:"epoch_1:7",stream_epoch:"epoch_1",seq:7,type:"report.completed"});
  expect(parseWorkbenchEvent(": keepalive\n\n")).toBeNull();
 });
 it("deduplicates events and resumes with Last-Event-ID",async()=>{
  vi.useFakeTimers();const requests:RequestInit[]=[];
  vi.stubGlobal("fetch",vi.fn().mockImplementation((_url:string,init:RequestInit)=>{
   requests.push(init);
   const body=new ReadableStream<Uint8Array>({start(controller){const value=new TextEncoder().encode(frame("epoch_1:7","epoch_1",7));controller.enqueue(value);controller.enqueue(value);controller.close()}});
   return Promise.resolve(new Response(body,{status:200,headers:{"Content-Type":"text/event-stream"}}));
  }));
  const controller=new AbortController();const eventChanged=vi.fn();const states=vi.fn();
  const stop=subscribeWorkbench(eventChanged,states,controller.signal);
  await vi.advanceTimersByTimeAsync(1_000);
  expect(eventChanged).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(29_000);
  expect(requests).toHaveLength(2);
  expect(requests[1].headers).toMatchObject({"Last-Event-ID":"epoch_1:7"});
  expect(states).toHaveBeenCalledWith("live");
  expect(states).toHaveBeenCalledWith("polling");
  stop();controller.abort();
 });
 it("uses the new epoch id after a reconnect",()=>{
  expect(parseWorkbenchEvent(frame("epoch_2:1","epoch_2",1,"config.activated"))).toMatchObject({event_id:"epoch_2:1",stream_epoch:"epoch_2",seq:1});
 });
 it("subscribes to an exact case scope",async()=>{
  const fetchMock=vi.fn().mockResolvedValue(new Response(new ReadableStream<Uint8Array>({start(controller){controller.close()}}),{status:200,headers:{"Content-Type":"text/event-stream"}}));
  vi.stubGlobal("fetch",fetchMock);
  const controller=new AbortController();const stop=subscribeWorkbench(()=>undefined,()=>undefined,controller.signal,{kind:"case",id:"case_1"});
  await Promise.resolve();
  expect(fetchMock.mock.calls[0][0]).toContain("environment=production&scope=case&case_id=case_1");
  stop();controller.abort();
 });
});

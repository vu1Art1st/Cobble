import {afterEach,describe,expect,it,vi} from "vitest";
import {subscribeWorkbench} from "./events";
afterEach(()=>{vi.unstubAllGlobals();vi.useRealTimers()});
describe("workbench event stream",()=>{
 it("deduplicates events and resumes with Last-Event-ID",async()=>{
  vi.useFakeTimers();
  const requests:RequestInit[]=[];
  vi.stubGlobal("fetch",vi.fn().mockImplementation((_url:string,init:RequestInit)=>{
   requests.push(init);
   const body=new ReadableStream<Uint8Array>({start(controller){controller.enqueue(new TextEncoder().encode('data: {"event_id":"evt_1","stream_epoch":"epoch_1","seq":7,"type":"task.updated"}\n\n'));controller.close()}});
   return Promise.resolve(new Response(body,{status:200}));
  }));
  const controller=new AbortController();const eventChanged=vi.fn();const states=vi.fn();
  let seenEvent=false;const changed=()=>{if(!seenEvent){seenEvent=true;eventChanged()}};
  const stop=subscribeWorkbench(changed,states,controller.signal);
  await vi.advanceTimersByTimeAsync(30_000);
  expect(eventChanged).toHaveBeenCalledTimes(1);
  expect(requests).toHaveLength(2);
  expect(requests[1].headers).toMatchObject({"Last-Event-ID":"epoch_1:7"});
  expect(states).toHaveBeenCalledWith("polling");
  stop();controller.abort();
 });
});

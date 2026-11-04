import { request, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";
export type StreamState="polling"|"connecting"|"live"|"reconnecting";
export interface StreamEvent{event_id:string;stream_epoch:string;seq:number;type:string}
export interface StreamScope{kind:"global"|"project"|"case"|"session"|"task";id?:string}
interface EventFrame{id:string;event:string;data:string}
export function parseEventFrame(frame:string):EventFrame|null{
  const values:Record<string,string>={};const data:string[]=[];
  for(const line of frame.split(/\r?\n/)){
    if(!line||line.startsWith(":"))continue;
    const separator=line.indexOf(":");const field=separator<0?line:line.slice(0,separator);const value=separator<0?"":line.slice(separator+1).replace(/^ /,"");
    if(field==="data")data.push(value);else if(field==="id"||field==="event")values[field]=value;
  }
  if(data.length===0)return null;
  return{id:values.id??"",event:values.event??"message",data:data.join("\n")};
}
export function parseWorkbenchEvent(frame:string):StreamEvent|null{
  const parsed=parseEventFrame(frame);if(!parsed)return null;
  try{
    const payload=JSON.parse(parsed.data) as Partial<StreamEvent>;
    if(typeof payload.stream_epoch!=="string"||typeof payload.seq!=="number"||typeof payload.type!=="string")return null;
    const eventId=parsed.id||`${payload.stream_epoch}:${payload.seq}`;
    if(!/^[^:\s]+:\d+$/.test(eventId))return null;
    return{event_id:eventId,stream_epoch:payload.stream_epoch,seq:payload.seq,type:payload.type};
  }catch{return null}
}
const eventPath=(scope?:StreamScope)=>{
  const kind=scope?.kind??"global";const parameters=new URLSearchParams({environment:WORKBENCH_ENVIRONMENT,scope:kind});
  if(scope?.id)parameters.set(`${kind}_id`,scope.id);
  return`${WORKBENCH_PATH}/events?${parameters.toString()}`;
};
export function subscribeWorkbench(onChange:()=>void,onState:(state:StreamState)=>void,signal:AbortSignal,scope?:StreamScope):()=>void{
  let stopped=false;let reader:ReadableStreamDefaultReader<Uint8Array>|undefined;let poll:ReturnType<typeof setInterval>|undefined;let retry:ReturnType<typeof setTimeout>|undefined;let controller:AbortController|undefined;let lastEventId="";
  const seen=new Set<string>();
  const fallback=()=>{onState("polling");poll??=setInterval(onChange,15_000)};
  const connect=async()=>{
    if(stopped)return;
    onState(lastEventId?"reconnecting":"connecting");controller=new AbortController();const abort=()=>controller?.abort();signal.addEventListener("abort",abort,{once:true});
    try{
      const response=await request(eventPath(scope),{headers:{Accept:"text/event-stream",...(lastEventId?{"Last-Event-ID":lastEventId}:{})},cache:"no-store"},{signal:controller.signal,timeoutMs:0});
      if(!response.body)throw new Error("SSE response body is unavailable");
      if(poll){clearInterval(poll);poll=undefined}
      onState("live");reader=response.body.getReader();const decoder=new TextDecoder();let buffer="";
      while(!stopped){
        const{done,value}=await reader.read();if(done)break;
        buffer+=decoder.decode(value,{stream:true});const frames=buffer.split(/\r?\n\r?\n/);buffer=frames.pop()??"";
        for(const frame of frames){
          const event=parseWorkbenchEvent(frame);if(!event)continue;
          lastEventId=event.event_id;
          if(!seen.has(event.event_id)){seen.add(event.event_id);onChange()}
        }
      }
    }catch{/* Missing or disconnected streams use honest polling. */}
    finally{signal.removeEventListener("abort",abort)}
    if(!stopped){fallback();retry=setTimeout(()=>{void connect()},30_000)}
  };
  void connect();
  return()=>{stopped=true;controller?.abort();void reader?.cancel();if(poll)clearInterval(poll);if(retry)clearTimeout(retry)};
}

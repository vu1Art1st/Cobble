import {fixtures} from "./workbench-test-fixtures";
import type {AgentProfile,McpServer,Message,ModelProfile,Settings,WorkbenchData} from "./workbench-legacy-test-types";
const KEY="cobble.workbench.mock.v1";
const clone=<T,>(v:T):T=>JSON.parse(JSON.stringify(v)) as T;
const wait=(ms=100)=>new Promise(r=>setTimeout(r,ms));
function read():WorkbenchData{try{const saved=localStorage.getItem(KEY);if(saved)return {...clone(fixtures),...JSON.parse(saved) as Partial<WorkbenchData>};}catch{/* deterministic fallback */}return clone(fixtures)}
function write(data:WorkbenchData){try{localStorage.setItem(KEY,JSON.stringify(data));}catch{/* memory response remains usable */}}
export const apiSource={mode:"mock" as const,label:"Demo data · local Mock Adapter"};
export const workbenchApi={
async load(){await wait();return read()},
async sendMessage(sessionId:string,content:string):Promise<Message>{await wait(300);const d=read();const m:Message={id:`msg-${Date.now()}`,sessionId,role:"user",content,time:"Now"};d.messages.push(m);const s=d.sessions.find(x=>x.id===sessionId);if(s){s.updatedAt="Just now";s.status="active"}write(d);return m},
async createSession(challengeId?:string){await wait();const d=read();const c=d.challenges.find(x=>x.id===challengeId);const id=`ses-${Date.now()}`;d.sessions.unshift({id,title:c?`Investigate ${c.title}`:"New investigation",challengeId:c?.id??"",updatedAt:"Just now",status:"active",model:"GPT-5.2",agent:"Network analyst",tokens:0});write(d);return id},
async decideApproval(id:string,status:"approved"|"rejected"){await wait();const d=read();const m=d.messages.find(x=>x.approval?.id===id);if(m?.approval)m.approval.status=status;write(d)},
async setTaskStatus(id:string,status:"running"|"paused"|"cancelled"){await wait();const d=read();const t=d.tasks.find(x=>x.id===id);if(t){t.status=status;t.updatedAt="Just now"}write(d)},
async saveModel(value:ModelProfile,key?:string){await wait();const d=read();const i=d.models.findIndex(x=>x.id===value.id);const saved={...value,credentialHint:key?`Key configured ····${key.slice(-4)}`:value.credentialHint};if(saved.isDefault)d.models.forEach(x=>{x.isDefault=false});if(i<0)d.models.push(saved);else d.models[i]=saved;write(d)},
async testModel(_id:string){await wait(500)},
async saveMcp(value:McpServer){await wait();const d=read();const i=d.mcp.findIndex(x=>x.id===value.id);if(i<0)d.mcp.push(value);else d.mcp[i]=value;write(d)},
async discoverMcp(id:string){await wait(500);const d=read();const s=d.mcp.find(x=>x.id===id);if(s){s.status="healthy";s.lastError=undefined}write(d)},
async saveAgent(value:AgentProfile){await wait();const d=read();const i=d.agents.findIndex(x=>x.id===value.id);if(i<0)d.agents.push(value);else d.agents[i]={...value,version:d.agents[i].version+1};write(d)},
async saveSettings(value:Settings){await wait();const d=read();d.settings=value;write(d)},
async retryReport(id:string){await wait(500);const d=read();const r=d.reports.find(x=>x.id===id);if(r){r.status="ready";r.error=undefined;r.updatedAt="Just now";r.content="# Firmware validation notes\n\nGeneration recovered from the last checkpoint. Review cited evidence before publishing.\n\n## Evidence\nEV-203 contains the static comparison routine."}write(d)},
async submitFlag(id:string,flag:string){await wait();const d=read();const c=d.challenges.find(x=>x.id===id);if(!c)throw new Error("Challenge not found. Refresh and retry.");c.attempts++;c.submission=`Submitted ${flag}`;c.status="review";write(d)},reset(){localStorage.removeItem(KEY)}};

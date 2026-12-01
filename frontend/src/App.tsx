import {useEffect,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {WorkbenchShell} from "@/app/WorkbenchShell";
import {ErrorState,Loading,Notice} from "@/components/workbench/Primitives";
import {errorText,workbenchApi} from "@/lib/workbench-api";
import type {Approval,Route} from "@/lib/workbench-types";
import {ChallengesView} from "@/views/workbench/ChallengesView";
import {ConversationsView} from "@/views/workbench/ConversationsView";
import {DashboardView} from "@/views/workbench/DashboardView";
import {EvidenceBrowser} from "@/views/workbench/EvidenceBrowser";
import {ReportsView} from "@/views/workbench/ReportsView";
import {TasksView} from "@/views/workbench/TasksView";
import {AgentsView,McpView,ModelsView,ToolsView} from "@/views/workbench/ConfigurationViews";
import {deleteProfile as deleteAgentProfile, listVersions as listAgentVersions, rollbackProfile as rollbackAgentProfile} from "@/lib/workbench/agents";
import {deleteProfile as deleteMcpServer, listVersions as listMcpVersions, rollbackProfile as rollbackMcpServer} from "@/lib/workbench/mcp";
import {deleteProfile as deleteModelProfile, listVersions as listModelVersions, rollbackProfile as rollbackModelProfile} from "@/lib/workbench/models";
import {SettingsView} from "@/views/workbench/SettingsView";
import type {TaskControlAction} from "@/views/workbench/TasksView";
const routes:Route[]=["overview","conversations","tasks","challenges","reports","evidence","tools","models","mcp","agents","settings"];
function currentRoute():Route{const value=window.location.hash.slice(1).split("/")[0] as Route;return routes.includes(value)?value:"conversations"}
export function App():JSX.Element{
 const[route,setRoute]=useState<Route>(currentRoute);const[sessionId,setSessionId]=useState("");const[evidenceId,setEvidenceId]=useState("");const[reportId,setReportId]=useState("");const[projectId,setProjectId]=useState("");const[actionError,setActionError]=useState("");const[controlError,setControlError]=useState("");const[controlPending,setControlPending]=useState("");const[streamState,setStreamState]=useState("connecting");
 const{data,isLoading,error,refetch}=useQuery({queryKey:["workbench"],queryFn:({signal})=>workbenchApi.load(signal),retry:1});
 const pendingCaseKey=[...new Set(data?.reports.filter(report=>report.status==="queued"||report.status==="running").map(report=>report.caseId)??[])].sort().join("|");
 useEffect(()=>{const listener=()=>setRoute(currentRoute());window.addEventListener("hashchange",listener);return()=>window.removeEventListener("hashchange",listener)},[]);
 useEffect(()=>{const controllers:AbortController[]=[];const globalController=new AbortController();const stopGlobal=workbenchApi.subscribe(()=>void refetch(),setStreamState,globalController.signal);const caseStops=(pendingCaseKey?pendingCaseKey.split("|"):[]).map(caseId=>{const controller=new AbortController();controllers.push(controller);return workbenchApi.subscribe(()=>void refetch(),()=>undefined,controller.signal,{kind:"case",id:caseId})});return()=>{stopGlobal();globalController.abort();caseStops.forEach(stop=>stop());controllers.forEach(controller=>controller.abort())}},[refetch,pendingCaseKey]);
 const navigate=(next:Route)=>{window.location.hash=next;setRoute(next)};const selectSession=(id:string)=>{if(data?.sessions.some(item=>item.id===id)){setSessionId(id);navigate("conversations")}else setActionError("Session history is not available for this backend projection.")};
 const selectEvidence=(id:string)=>{setEvidenceId(id);navigate("evidence")};const selectReport=(id:string)=>{setReportId(id);navigate("reports")};
 const update=async(operation:()=>Promise<unknown>)=>{setActionError("");try{await operation();await refetch()}catch(cause){setActionError(errorText(cause));throw cause}};
 const modelLifecycle={listVersions:listModelVersions,deleteProfile:deleteModelProfile,rollbackProfile:rollbackModelProfile,reload:async()=>{await refetch()}};
 const mcpLifecycle={listVersions:listMcpVersions,deleteProfile:deleteMcpServer,rollbackProfile:rollbackMcpServer,reload:async()=>{await refetch()}};
 const agentLifecycle={listVersions:listAgentVersions,deleteProfile:deleteAgentProfile,rollbackProfile:rollbackAgentProfile,reload:async()=>{await refetch()}};
 const renameSession=async(id:string,title:string,key:string)=>{await workbenchApi.renameSession(id,title,key);await refetch()};
 const decideApproval=async(approval:Approval,decision:"approved"|"rejected")=>{try{await workbenchApi.decideApproval(approval,decision);await refetch()}catch(cause){setActionError(errorText(cause))}};
 if(isLoading||!data)return error?<ErrorState error={error} retry={()=>void refetch()}/>:<Loading/>;
 // The project switcher scopes the projection to one core Project. Sessions and
 // tasks without a projected project stay visible rather than disappearing.
 const activeProject=data.projects.find(project=>project.id===projectId)??data.projects[0];
 const scoped=activeProject?{...data,challenges:data.challenges.filter(c=>c.projectId===activeProject.id),tasks:data.tasks.filter(t=>t.projectId===activeProject.id),sessions:data.sessions.filter(s=>s.projectId===activeProject.id)}:data;
 const newSession=()=>{const blocked=data.capabilities.find(item=>item.key==="session.create");setActionError(blocked?`${blocked.reason} (${blocked.endpoint}). No session was created.`:"Session creation is not served by this backend. No session was created.")};
 let page:JSX.Element;
 switch(route){
  case"overview":page=<DashboardView data={scoped} navigate={navigate} selectSession={selectSession}/>;break;
  case"tasks":page=<TasksView data={scoped} selectSession={selectSession} pending={controlPending} error={controlError} taskControl={async(id:string,action:TaskControlAction)=>{setControlError("");setControlPending(`${id}:${action}`);try{await update(()=>workbenchApi.taskControl(id,action,crypto.randomUUID()))}catch(cause){setControlError(errorText(cause))}finally{setControlPending("")}}}/>;break;
  case"challenges":page=<ChallengesView data={scoped} selectSession={selectSession} newSession={setSessionId} importBundle={workbenchApi.importBundle} getFlagLedger={workbenchApi.getFlagLedger} reload={async()=>{await refetch()}}/>;break;
  case"reports":page=<ReportsView data={scoped} selectedId={reportId} selectReport={setReportId} selectEvidence={selectEvidence} selectSession={selectSession} retryReport={async(id,idempotencyKey)=>update(()=>workbenchApi.retryReport(id,idempotencyKey))} createReport={async(taskId,agentId,title,evidenceIds,idempotencyKey)=>{const task=data.tasks.find(item=>item.id===taskId);if(!task)throw new Error("Task not found in the current backend projection.");const report=await workbenchApi.createReport(task.caseId,taskId,agentId,title,evidenceIds,idempotencyKey);await refetch();return report.id}}/>;break;
  case"evidence":page=<EvidenceBrowser data={scoped} selectedId={evidenceId} selectEvidence={setEvidenceId} selectSession={selectSession}/>;break;
  case"tools":page=<ToolsView data={scoped} listToolDefinitions={workbenchApi.listToolDefinitions}/>;break;
  case"models":page=<ModelsView data={scoped} saveModel={async(model,key,requestKey)=>{const saved=await workbenchApi.saveModel(model,key,requestKey);await refetch();return saved}} testModel={workbenchApi.testModel} lifecycle={modelLifecycle}/>;break;
  case"mcp":page=<McpView data={scoped} saveMcp={async(server,requestKey)=>{const saved=await workbenchApi.saveMcp(server,requestKey);await refetch();return saved}} discoverMcp={workbenchApi.discoverMcp} lifecycle={mcpLifecycle}/>;break;
  case"agents":page=<AgentsView data={scoped} saveAgent={async(agent,requestKey)=>{const saved=await workbenchApi.saveAgent(agent,requestKey);await refetch();return saved}} lifecycle={agentLifecycle}/>;break;
  case"settings":page=<SettingsView data={scoped} settingsError={data.settingsError??""} save={async(values,expectedRevision,idempotencyKey)=>{await update(()=>workbenchApi.saveSettings(values,expectedRevision,idempotencyKey))}} reload={async()=>{await refetch()}}/>;break;
  default:page=<ConversationsView data={scoped} sessionId={sessionId} selectSession={setSessionId} newSession={newSession} navigate={navigate} listTurns={workbenchApi.listSessionTurns} listMessages={workbenchApi.listTurnMessages} sendMessage={workbenchApi.sendMessage} cancelTurn={workbenchApi.cancelTurn} renameSession={renameSession} decideApproval={decideApproval}/>; }
 return <WorkbenchShell route={route} data={scoped} navigate={navigate} newSession={newSession} projects={data.projects} activeProject={activeProject} onSelectProject={setProjectId}>{streamState==="polling"&&<Notice>Live event stream unavailable. Refreshing from the backend every 15 seconds.</Notice>}{actionError&&<Notice tone="error">{actionError}<button className="ml-4 underline" onClick={()=>setActionError("")}>Dismiss</button></Notice>}{page}</WorkbenchShell>
}

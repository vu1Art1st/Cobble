import {ArrowRight,Clock3,Coins,Database,MessageSquare,ShieldAlert,ShieldCheck,Wrench} from "lucide-react";
import type {Route,WorkbenchData} from "@/lib/workbench-types";
import {Badge,Empty,formatTokens,Notice,PageHeader,Status} from "@/components/workbench/Primitives";
export function DashboardView({data,navigate}:{data:WorkbenchData;navigate:(r:Route)=>void;selectSession:(id:string)=>void}){
 const summary=data.dashboard;
 return <div className="page"><PageHeader title="Workbench overview" description="Current backend projections and execution state."/>
 {!summary&&<Notice>The backend did not return a dashboard aggregation for this environment.</Notice>}
 <section className="metric-grid">
 <button className="metric" onClick={()=>navigate("tasks")}><span className="metric-icon blue"><Clock3 size={18}/></span><div><span>Active tasks</span><strong>{summary?.active_task_count??"-"}</strong><small>{summary?.failed_task_count??0} failed</small></div></button>
 <button className="metric" onClick={()=>navigate("conversations")}><span className="metric-icon amber"><ShieldAlert size={18}/></span><div><span>Pending approvals</span><strong>{summary?.pending_approval_count??"-"}</strong><small>Human decision required</small></div></button>
 <button className="metric" onClick={()=>navigate("challenges")}><span className="metric-icon blue"><ShieldCheck size={18}/></span><div><span>Challenges</span><strong>{summary?.challenge_count??"-"}</strong><small>{summary?`${summary.solved_challenge_count} solved ? ${summary.project_count} projects`:"Projection unavailable"}</small></div></button>
 <div className="metric"><span className="metric-icon green"><Coins size={18}/></span><div><span>Token usage</span><strong>{summary?formatTokens(summary.total_tokens):"-"}</strong><small>Authoritative usage projection</small></div></div>
 <div className="metric"><span className="metric-icon violet"><Database size={18}/></span><div><span>Cache read tokens</span><strong>{summary?formatTokens(summary.cache_read_tokens):"-"}</strong><small>Hit rate not provided</small></div></div>
 <button className="metric" onClick={()=>navigate("tools")}><span className="metric-icon green"><Wrench size={18}/></span><div><span>Tool runs</span><strong>{summary?.tool_run_count??"-"}</strong><small>Success rate not projected</small></div></button>
 </section>
 <div className="dashboard-grid"><section className="section-block"><div className="section-heading"><div><h2>Recent tasks</h2><p>Workbench execution projection</p></div><button className="text-button" onClick={()=>navigate("tasks")}>View all<ArrowRight size={14}/></button></div>
 {data.tasks.slice(0,4).map(task=><div className="compact-task" key={task.id}><span className="task-symbol"><MessageSquare size={18}/></span><span className="task-copy"><strong>{task.goal}</strong><small>{task.id}</small></span><span className="task-state"><Status value={task.status}/><small>{task.updatedAt}</small></span></div>)}{data.tasks.length===0&&<Empty title="No tasks" detail="No backend tasks exist in this environment."/>}</section>
 <section className="section-block activity-panel"><div className="section-heading"><div><h2>Recent output</h2><p>Persisted backend resources</p></div></div>{data.reports.slice(0,3).map(report=><button key={report.id} onClick={()=>navigate("reports")}><Database size={16}/><span><strong>{report.title}</strong><small>{report.id} ? {report.status}</small></span></button>)}{data.reports.length===0&&<Empty title="No recent reports" detail="Generated reports will appear here."/>}</section></div></div>}

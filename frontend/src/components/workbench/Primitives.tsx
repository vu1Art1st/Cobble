import type {ReactNode} from "react";
import {AlertCircle,Inbox,LoaderCircle,RotateCcw} from "lucide-react";
import {Button} from "@/components/ui/Button";
import {errorText} from "@/lib/workbench-api";import {cn} from "@/lib/utils";
export function PageHeader({title,description,action}:{title:string;description:string;action?:ReactNode}){return <header className="page-header"><div><h1>{title}</h1><p>{description}</p></div>{action}</header>}
export function Badge({children,tone="neutral"}:{children:ReactNode;tone?:"neutral"|"green"|"amber"|"red"|"blue"}){return <span className={cn("badge",`badge-${tone}`)}>{children}</span>}
export function Status({value}:{value:string}){const tone=["healthy","ready","completed","accepted","available","active","approved"].includes(value)?"green":["failed","offline","rejected","cancelled"].includes(value)?"red":["running","analyzing","review","generating","degraded","pending","queued"].includes(value)?"amber":"neutral";return <Badge tone={tone}><span className="status-dot"/>{value}</Badge>}
export function Loading(){return <div className="state-panel" role="status"><LoaderCircle className="animate-spin"/>Loading workspace…</div>}
export function ErrorState({error,retry}:{error:Error;retry:()=>void}){return <div className="state-panel" role="alert"><AlertCircle/><strong>Workspace unavailable</strong><p>{error.message}</p><code>{errorText(error)}</code><Button onClick={retry}><RotateCcw size={15}/>Retry</Button></div>}
export function Empty({title,detail,action}:{title:string;detail:string;action?:ReactNode}){return <div className="state-panel"><Inbox/><strong>{title}</strong><p>{detail}</p>{action}</div>}
export function Notice({children,tone="info"}:{children:ReactNode;tone?:"info"|"success"|"error"}){return <div className={cn("notice",`notice-${tone}`)} role={tone==="error"?"alert":"status"}>{children}</div>}
export function Field({label,children,hint}:{label:string;children:ReactNode;hint?:string}){return <label className="field"><span>{label}</span>{children}{hint&&<small>{hint}</small>}</label>}
export const formatTokens=(v:number)=>new Intl.NumberFormat("en-US",{notation:v>9999?"compact":"standard",maximumFractionDigits:1}).format(v);
export const shortId=(id:string)=>id.toUpperCase();

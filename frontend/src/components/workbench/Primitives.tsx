import type {ReactNode} from "react";
import {AlertCircle,Inbox,LoaderCircle,RotateCcw} from "lucide-react";
import {Button} from "@/components/ui/Button";
import {errorDetailText,errorText} from "@/lib/workbench-api";
import {enumLabel,formatTokens as formatTokensI18n,t} from "@/i18n";import {cn} from "@/lib/utils";
export function PageHeader({title,description,action}:{title:string;description:string;action?:ReactNode}){return <header className="page-header"><div><h1>{title}</h1><p>{description}</p></div>{action}</header>}
export function Badge({children,tone="neutral"}:{children:ReactNode;tone?:"neutral"|"green"|"amber"|"red"|"blue"}){return <span className={cn("badge",`badge-${tone}`)}>{children}</span>}
export function Status({value}:{value:string}){const tone=["healthy","ready","completed","accepted","available","active","approved","grounded_direct","grounded_literal","verified_replay","done","persisted"].includes(value)?"green":["failed","failing","offline","rejected","cancelled","interrupted","error"].includes(value)?"red":["running","analyzing","review","generating","degraded","pending","queued","planning","dispatching","executing","checkpointing","reporting","waiting_approval","paused"].includes(value)?"amber":"neutral";return <Badge tone={tone}><span className="status-dot"/>{enumLabel(value)}</Badge>}
export function Loading(){return <div className="state-panel" role="status"><LoaderCircle className="animate-spin"/>{t("shell.loadingWorkspace")}</div>}
export function ErrorState({error,retry}:{error:Error;retry:()=>void}){return <div className="state-panel" role="alert"><AlertCircle/><strong>{t("shell.workspaceUnavailable")}</strong><p>{errorText(error)}</p><details className="error-details"><summary>{t("common.details")}</summary><code>{errorDetailText(error)}</code></details><Button onClick={retry}><RotateCcw size={15}/>{t("primitives.retry")}</Button></div>}
export function Empty({title,detail,action}:{title:string;detail:string;action?:ReactNode}){return <div className="state-panel"><Inbox/><strong>{title}</strong><p>{detail}</p>{action}</div>}
export function Notice({children,tone="info"}:{children:ReactNode;tone?:"info"|"success"|"error"}){return <div className={cn("notice",`notice-${tone}`)} role={tone==="error"?"alert":"status"}>{children}</div>}
export function Field({label,children,hint}:{label:string;children:ReactNode;hint?:string}){return <label className="field"><span>{label}</span>{children}{hint&&<small>{hint}</small>}</label>}
export const formatTokens=formatTokensI18n;
export const shortId=(id:string)=>id.toUpperCase();

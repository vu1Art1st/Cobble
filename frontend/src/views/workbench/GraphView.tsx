import {useEffect,useState} from "react";
import {Button} from "@/components/ui/Button";
import {Badge,Empty,Field,Notice,PageHeader,Status} from "@/components/workbench/Primitives";
import {enumLabel,t} from "@/i18n";
import {errorText} from "@/lib/workbench-api";
import {newIdempotencyKey} from "@/lib/workbench/http";
import {addHint,getGraph,type GraphNodeDto,type GraphSnapshotDto} from "@/lib/workbench/graph";
import type {WorkbenchData} from "@/lib/workbench-types";

const KIND_ORDER:GraphNodeDto["kind"][]=["goal","intent","fact","hint","finding"];
const NODE_WIDTH=132;const NODE_HEIGHT=44;const COLUMN_GAP=182;const ROW_GAP=64;const PAD=18;
const nodeKey=(kind:string,id:string)=>`${kind}:${id}`;
const shorten=(value:string,limit:number)=>{const text=(value||"").trim();return text.length>limit?`${text.slice(0,limit)}…`:text;};

/**
 * Phase 5 M1 graph view. The projection is read-only; the only write on this
 * page is the hint append, which core stores without creating any edge.
 */
export function GraphView({data}:{data:WorkbenchData}){
 const[challengeId,setChallengeId]=useState(data.challenges[0]?.id??"");
 const[graph,setGraph]=useState<GraphSnapshotDto|null>(null);const[loading,setLoading]=useState(false);const[loadError,setLoadError]=useState("");
 const[selectedKey,setSelectedKey]=useState("");const[reloadTicket,setReloadTicket]=useState(0);
 const[hintContent,setHintContent]=useState("");const[hintAuthor,setHintAuthor]=useState("operator");
 const[hintBusy,setHintBusy]=useState(false);const[hintError,setHintError]=useState("");const[hintDone,setHintDone]=useState("");const[hintKey,setHintKey]=useState("");
 useEffect(()=>{if(!challengeId&&data.challenges[0])setChallengeId(data.challenges[0].id)},[challengeId,data.challenges]);
 useEffect(()=>{
  if(!challengeId){setGraph(null);setLoadError("");return undefined}
  const controller=new AbortController();setLoading(true);setLoadError("");
  void getGraph(challengeId,undefined,controller.signal).then(value=>{if(!controller.signal.aborted){setGraph(value)}}).catch(cause=>{if(!controller.signal.aborted)setLoadError(errorText(cause))}).finally(()=>{if(!controller.signal.aborted)setLoading(false)});
  return()=>controller.abort();
 },[challengeId,reloadTicket]);
 const selectedChallenge=data.challenges.find(item=>item.id===challengeId);
 const nodes=graph?.nodes??[];
 const columns=KIND_ORDER.map(kind=>({kind,nodes:nodes.filter(node=>node.kind===kind)}));
 const positions=new Map<string,{x:number;y:number}>();
 for(const [columnIndex,column] of columns.entries()){
  column.nodes.forEach((node,rowIndex)=>positions.set(nodeKey(node.kind,node.node_id),{x:PAD+columnIndex*COLUMN_GAP,y:PAD+rowIndex*ROW_GAP}));
 }
 const maxRows=Math.max(1,...columns.map(column=>column.nodes.length));
 const width=PAD*2+KIND_ORDER.length*COLUMN_GAP;
 const height=PAD*2+maxRows*ROW_GAP;
 const selectedNode=nodes.find(node=>nodeKey(node.kind,node.node_id)===selectedKey);
 const anchoredAssets=(graph?.anchors??[]).filter(anchor=>selectedNode&&anchor.node_kind===selectedNode.kind&&anchor.node_id===selectedNode.node_id).map(anchor=>(graph?.assets??[]).find(asset=>asset.id===anchor.asset_id)).filter((asset):asset is NonNullable<typeof asset>=>Boolean(asset));
 const submitHint=async()=>{
  if(!challengeId)return;
  if(!hintContent.trim()){setHintError(t("graph.hint.required"));return}
  setHintError("");setHintDone("");setHintBusy(true);
  const key=hintKey||newIdempotencyKey();setHintKey(key);
  try{await addHint(challengeId,hintContent.trim(),hintAuthor.trim()||"operator",key);setHintContent("");setHintKey("");setHintDone(t("graph.hint.sent"));setReloadTicket(value=>value+1)}
  catch(cause){setHintError(`${t("graph.hint.failed")} ${errorText(cause)}`)}
  finally{setHintBusy(false)}
 };
 return <div className="page"><PageHeader title={t("graph.title")} description={t("graph.description")}/>
 <div className="table-toolbar"><label className="field graph-challenge-select">{t("graph.challenge")}<select aria-label={t("graph.selectChallenge")} value={challengeId} onChange={event=>{setChallengeId(event.target.value);setSelectedKey("");setHintDone("");setHintError("")}}>{data.challenges.map(item=><option key={item.id} value={item.id}>{item.title}</option>)}</select></label>{graph&&<><Badge>{t("graph.nodeCount",{count:graph.nodes.length})}</Badge><Badge>{t("graph.edgeCount",{count:graph.edges.length})}</Badge><Badge>{t("graph.assetCount",{count:graph.assets.length})}</Badge><span className="toolbar-count">{t("common.revision",{revision:graph.revision})}</span></>}</div>
 {data.challenges.length===0?<Empty title={t("graph.noChallenge")} detail={t("graph.noChallengeDetail")}/>:loadError?<Notice tone="error">{t("graph.loadFailed")} {loadError}</Notice>:loading&&!graph?<Notice>{t("graph.loading")}</Notice>:graph&&nodes.length===0?<Empty title={t("graph.empty")} detail={t("graph.emptyDetail")}/>:graph&&<div className="graph-layout">
  <section className="panel graph-canvas"><svg viewBox={`0 0 ${width} ${height}`} className="graph-svg" role="img" aria-label={t("graph.svgAria")} width="100%" height="100%">
   <defs><marker id="graph-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M 0 0 L 10 5 L 0 10 z" className="graph-arrow"/></marker></defs>
   {graph.edges.map(edge=>{const from=positions.get(nodeKey(edge.src_kind,edge.src_id));const to=positions.get(nodeKey(edge.dst_kind,edge.dst_id));if(!from||!to)return null;return <line key={edge.id} className={`graph-edge graph-edge-${edge.rel}`} x1={from.x+NODE_WIDTH/2} y1={from.y+NODE_HEIGHT/2} x2={to.x+NODE_WIDTH/2} y2={to.y+NODE_HEIGHT/2} markerEnd="url(#graph-arrow)"><title>{enumLabel(edge.rel)}</title></line>})}
   {nodes.map(node=>{const position=positions.get(nodeKey(node.kind,node.node_id));if(!position)return null;const key=nodeKey(node.kind,node.node_id);return <g key={key} className={`graph-node graph-node-${node.kind}${selectedKey===key?" selected":""}`} transform={`translate(${position.x},${position.y})`} onClick={()=>setSelectedKey(key)} onKeyDown={event=>{if(event.key==="Enter")setSelectedKey(key)}} tabIndex={0} role="button" aria-label={`${enumLabel(node.kind)} ${node.title||node.node_id}`}><rect width={NODE_WIDTH} height={NODE_HEIGHT} rx={6}/><text x={9} y={16} className="graph-node-kind">{enumLabel(node.kind)}</text><text x={9} y={33} className="graph-node-title">{shorten(node.title||node.content,17)}</text><title>{node.content||node.title}</title></g>})}
  </svg>
  {selectedChallenge&&<p className="muted-copy">{selectedChallenge.title} · {selectedChallenge.id}</p>}
  </section>
  <aside className="panel graph-side">
   <section><h3>{t("graph.inspector.title")}</h3>{selectedNode?<div className="graph-inspector">
    <div className="graph-inspector-row"><span>{t("graph.inspector.kind")}</span><Badge>{enumLabel(selectedNode.kind)}</Badge></div>
    <div className="graph-inspector-row"><span>{t("graph.inspector.nodeId")}</span><code>{selectedNode.node_id}</code></div>
    <div className="graph-inspector-row"><span>{t("graph.inspector.state")}</span><Status value={selectedNode.state}/></div>
    <div className="graph-inspector-row"><span>{t("graph.inspector.source")}</span><span>{selectedNode.source||t("common.notRecorded")}</span></div>
    <div className="graph-inspector-row"><span>{t("graph.inspector.confidence")}</span><span>{selectedNode.confidence.toFixed(2)}</span></div>
    <div className="graph-inspector-content"><span>{t("graph.inspector.content")}</span><p>{selectedNode.content||t("common.notRecorded")}</p></div>
    <h4>{t("graph.inspector.assets")} <Badge>{anchoredAssets.length}</Badge></h4>
    {anchoredAssets.length===0?<p className="muted-copy">{t("graph.inspector.noAssets")}</p>:anchoredAssets.map(asset=><div className="graph-asset" key={asset.id}><strong>{asset.label||asset.identity_key}</strong><small>{t("graph.inspector.assetKind")}：{enumLabel(asset.kind)}</small><small>{t("graph.inspector.identity")}：<code>{asset.identity_key}</code></small></div>)}
   </div>:<p className="muted-copy">{t("graph.inspector.empty")}</p>}</section>
   <section><h3>{t("graph.hint.title")}</h3><p className="muted-copy">{t("graph.hint.description")}</p>
    <Field label={t("graph.hint.content")}><textarea aria-label={t("graph.hint.contentAria")} rows={3} value={hintContent} onChange={event=>{setHintContent(event.target.value);setHintKey("")}} placeholder={t("graph.hint.placeholder")}/></Field>
    <Field label={t("graph.hint.author")}><input value={hintAuthor} onChange={event=>{setHintAuthor(event.target.value);setHintKey("")}}/></Field>
    {hintError&&<Notice tone="error">{hintError}</Notice>}{hintDone&&<Notice tone="success">{hintDone}</Notice>}
    <div className="panel-actions"><Button disabled={hintBusy||!hintContent.trim()} onClick={()=>void submitHint()}>{hintBusy?t("graph.hint.submitting"):t("graph.hint.submit")}</Button></div>
   </section>
  </aside>
 </div>}
 </div>
}

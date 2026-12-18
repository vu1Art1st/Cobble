import { useEffect, useMemo, useState } from "react";
import { Button } from "@/components/ui/Button";
import { ErrorNotice } from "@/components/workbench/ErrorNotice";
import { Badge, Empty, Field, Notice, PageHeader, Status } from "@/components/workbench/Primitives";
import { enumLabel, t } from "@/i18n";
import { newIdempotencyKey } from "@/lib/workbench/http";
import { addHint, getGraph, mergeGraphPage, type GraphNodeDto, type GraphSnapshotDto } from "@/lib/workbench/graph";
import { errorDetails } from "@/lib/workbench/error";
import type { Route, WorkbenchData } from "@/lib/workbench-types";

const KIND_ORDER: GraphNodeDto["kind"][] = ["goal", "intent", "fact", "hint", "finding"];
const RELATIONS = ["spawns", "derived_from", "yields", "proves", "supports", "contradicts", "depends_on"];
const NODE_WIDTH = 132;
const NODE_HEIGHT = 44;
const COLUMN_GAP = 182;
const ROW_GAP = 64;
const PAD = 18;
const PAGE_LIMIT = 200;
const nodeKey = (kind: string, id: string) => `${kind}:${id}`;
const shorten = (value: string, limit: number) => { const text = (value || "").trim(); return text.length > limit ? `${text.slice(0, limit)}…` : text; };

/**
 * Phase 5 M2 graph view. The projection is read-only; the only write on this
 * page is the hint append, which core stores without creating any edge.
 * Pages are appended by opaque cursor; a stale cursor is the backend's answer
 * and forces a clean reload instead of mixing revisions.
 */
export function GraphView({ data, navigate }: { data: WorkbenchData; navigate: (route: Route) => void }) {
  const [challengeId, setChallengeId] = useState(data.challenges[0]?.id ?? "");
  const [graph, setGraph] = useState<GraphSnapshotDto | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [loadError, setLoadError] = useState<unknown>(null);
  const [moreError, setMoreError] = useState<unknown>(null);
  const [cursorNotice, setCursorNotice] = useState("");
  const [selectedKey, setSelectedKey] = useState("");
  const [selectedAssetId, setSelectedAssetId] = useState<number | null>(null);
  const [reloadTicket, setReloadTicket] = useState(0);
  const [hintContent, setHintContent] = useState("");
  const [hintAuthor, setHintAuthor] = useState("operator");
  const [hintBusy, setHintBusy] = useState(false);
  const [hintError, setHintError] = useState<unknown>(null);
  const [hintDone, setHintDone] = useState("");
  const [hintKey, setHintKey] = useState("");
  const [kindFilter, setKindFilter] = useState("all");
  const [relFilter, setRelFilter] = useState("all");
  const [focusOnly, setFocusOnly] = useState(false);

  useEffect(() => { if (!challengeId && data.challenges[0]) setChallengeId(data.challenges[0].id); }, [challengeId, data.challenges]);
  useEffect(() => {
    if (!challengeId) { setGraph(null); setLoadError(null); return undefined; }
    const controller = new AbortController();
    setLoading(true);
    setLoadError(null);
    setMoreError(null);
    void getGraph(challengeId, undefined, controller.signal, { limit: PAGE_LIMIT })
      .then(value => { if (!controller.signal.aborted) setGraph(value); })
      .catch(cause => { if (!controller.signal.aborted) setLoadError(cause); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [challengeId, reloadTicket]);

  const selectedChallenge = data.challenges.find(item => item.id === challengeId);
  const allNodes = graph?.nodes ?? [];
  const allEdges = graph?.edges ?? [];
  const allAssets = graph?.assets ?? [];
  const anchorKeys = graph?.anchors ?? [];
  const kinds = useMemo(() => [...new Set([...KIND_ORDER, ...allNodes.map(node => node.kind)])], [allNodes]);
  const relations = useMemo(() => [...new Set([...RELATIONS, ...allEdges.map(edge => edge.rel)])], [allEdges]);

  const selectedNode = allNodes.find(node => nodeKey(node.kind, node.node_id) === selectedKey);
  const focusedNodeKeys = useMemo(() => {
    if (!focusOnly || !selectedNode) return null;
    const keys = new Set<string>([nodeKey(selectedNode.kind, selectedNode.node_id)]);
    for (const edge of allEdges) {
      const source = nodeKey(edge.src_kind, edge.src_id);
      const target = nodeKey(edge.dst_kind, edge.dst_id);
      if (source === nodeKey(selectedNode.kind, selectedNode.node_id)) keys.add(target);
      if (target === nodeKey(selectedNode.kind, selectedNode.node_id)) keys.add(source);
    }
    return keys;
  }, [focusOnly, selectedNode, allEdges]);

  const nodes = allNodes.filter(node => {
    if (kindFilter !== "all" && node.kind !== kindFilter) return false;
    if (focusedNodeKeys && !focusedNodeKeys.has(nodeKey(node.kind, node.node_id))) return false;
    return true;
  });
  const visibleNodeKeys = new Set(nodes.map(node => nodeKey(node.kind, node.node_id)));
  const edges = allEdges.filter(edge => {
    if (relFilter !== "all" && edge.rel !== relFilter) return false;
    return visibleNodeKeys.has(nodeKey(edge.src_kind, edge.src_id)) && visibleNodeKeys.has(nodeKey(edge.dst_kind, edge.dst_id));
  });
  const columns = KIND_ORDER.map(kind => ({ kind, nodes: nodes.filter(node => node.kind === kind) }))
    .concat(kinds.filter(kind => !KIND_ORDER.includes(kind as GraphNodeDto["kind"])).map(kind => ({ kind: kind as GraphNodeDto["kind"], nodes: nodes.filter(node => node.kind === kind) })));
  const positions = new Map<string, { x: number; y: number }>();
  for (const [columnIndex, column] of columns.entries()) {
    column.nodes.forEach((node, rowIndex) => positions.set(nodeKey(node.kind, node.node_id), { x: PAD + columnIndex * COLUMN_GAP, y: PAD + rowIndex * ROW_GAP }));
  }
  const maxRows = Math.max(1, ...columns.map(column => column.nodes.length));
  const width = PAD * 2 + Math.max(1, columns.length) * COLUMN_GAP;
  const height = PAD * 2 + maxRows * ROW_GAP;
  const anchoredAssets = anchorKeys.filter(anchor => selectedNode && anchor.node_kind === selectedNode.kind && anchor.node_id === selectedNode.node_id)
    .map(anchor => allAssets.find(asset => asset.id === anchor.asset_id))
    .filter((asset): asset is NonNullable<typeof asset> => Boolean(asset));
  const selectedAsset = selectedAssetId === null ? undefined : allAssets.find(asset => asset.id === selectedAssetId);
  const selectedAssetAnchors = selectedAsset ? anchorKeys.filter(anchor => anchor.asset_id === selectedAsset.id) : [];
  const selectedAssetNodes = selectedAssetAnchors.map(anchor => allNodes.find(node => node.kind === anchor.node_kind && node.node_id === anchor.node_id)).filter((node): node is GraphNodeDto => Boolean(node));
  const filterSummary = [kindFilter !== "all" ? enumLabel(kindFilter) : "", relFilter !== "all" ? enumLabel(relFilter) : "", focusOnly ? t("graph.filter.related") : ""].filter(Boolean).join(" · ");

  const reload = () => { setReloadTicket(value => value + 1); };
  const loadMore = async () => {
    if (!graph || !graph.has_more || !graph.next_cursor) return;
    setLoadingMore(true);
    setMoreError(null);
    setCursorNotice("");
    try {
      const page = await getGraph(challengeId, undefined, undefined, { limit: PAGE_LIMIT, cursor: graph.next_cursor });
      setGraph(current => mergeGraphPage(current, page));
    } catch (cause) {
      if (errorDetails(cause).code === "graph.cursor_stale") {
        setCursorNotice(t("graph.cursorStale"));
        reload();
      } else setMoreError(cause);
    } finally { setLoadingMore(false); }
  };
  const submitHint = async () => {
    if (!challengeId) return;
    if (!hintContent.trim()) { setHintError(t("graph.hint.required")); return; }
    setHintError(null); setHintDone(""); setHintBusy(true);
    const key = hintKey || newIdempotencyKey();
    setHintKey(key);
    const selectedBefore = selectedKey;
    try {
      await addHint(challengeId, hintContent.trim(), hintAuthor.trim() || "operator", key);
      setHintContent(""); setHintKey(""); setHintDone(t("graph.hint.sent"));
      // Keep the inspector on the node the operator was reading; only the
      // projection is refreshed from core.
      setSelectedKey(selectedBefore);
      reload();
    } catch (cause) { setHintError(cause); }
    finally { setHintBusy(false); }
  };

  return (
    <div className="page">
      <PageHeader testId="page-graph" title={t("graph.title")} description={t("graph.description")} />
      <div className="table-toolbar">
        <label className="field graph-challenge-select">{t("graph.challenge")}<select data-testid="graph-challenge-select" aria-label={t("graph.selectChallenge")} value={challengeId} onChange={event => { setChallengeId(event.target.value); setSelectedKey(""); setSelectedAssetId(null); setHintDone(""); setHintError(null); setHintKey(""); setKindFilter("all"); setRelFilter("all"); setFocusOnly(false); setCursorNotice(""); }}>{data.challenges.map(item => <option key={item.id} value={item.id}>{item.title}</option>)}</select></label>
        {graph && (
          <>
            <Badge>{t("graph.nodeCount", { count: graph.nodes.length })}</Badge>
            <Badge>{t("graph.edgeCount", { count: graph.edges.length })}</Badge>
            <Badge>{t("graph.assetCount", { count: graph.assets.length })}</Badge>
            <span className="toolbar-count" data-testid="graph-revision">{t("common.revision", { revision: graph.revision })}</span>
            <Button data-testid="graph-reload" size="sm" variant="outline" onClick={reload}>{t("graph.reload")}</Button>
          </>
        )}
      </div>
      {data.challenges.length === 0 ? <Empty title={t("graph.noChallenge")} detail={t("graph.noChallengeDetail")} /> : loadError !== null ? <ErrorNotice error={loadError} retry={reload} /> : loading && !graph ? <Notice>{t("graph.loading")}</Notice> : graph && graph.nodes.length === 0 ? <Empty title={t("graph.empty")} detail={t("graph.emptyDetail")} /> : graph && (
        <>
          {cursorNotice && <Notice testId="graph-cursor-notice">{cursorNotice}</Notice>}
          {graph.has_more && <Notice>{t("graph.partialNote")}</Notice>}
          {moreError !== null && <ErrorNotice error={moreError} retry={() => void loadMore()} />}
          <section className="panel" data-testid="graph-legend">
            <h3>{t("graph.legend")}</h3>
            <div className="graph-legend-row">
              <span>{t("graph.legend.kind")}</span>
              {kinds.map(kind => <Badge key={kind}>{enumLabel(kind)}</Badge>)}
            </div>
            <div className="graph-legend-row">
              <span>{t("graph.legend.rel")}</span>
              {relations.map(rel => <Badge key={rel}>{enumLabel(rel)}</Badge>)}
            </div>
            <div className="table-toolbar">
              <select data-testid="graph-kind-filter" aria-label={t("graph.filter.kind")} value={kindFilter} onChange={event => setKindFilter(event.target.value)}>
                <option value="all">{t("graph.filter.all")}</option>
                {kinds.map(kind => <option key={kind} value={kind}>{enumLabel(kind)}</option>)}
              </select>
              <select data-testid="graph-rel-filter" aria-label={t("graph.filter.rel")} value={relFilter} onChange={event => setRelFilter(event.target.value)}>
                <option value="all">{t("graph.filter.all")}</option>
                {relations.map(rel => <option key={rel} value={rel}>{enumLabel(rel)}</option>)}
              </select>
              <label className="toggle-label"><input data-testid="graph-focus-toggle" type="checkbox" checked={focusOnly} disabled={!selectedNode} onChange={event => setFocusOnly(event.target.checked)} />{t("graph.filter.focus")}</label>
              {(kindFilter !== "all" || relFilter !== "all" || focusOnly) && <Button data-testid="graph-filter-clear" size="sm" variant="ghost" onClick={() => { setKindFilter("all"); setRelFilter("all"); setFocusOnly(false); }}>{t("graph.filter.clear")}</Button>}
              {filterSummary && <span className="toolbar-count" data-testid="graph-filter-summary">{t("graph.filter.active", { summary: filterSummary })}</span>}
            </div>
          </section>
          <div className="graph-layout">
            <section className="panel graph-canvas">
              {nodes.length === 0 ? <Empty title={t("graph.filter.empty")} detail={t("graph.filter.clear")} /> : (
                <svg viewBox={`0 0 ${width} ${height}`} className="graph-svg" role="img" aria-label={t("graph.svgAria")} width="100%" height="100%">
                  <defs><marker id="graph-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M 0 0 L 10 5 L 0 10 z" className="graph-arrow" /></marker></defs>
                  {edges.map(edge => {
                    const from = positions.get(nodeKey(edge.src_kind, edge.src_id));
                    const to = positions.get(nodeKey(edge.dst_kind, edge.dst_id));
                    if (!from || !to) return null;
                    return <line key={edge.id} data-testid={`graph-edge-${edge.id}`} className={`graph-edge graph-edge-${edge.rel}`} x1={from.x + NODE_WIDTH / 2} y1={from.y + NODE_HEIGHT / 2} x2={to.x + NODE_WIDTH / 2} y2={to.y + NODE_HEIGHT / 2} markerEnd="url(#graph-arrow)"><title>{enumLabel(edge.rel)}</title></line>;
                  })}
                  {nodes.map(node => {
                    const position = positions.get(nodeKey(node.kind, node.node_id));
                    if (!position) return null;
                    const key = nodeKey(node.kind, node.node_id);
                    return (
                      <g key={key} data-testid={`graph-node-${node.kind}-${node.node_id}`} className={`graph-node graph-node-${node.kind}${selectedKey === key ? " selected" : ""}`} transform={`translate(${position.x},${position.y})`} onClick={() => { setSelectedKey(key); setSelectedAssetId(null); }} onKeyDown={event => { if (event.key === "Enter") { setSelectedKey(key); setSelectedAssetId(null); } }} tabIndex={0} role="button" aria-label={`${enumLabel(node.kind)} ${node.title || node.node_id}`}>
                        <rect width={NODE_WIDTH} height={NODE_HEIGHT} rx={6} />
                        <text x={9} y={16} className="graph-node-kind">{enumLabel(node.kind)}</text>
                        <text x={9} y={33} className="graph-node-title">{shorten(node.title || node.content, 17)}</text>
                        <title>{node.content || node.title}</title>
                      </g>
                    );
                  })}
                </svg>
              )}
              {selectedChallenge && <p className="muted-copy">{selectedChallenge.title} · {selectedChallenge.id}</p>}
              {graph.has_more && <div className="panel-actions"><Button data-testid="graph-load-more" disabled={loadingMore} onClick={() => void loadMore()}>{loadingMore ? t("graph.loadingMore") : t("graph.loadMore")}</Button></div>}
            </section>
            <aside className="panel graph-side" data-testid="graph-side">
              <section>
                <h3>{t("graph.inspector.title")}</h3>
                {selectedNode ? (
                  <div className="graph-inspector" data-testid="graph-inspector">
                    <div className="graph-inspector-row"><span>{t("graph.inspector.kind")}</span><Badge>{enumLabel(selectedNode.kind)}</Badge></div>
                    <div className="graph-inspector-row"><span>{t("graph.inspector.nodeId")}</span><code data-testid="graph-inspector-node-id">{selectedNode.node_id}</code></div>
                    <div className="graph-inspector-row"><span>{t("graph.inspector.state")}</span><Status value={selectedNode.state} /></div>
                    <div className="graph-inspector-row"><span>{t("graph.inspector.source")}</span><span>{selectedNode.source || t("common.notRecorded")}</span></div>
                    <div className="graph-inspector-row"><span>{t("graph.inspector.confidence")}</span><span>{selectedNode.confidence.toFixed(2)}</span></div>
                    <div className="graph-inspector-content"><span>{t("graph.inspector.content")}</span><p>{selectedNode.content || t("common.notRecorded")}</p></div>
                    {selectedNode.kind === "finding" && (
                      <div className="graph-finding" data-testid="graph-finding-actions">
                        <p className="muted-copy">{t("graph.inspector.findingHint")}</p>
                        <div className="panel-actions">
                          <Button data-testid="graph-open-challenges" size="sm" variant="outline" onClick={() => navigate("challenges")}>{t("graph.inspector.openChallenge")}</Button>
                          <Button data-testid="graph-open-evidence" size="sm" variant="ghost" onClick={() => navigate("evidence")}>{t("graph.inspector.openEvidence")}</Button>
                        </div>
                      </div>
                    )}
                    <h4>{t("graph.inspector.assets")} <Badge>{anchoredAssets.length}</Badge></h4>
                    {anchoredAssets.length === 0 ? <p className="muted-copy">{t("graph.inspector.noAssets")}</p> : anchoredAssets.map(asset => (
                      <button className="graph-asset" key={asset.id} data-testid={`graph-anchored-asset-${asset.id}`} onClick={() => setSelectedAssetId(asset.id)}>
                        <strong>{asset.label || asset.identity_key}</strong>
                        <small>{t("graph.inspector.assetKind")}：{enumLabel(asset.kind)}</small>
                        <small>{t("graph.inspector.identity")}：<code>{asset.identity_key}</code></small>
                      </button>
                    ))}
                  </div>
                ) : <p className="muted-copy">{t("graph.inspector.empty")}</p>}
              </section>
              <section>
                <h3>{t("graph.inspector.assetDetail")}</h3>
                {selectedAsset ? (
                  <div className="graph-inspector" data-testid="graph-asset-detail">
                    <div className="graph-inspector-row"><span>{t("graph.inspector.assetLabel")}</span><span>{selectedAsset.label || t("common.notRecorded")}</span></div>
                    <div className="graph-inspector-row"><span>{t("graph.inspector.assetKind")}</span><Badge>{enumLabel(selectedAsset.kind)}</Badge></div>
                    <div className="graph-inspector-row"><span>{t("graph.inspector.identity")}</span><code>{selectedAsset.identity_key}</code></div>
                    <div className="graph-inspector-content"><span>{t("graph.inspector.payload")}</span><pre>{selectedAsset.payload_json}</pre></div>
                    <h4>{t("graph.inspector.assetAnchors")} <Badge>{selectedAssetNodes.length}</Badge></h4>
                    {selectedAssetNodes.length === 0 ? <p className="muted-copy">{t("common.none")}</p> : selectedAssetNodes.map(node => (
                      <button className="graph-asset" key={`${node.kind}:${node.node_id}`} data-testid={`graph-asset-anchor-${node.kind}-${node.node_id}`} onClick={() => { setSelectedKey(nodeKey(node.kind, node.node_id)); }}>
                        <strong>{node.title || node.node_id}</strong><small>{t("graph.hint.nodeMeta", { kind: enumLabel(node.kind), id: node.node_id })}</small>
                      </button>
                    ))}
                  </div>
                ) : <p className="muted-copy">{t("graph.inspector.empty")}</p>}
                <h4>{t("graph.assetList")} <Badge>{allAssets.length}</Badge></h4>
                {allAssets.length === 0 ? <p className="muted-copy">{t("graph.assetList.empty")}</p> : allAssets.map(asset => (
                  <button className="graph-asset" key={asset.id} data-testid={`graph-asset-${asset.id}`} onClick={() => setSelectedAssetId(asset.id)}>
                    <strong>{asset.label || asset.identity_key}</strong><small>{enumLabel(asset.kind)}</small>
                  </button>
                ))}
              </section>
              <section>
                <h3>{t("graph.hint.title")}</h3>
                <p className="muted-copy">{t("graph.hint.description")}</p>
                <Field label={t("graph.hint.content")}><textarea data-testid="graph-hint-content" aria-label={t("graph.hint.contentAria")} rows={3} value={hintContent} onChange={event => { setHintContent(event.target.value); setHintKey(""); }} placeholder={t("graph.hint.placeholder")} /></Field>
                <Field label={t("graph.hint.author")}><input data-testid="graph-hint-author" value={hintAuthor} onChange={event => { setHintAuthor(event.target.value); setHintKey(""); }} /></Field>
                {hintError !== null && <ErrorNotice error={hintError} />}
                {hintDone && <Notice tone="success">{hintDone}</Notice>}
                <div className="panel-actions">
                  <Button data-testid="graph-hint-submit" disabled={hintBusy || !hintContent.trim()} onClick={() => void submitHint()}>{hintBusy ? t("graph.hint.submitting") : hintKey ? t("graph.hint.retry") : t("graph.hint.submit")}</Button>
                </div>
              </section>
            </aside>
          </div>
        </>
      )}
    </div>
  );
}

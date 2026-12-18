import { getJson, mutateJson, query, WORKBENCH_ENVIRONMENT, WORKBENCH_PATH } from "./http";

/** ADR-0031: the graph projection is read-only from core; hints are the one write. */
export interface GraphNodeDto {
  kind: "goal" | "intent" | "fact" | "hint" | "finding";
  node_id: string;
  challenge_id: string;
  environment: string;
  title: string;
  content: string;
  state: string;
  source: string;
  confidence: number;
  created_at: number;
  updated_at: number;
}
export interface GraphEdgeDto {
  id: number;
  challenge_id: string;
  src_kind: string;
  src_id: string;
  rel: string;
  dst_kind: string;
  dst_id: string;
  created_at: number;
}
export interface GraphAssetDto {
  id: number;
  challenge_id: string;
  kind: string;
  identity_key: string;
  label: string;
  payload_json: string;
  first_seen: number;
  last_seen: number;
}
export interface GraphAnchorDto {
  asset_id: number;
  node_kind: string;
  node_id: string;
  created_at: number;
}
export interface GraphSnapshotDto {
  challenge_id: string;
  environment: string;
  revision: string;
  nodes: GraphNodeDto[];
  edges: GraphEdgeDto[];
  assets: GraphAssetDto[];
  anchors: GraphAnchorDto[];
  next_cursor?: string | null;
  has_more?: boolean;
}
export interface HintDto {
  id: number;
  challenge_id: string;
  content: string;
  author: string;
  created_at: number;
}
export interface GraphPageOptions {
  limit?: number;
  cursor?: string;
}
export const getGraph = (
  challengeId: string,
  environment: string = WORKBENCH_ENVIRONMENT,
  signal?: AbortSignal,
  options: GraphPageOptions = {},
): Promise<GraphSnapshotDto> =>
  getJson<GraphSnapshotDto>(
    `${WORKBENCH_PATH}/graph${query({
      challenge_id: challengeId,
      environment,
      ...(options.limit === undefined ? {} : { limit: options.limit }),
      ...(options.cursor ? { cursor: options.cursor } : {}),
    })}`,
    { signal },
  );

/**
 * Append one cursor page to the snapshot already on screen. Collections are
 * paged independently by core, so identity keys dedupe bounds at page edges.
 * The revision always comes from the latest page: a stale cursor is an error
 * from the backend, not something this helper hides.
 */
export function mergeGraphPage(current: GraphSnapshotDto | null, page: GraphSnapshotDto): GraphSnapshotDto {
  if (!current || current.challenge_id !== page.challenge_id) return page;
  const nodeKeys = new Set(current.nodes.map(node => `${node.kind}:${node.node_id}`));
  const edgeIds = new Set(current.edges.map(edge => edge.id));
  const assetIds = new Set(current.assets.map(asset => asset.id));
  const anchorKeys = new Set(current.anchors.map(anchor => `${anchor.asset_id}:${anchor.node_kind}:${anchor.node_id}`));
  return {
    challenge_id: page.challenge_id,
    environment: page.environment,
    revision: page.revision,
    nodes: [...current.nodes, ...page.nodes.filter(node => !nodeKeys.has(`${node.kind}:${node.node_id}`))],
    edges: [...current.edges, ...page.edges.filter(edge => !edgeIds.has(edge.id))],
    assets: [...current.assets, ...page.assets.filter(asset => !assetIds.has(asset.id))],
    anchors: [
      ...current.anchors,
      ...page.anchors.filter(anchor => !anchorKeys.has(`${anchor.asset_id}:${anchor.node_kind}:${anchor.node_id}`)),
    ],
    next_cursor: page.next_cursor ?? null,
    has_more: page.has_more ?? false,
  };
}
export const addHint = (challengeId: string, content: string, author: string, idempotencyKey?: string): Promise<HintDto> =>
  mutateJson("POST", `${WORKBENCH_PATH}/hints`, { challenge_id: challengeId, content, author }, { idempotencyKey });

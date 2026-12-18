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
}
export interface HintDto {
  id: number;
  challenge_id: string;
  content: string;
  author: string;
  created_at: number;
}
export const getGraph = (challengeId: string, environment: string = WORKBENCH_ENVIRONMENT, signal?: AbortSignal): Promise<GraphSnapshotDto> =>
  getJson<GraphSnapshotDto>(`${WORKBENCH_PATH}/graph${query({ challenge_id: challengeId, environment })}`, { signal });
export const addHint = (challengeId: string, content: string, author: string, idempotencyKey?: string): Promise<HintDto> =>
  mutateJson("POST", `${WORKBENCH_PATH}/hints`, { challenge_id: challengeId, content, author }, { idempotencyKey });

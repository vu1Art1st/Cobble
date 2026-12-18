"""Dual-graph read projection and hint write contracts."""

from pydantic import BaseModel, ConfigDict, Field

from cobble.components.workbench_graph import (
    GraphAnchor,
    GraphAsset,
    GraphEdge,
    GraphNode,
    GraphSnapshot,
    HintRecord,
)


class GraphNodeResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    kind: str
    node_id: str
    challenge_id: str
    environment: str
    title: str
    content: str
    state: str
    source: str
    confidence: float
    created_at: int
    updated_at: int

    @classmethod
    def from_record(cls, record: GraphNode) -> GraphNodeResponse:
        return cls(
            kind=record.kind,
            node_id=record.node_id,
            challenge_id=record.challenge_id,
            environment=record.environment,
            title=record.title,
            content=record.content,
            state=record.state,
            source=record.source,
            confidence=record.confidence,
            created_at=record.created_at,
            updated_at=record.updated_at,
        )


class GraphEdgeResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: int
    challenge_id: str
    src_kind: str
    src_id: str
    rel: str
    dst_kind: str
    dst_id: str
    created_at: int

    @classmethod
    def from_record(cls, record: GraphEdge) -> GraphEdgeResponse:
        return cls(
            id=record.id,
            challenge_id=record.challenge_id,
            src_kind=record.src_kind,
            src_id=record.src_id,
            rel=record.rel,
            dst_kind=record.dst_kind,
            dst_id=record.dst_id,
            created_at=record.created_at,
        )


class GraphAssetResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: int
    challenge_id: str
    kind: str
    identity_key: str
    label: str
    payload_json: str
    first_seen: int
    last_seen: int

    @classmethod
    def from_record(cls, record: GraphAsset) -> GraphAssetResponse:
        return cls(
            id=record.id,
            challenge_id=record.challenge_id,
            kind=record.kind,
            identity_key=record.identity_key,
            label=record.label,
            payload_json=record.payload_json,
            first_seen=record.first_seen,
            last_seen=record.last_seen,
        )


class GraphAnchorResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    asset_id: int
    node_kind: str
    node_id: str
    created_at: int

    @classmethod
    def from_record(cls, record: GraphAnchor) -> GraphAnchorResponse:
        return cls(
            asset_id=record.asset_id,
            node_kind=record.node_kind,
            node_id=record.node_id,
            created_at=record.created_at,
        )


class WorkbenchGraphResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    challenge_id: str
    environment: str
    revision: str
    nodes: list[GraphNodeResponse]
    edges: list[GraphEdgeResponse]
    assets: list[GraphAssetResponse]
    anchors: list[GraphAnchorResponse]
    next_cursor: str | None = None
    has_more: bool = False

    @classmethod
    def from_snapshot(cls, snapshot: GraphSnapshot) -> WorkbenchGraphResponse:
        return cls(
            challenge_id=snapshot.challenge_id,
            environment=snapshot.environment,
            revision=snapshot.revision,
            nodes=[GraphNodeResponse.from_record(item) for item in snapshot.nodes],
            edges=[GraphEdgeResponse.from_record(item) for item in snapshot.edges],
            assets=[GraphAssetResponse.from_record(item) for item in snapshot.assets],
            anchors=[GraphAnchorResponse.from_record(item) for item in snapshot.anchors],
            next_cursor=snapshot.next_cursor,
            has_more=snapshot.has_more,
        )


class HintCreateRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    challenge_id: str = Field(min_length=1, max_length=128)
    content: str = Field(min_length=1, max_length=8000)
    author: str = Field(default="operator", min_length=1, max_length=128)


class HintResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: int
    challenge_id: str
    content: str
    author: str
    created_at: int

    @classmethod
    def from_record(cls, record: HintRecord) -> HintResponse:
        return cls(
            id=record.id,
            challenge_id=record.challenge_id,
            content=record.content,
            author=record.author,
            created_at=record.created_at,
        )

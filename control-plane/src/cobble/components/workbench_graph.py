"""Read-only dual-graph projection and the operator hint write channel.

Cobble core owns the graph facts (ADR-0031). This service copies core's JSON
snapshot verbatim into typed values and forwards exactly one hint append; it
never authors an edge, node or asset itself.
"""

from __future__ import annotations

from dataclasses import dataclass
from typing import cast

from cobble.core.client import CoreProjectChallengeClient
from cobble.errors import ResourceNotFoundError, StorageError


@dataclass(frozen=True, slots=True)
class GraphNode:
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


@dataclass(frozen=True, slots=True)
class GraphEdge:
    id: int
    challenge_id: str
    src_kind: str
    src_id: str
    rel: str
    dst_kind: str
    dst_id: str
    created_at: int


@dataclass(frozen=True, slots=True)
class GraphAsset:
    id: int
    challenge_id: str
    kind: str
    identity_key: str
    label: str
    payload_json: str
    first_seen: int
    last_seen: int


@dataclass(frozen=True, slots=True)
class GraphAnchor:
    asset_id: int
    node_kind: str
    node_id: str
    created_at: int


@dataclass(frozen=True, slots=True)
class GraphSnapshot:
    challenge_id: str
    environment: str
    revision: str
    nodes: tuple[GraphNode, ...]
    edges: tuple[GraphEdge, ...]
    assets: tuple[GraphAsset, ...]
    anchors: tuple[GraphAnchor, ...]
    next_cursor: str | None = None
    has_more: bool = False


@dataclass(frozen=True, slots=True)
class HintRecord:
    id: int
    challenge_id: str
    content: str
    author: str
    created_at: int


class WorkbenchGraphService:
    """Project core's challenge graph and append core-owned hints."""

    def __init__(self, *, core: CoreProjectChallengeClient) -> None:
        self._core = core

    def graph(
        self,
        challenge_id: str,
        *,
        environment: str | None = None,
        limit: int | None = None,
        cursor: str | None = None,
    ) -> GraphSnapshot:
        """Read one challenge's graph from core, optionally checking its environment."""

        snapshot = _snapshot_from_core(
            self._core.graph(challenge_id, limit=limit, cursor=cursor)
        )
        if environment is not None and snapshot.environment != environment:
            raise ResourceNotFoundError(
                code="graph.challenge_not_found",
                message=f"Challenge {challenge_id} is not in the {environment} environment",
            )
        return snapshot

    def add_hint(
        self, challenge_id: str, content: str, author: str = "operator"
    ) -> HintRecord:
        """Append one hint through core; this is the graph API's only write."""

        return _hint_from_core(
            self._core.hint_add(challenge_id=challenge_id, content=content, author=author)
        )


def _node(raw: object) -> GraphNode:
    row = _object(raw, "node")
    return GraphNode(
        kind=_text(row, "kind"),
        node_id=_text(row, "node_id"),
        challenge_id=_text(row, "challenge_id"),
        environment=_text(row, "environment"),
        title=_text(row, "title"),
        content=_text(row, "content"),
        state=_text(row, "state"),
        source=_text(row, "source"),
        confidence=_float(row, "confidence"),
        created_at=_int(row, "created_at"),
        updated_at=_int(row, "updated_at"),
    )


def _edge(raw: object) -> GraphEdge:
    row = _object(raw, "edge")
    return GraphEdge(
        id=_int(row, "id"),
        challenge_id=_text(row, "challenge_id"),
        src_kind=_text(row, "src_kind"),
        src_id=_text(row, "src_id"),
        rel=_text(row, "rel"),
        dst_kind=_text(row, "dst_kind"),
        dst_id=_text(row, "dst_id"),
        created_at=_int(row, "created_at"),
    )


def _asset(raw: object) -> GraphAsset:
    row = _object(raw, "asset")
    return GraphAsset(
        id=_int(row, "id"),
        challenge_id=_text(row, "challenge_id"),
        kind=_text(row, "kind"),
        identity_key=_text(row, "identity_key"),
        label=_text(row, "label"),
        payload_json=_text(row, "payload_json"),
        first_seen=_int(row, "first_seen"),
        last_seen=_int(row, "last_seen"),
    )


def _anchor(raw: object) -> GraphAnchor:
    row = _object(raw, "anchor")
    return GraphAnchor(
        asset_id=_int(row, "asset_id"),
        node_kind=_text(row, "node_kind"),
        node_id=_text(row, "node_id"),
        created_at=_int(row, "created_at"),
    )


def _snapshot_from_core(payload: dict[str, object]) -> GraphSnapshot:
    nodes = payload.get("nodes")
    edges = payload.get("edges")
    assets = payload.get("assets")
    anchors = payload.get("anchors")
    if not all(isinstance(item, list) for item in (nodes, edges, assets, anchors)):
        raise StorageError("Cobble core returned a malformed graph snapshot")
    next_cursor = payload.get("next_cursor")
    if next_cursor is not None and not isinstance(next_cursor, str):
        raise StorageError("Cobble core returned a malformed graph next_cursor")
    has_more = payload.get("has_more", False)
    if not isinstance(has_more, bool):
        raise StorageError("Cobble core returned a malformed graph has_more")
    return GraphSnapshot(
        challenge_id=_text(payload, "challenge_id"),
        environment=_text(payload, "environment"),
        revision=_text(payload, "revision"),
        nodes=tuple(_node(item) for item in cast(list[object], nodes)),
        edges=tuple(_edge(item) for item in cast(list[object], edges)),
        assets=tuple(_asset(item) for item in cast(list[object], assets)),
        anchors=tuple(_anchor(item) for item in cast(list[object], anchors)),
        next_cursor=next_cursor if isinstance(next_cursor, str) and next_cursor else None,
        has_more=has_more,
    )


def _hint_from_core(payload: dict[str, object]) -> HintRecord:
    return HintRecord(
        id=_int(payload, "id"),
        challenge_id=_text(payload, "challenge_id"),
        content=_text(payload, "content"),
        author=_text(payload, "author"),
        created_at=_int(payload, "created_at"),
    )


def _object(value: object, what: str) -> dict[str, object]:
    if not isinstance(value, dict):
        raise StorageError(f"Cobble core returned a malformed graph {what}")
    return cast(dict[str, object], value)


def _text(row: dict[str, object], key: str) -> str:
    value = row.get(key)
    if not isinstance(value, str):
        raise StorageError(f"Cobble core graph payload omitted string field {key!r}")
    return value


def _int(row: dict[str, object], key: str) -> int:
    value = row.get(key)
    if isinstance(value, bool) or not isinstance(value, int):
        raise StorageError(f"Cobble core graph payload omitted integer field {key!r}")
    return value


def _float(row: dict[str, object], key: str) -> float:
    value = row.get(key)
    if isinstance(value, bool) or not isinstance(value, int | float):
        raise StorageError(f"Cobble core graph payload omitted numeric field {key!r}")
    return float(value)

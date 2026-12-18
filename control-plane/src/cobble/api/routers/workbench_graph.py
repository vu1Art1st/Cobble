"""Dual-graph read route and the single hint write route (ADR-0031)."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query, status

from cobble.api.dependencies import get_workbench_graph_service
from cobble.api.schemas.workbench_graph import (
    HintCreateRequest,
    HintResponse,
    WorkbenchGraphResponse,
)
from cobble.components.workbench_graph import WorkbenchGraphService

router = APIRouter(prefix="/api/v1/workbench", tags=["graph"])


@router.get("/graph", response_model=WorkbenchGraphResponse)
def get_graph(
    service: Annotated[WorkbenchGraphService, Depends(get_workbench_graph_service)],
    challenge_id: str = Query(min_length=1, max_length=128),
    environment: str | None = Query(default=None, pattern="^(production|test)$"),
    limit: int | None = Query(default=None, ge=1, le=500),
    cursor: str | None = Query(default=None, min_length=1, max_length=4096),
) -> WorkbenchGraphResponse:
    """Return the read-only challenge graph projection from core."""

    return WorkbenchGraphResponse.from_snapshot(
        service.graph(challenge_id, environment=environment, limit=limit, cursor=cursor)
    )


@router.post(
    "/hints",
    response_model=HintResponse,
    status_code=status.HTTP_201_CREATED,
)
def create_hint(
    request: HintCreateRequest,
    service: Annotated[WorkbenchGraphService, Depends(get_workbench_graph_service)],
) -> HintResponse:
    """Append one operator hint; this route never writes a graph edge."""

    record = service.add_hint(request.challenge_id, request.content, request.author)
    return HintResponse.from_record(record)

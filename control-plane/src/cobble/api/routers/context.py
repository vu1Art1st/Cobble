"""Context planning and deterministic compaction endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_context_compactor, get_context_planner
from cobble.api.schemas.context import (
    ContextCompactionRequest,
    ContextCompactionResponse,
    ContextPlanRequest,
    ContextPlanResponse,
    ContextSummaryListResponse,
    ContextSummaryResponse,
)
from cobble.context.compactor import ContextCompactor
from cobble.context.planner import ContextPlanner

router = APIRouter(prefix="/api/v1/tasks", tags=["context"])


@router.post("/{task_id}/context/plan", response_model=ContextPlanResponse)
def plan_task_context(
    task_id: str,
    request: ContextPlanRequest,
    planner: Annotated[ContextPlanner, Depends(get_context_planner)],
) -> ContextPlanResponse:
    """Build and persist one deterministic Context Plan."""

    return ContextPlanResponse.from_result(
        planner.plan(
            task_id=task_id,
            role=request.role,
            user_request=request.user_request,
            search_query=request.search_query,
        )
    )


@router.post("/{task_id}/context/compact", response_model=ContextCompactionResponse)
def compact_task_context(
    task_id: str,
    request: ContextCompactionRequest,
    compactor: Annotated[ContextCompactor, Depends(get_context_compactor)],
) -> ContextCompactionResponse:
    """Append deterministic summaries when policy thresholds are met."""

    return ContextCompactionResponse.from_result(
        compactor.compact(task_id=task_id, force=request.force)
    )


@router.get(
    "/{task_id}/context/summaries",
    response_model=ContextSummaryListResponse,
)
def list_task_context_summaries(
    task_id: str,
    compactor: Annotated[ContextCompactor, Depends(get_context_compactor)],
    kind: str | None = Query(default=None, pattern=r"^(phase_summary|cold_digest)$"),
    limit: int = Query(default=50, ge=1, le=200),
) -> ContextSummaryListResponse:
    """List deterministic summaries and source lineage."""

    return ContextSummaryListResponse(
        summaries=[
            ContextSummaryResponse.from_record(record)
            for record in compactor.list_summaries(
                task_id=task_id,
                kind=kind,
                limit=limit,
            )
        ]
    )

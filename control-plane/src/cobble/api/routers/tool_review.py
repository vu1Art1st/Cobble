"""Approval and tool run review endpoints."""

from typing import Annotated, Literal

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_agent_orchestrator, get_tool_review
from cobble.api.schemas.tool_review import (
    ApprovalDecisionRequest,
    ApprovalListResponse,
    ApprovalResponse,
    ToolRunListResponse,
    ToolRunResponse,
)
from cobble.components.agent_orchestrator import AgentOrchestrator
from cobble.components.tool_review import ToolReview

router = APIRouter(prefix="/api/v1", tags=["tool-review"])


@router.get("/approvals", response_model=ApprovalListResponse)
def list_approvals(
    review: Annotated[ToolReview, Depends(get_tool_review)],
    case_id: str = Query(min_length=1),
    status: Literal["pending", "approved", "rejected", "expired"] | None = None,
) -> ApprovalListResponse:
    """List approvals inside one case."""

    records = review.list_approvals(case_id=case_id, status=status)
    return ApprovalListResponse(
        approvals=[ApprovalResponse.from_record(record) for record in records]
    )


@router.post(
    "/approvals/{approval_id}/decision",
    response_model=ApprovalResponse,
)
def decide_approval(
    approval_id: str,
    request: ApprovalDecisionRequest,
    review: Annotated[ToolReview, Depends(get_tool_review)],
    orchestrator: Annotated[
        AgentOrchestrator,
        Depends(get_agent_orchestrator),
    ],
) -> ApprovalResponse:
    """Approve or reject a pending tool action."""

    record = review.decide(
        approval_id=approval_id,
        decision=request.decision,
        actor=request.actor,
        reason=request.reason,
        arguments_sha256=request.arguments_sha256,
    )
    orchestrator.resume_for_run(
        run_id=record.run_id,
        decision=record.status,
    )
    return ApprovalResponse.from_record(record)


@router.get("/tool-runs", response_model=ToolRunListResponse)
def list_tool_runs(
    review: Annotated[ToolReview, Depends(get_tool_review)],
    case_id: str = Query(min_length=1),
    limit: int = Query(default=50, ge=1, le=200),
) -> ToolRunListResponse:
    """List recent tool runs inside one case."""

    records = review.list_runs(case_id=case_id, limit=limit)
    return ToolRunListResponse(
        tool_runs=[ToolRunResponse.from_record(record) for record in records]
    )


@router.get("/tool-runs/{run_id}", response_model=ToolRunResponse)
def get_tool_run(
    run_id: str,
    review: Annotated[ToolReview, Depends(get_tool_review)],
) -> ToolRunResponse:
    """Read one tool run."""

    return ToolRunResponse.from_record(review.get_run(run_id))

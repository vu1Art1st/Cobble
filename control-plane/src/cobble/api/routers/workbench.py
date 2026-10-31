"""Stable Workbench BFF routes backed by Cobble domain projections."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_workbench_service
from cobble.api.schemas.workbench import (
    WorkbenchCaseListResponse,
    WorkbenchCaseResponse,
    WorkbenchChallengeListResponse,
    WorkbenchChallengeResponse,
    WorkbenchDashboardResponse,
    WorkbenchSessionListResponse,
    WorkbenchSessionResponse,
    WorkbenchTaskListResponse,
    WorkbenchTaskResponse,
)
from cobble.components.workbench import WorkbenchService

router = APIRouter(prefix="/api/v1/workbench", tags=["workbench"])


@router.get("/dashboard", response_model=WorkbenchDashboardResponse)
def dashboard(
    service: Annotated[WorkbenchService, Depends(get_workbench_service)],
    environment: str = Query(default="production", pattern="^(production|test)$"),
) -> WorkbenchDashboardResponse:
    record = service.dashboard(environment=environment)
    return WorkbenchDashboardResponse.model_validate(record, from_attributes=True)


@router.get("/cases", response_model=WorkbenchCaseListResponse)
def list_cases(
    service: Annotated[WorkbenchService, Depends(get_workbench_service)],
    environment: str = Query(default="production", pattern="^(production|test)$"),
    limit: int = Query(default=50, ge=1, le=200),
    cursor: str | None = Query(default=None, min_length=1, max_length=4096),
) -> WorkbenchCaseListResponse:
    records, next_cursor = service.cases(
        environment=environment,
        limit=limit,
        cursor=cursor,
    )
    return WorkbenchCaseListResponse(
        items=[
            WorkbenchCaseResponse.model_validate(item, from_attributes=True) for item in records
        ],
        next_cursor=next_cursor,
        has_more=next_cursor is not None,
    )


@router.get("/tasks", response_model=WorkbenchTaskListResponse)
def list_tasks(
    service: Annotated[WorkbenchService, Depends(get_workbench_service)],
    environment: str = Query(default="production", pattern="^(production|test)$"),
    status: Annotated[list[str] | None, Query()] = None,
    limit: int = Query(default=50, ge=1, le=200),
    cursor: str | None = Query(default=None, min_length=1, max_length=4096),
) -> WorkbenchTaskListResponse:
    records, next_cursor = service.tasks(
        environment=environment,
        limit=limit,
        cursor=cursor,
        statuses=tuple(status or ()),
    )
    return WorkbenchTaskListResponse(
        items=[
            WorkbenchTaskResponse.model_validate(item, from_attributes=True) for item in records
        ],
        next_cursor=next_cursor,
        has_more=next_cursor is not None,
    )


@router.get("/sessions", response_model=WorkbenchSessionListResponse)
def list_sessions(
    service: Annotated[WorkbenchService, Depends(get_workbench_service)],
    environment: str = Query(default="production", pattern="^(production|test)$"),
    limit: int = Query(default=50, ge=1, le=200),
    cursor: str | None = Query(default=None, min_length=1, max_length=4096),
) -> WorkbenchSessionListResponse:
    records, next_cursor = service.sessions(
        environment=environment,
        limit=limit,
        cursor=cursor,
    )
    return WorkbenchSessionListResponse(
        items=[
            WorkbenchSessionResponse.model_validate(item, from_attributes=True) for item in records
        ],
        next_cursor=next_cursor,
        has_more=next_cursor is not None,
    )


@router.get("/challenges", response_model=WorkbenchChallengeListResponse)
def list_challenges(
    service: Annotated[WorkbenchService, Depends(get_workbench_service)],
    environment: str = Query(default="production", pattern="^(production|test)$"),
    limit: int = Query(default=50, ge=1, le=200),
    cursor: str | None = Query(default=None, min_length=1, max_length=4096),
) -> WorkbenchChallengeListResponse:
    records, next_cursor = service.challenges(
        environment=environment,
        limit=limit,
        cursor=cursor,
    )
    return WorkbenchChallengeListResponse(
        items=[
            WorkbenchChallengeResponse.model_validate(item, from_attributes=True)
            for item in records
        ],
        next_cursor=next_cursor,
        has_more=next_cursor is not None,
    )

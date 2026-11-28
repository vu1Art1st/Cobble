"""Turn history reads over the Agent turns this control plane executed."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import (
    get_task_catalog,
    get_workbench_session_service,
    get_workbench_turn_repository,
)
from cobble.api.schemas.turns import (
    TurnListResponse,
    TurnMessageListResponse,
    TurnMessageResponse,
    TurnResponse,
)
from cobble.components.task_catalog import TaskCatalog
from cobble.components.workbench_sessions import WorkbenchSessionService
from cobble.storage.workbench_turns import WorkbenchTurnRepository

router = APIRouter(prefix="/api/v1", tags=["turns"])


@router.get("/tasks/{task_id}/turns", response_model=TurnListResponse)
def list_task_turns(
    task_id: str,
    catalog: Annotated[TaskCatalog, Depends(get_task_catalog)],
    turns: Annotated[WorkbenchTurnRepository, Depends(get_workbench_turn_repository)],
    limit: int = Query(default=50, ge=1, le=200),
) -> TurnListResponse:
    """List a task's turns, newest first."""

    catalog.get(task_id)
    return TurnListResponse(
        turns=[
            TurnResponse.from_record(record)
            for record in turns.list_for_task(task_id=task_id, limit=limit)
        ]
    )


@router.get("/sessions/{session_id}/turns", response_model=TurnListResponse)
def list_session_turns(
    session_id: str,
    turns: Annotated[WorkbenchTurnRepository, Depends(get_workbench_turn_repository)],
    limit: int = Query(default=100, ge=1, le=200),
) -> TurnListResponse:
    """List one Agent session's turns in order."""

    return TurnListResponse(
        turns=[
            TurnResponse.from_record(record)
            for record in turns.list_for_session(session_id=session_id, limit=limit)
        ]
    )


@router.get("/turns/{turn_id}", response_model=TurnResponse)
def get_turn(
    turn_id: str,
    turns: Annotated[WorkbenchTurnRepository, Depends(get_workbench_turn_repository)],
) -> TurnResponse:
    """Read one turn."""

    return TurnResponse.from_record(turns.get(turn_id))


@router.get("/turns/{turn_id}/messages", response_model=TurnMessageListResponse)
def list_turn_messages(
    turn_id: str,
    turns: Annotated[WorkbenchTurnRepository, Depends(get_workbench_turn_repository)],
    limit: int = Query(default=200, ge=1, le=500),
) -> TurnMessageListResponse:
    """Read a turn's bounded message excerpts in order."""

    return TurnMessageListResponse(
        turn_id=turn_id,
        messages=[
            TurnMessageResponse.from_record(record)
            for record in turns.list_messages(turn_id=turn_id, limit=limit)
        ],
    )


@router.post("/turns/{turn_id}/cancel", response_model=TurnResponse)
def cancel_turn(
    turn_id: str,
    service: Annotated[WorkbenchSessionService, Depends(get_workbench_session_service)],
) -> TurnResponse:
    """Ask a running turn to stop.

    Cancellation is a request, not a verdict: the coordinator that owns the turn
    writes its terminal state. A turn that already has an outcome is returned
    unchanged, because there is nothing left to stop.
    """

    return TurnResponse.from_record(service.request_turn_cancel(turn_id=turn_id))

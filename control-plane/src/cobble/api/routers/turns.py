"""Turn history reads over the Agent turns this control plane executed."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_task_catalog, get_workbench_turn_repository
from cobble.api.schemas.turns import (
    TurnListResponse,
    TurnMessageListResponse,
    TurnMessageResponse,
    TurnResponse,
)
from cobble.components.task_catalog import TaskCatalog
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

"""Prompt-bound Agent turn endpoint."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query, status

from cobble.api.dependencies import (
    get_agent_turn_coordinator,
    get_task_recovery_coordinator,
)
from cobble.api.schemas.agent_turns import (
    AgentTurnRequest,
    AgentTurnResponse,
    TaskCheckpointListResponse,
    TaskCheckpointResponse,
    TaskRecoveryResponse,
    TaskWrapUpRequest,
)
from cobble.components.agent_turn import AgentTurnCoordinator
from cobble.components.task_recovery import TaskRecoveryCoordinator

router = APIRouter(prefix="/api/v1/tasks", tags=["agent"])


@router.post("/{task_id}/turns", response_model=AgentTurnResponse)
def run_agent_turn(
    task_id: str,
    request: AgentTurnRequest,
    coordinator: Annotated[AgentTurnCoordinator, Depends(get_agent_turn_coordinator)],
) -> AgentTurnResponse:
    """Run one Prompt-bound turn inside an existing task."""

    return AgentTurnResponse.from_result(
        coordinator.run(
            task_id=task_id,
            role=request.role,
            user_request=request.user_request,
            search_query=request.search_query,
            session_id=request.session_id,
        )
    )


@router.post(
    "/{task_id}/checkpoints",
    response_model=TaskCheckpointResponse,
    status_code=status.HTTP_201_CREATED,
)
def create_task_checkpoint(
    task_id: str,
    recovery: Annotated[TaskRecoveryCoordinator, Depends(get_task_recovery_coordinator)],
) -> TaskCheckpointResponse:
    """Create one manual task checkpoint."""

    return TaskCheckpointResponse.from_record(recovery.checkpoint(task_id))


@router.get(
    "/{task_id}/checkpoints",
    response_model=TaskCheckpointListResponse,
)
def list_task_checkpoints(
    task_id: str,
    recovery: Annotated[TaskRecoveryCoordinator, Depends(get_task_recovery_coordinator)],
    limit: int = Query(default=50, ge=1, le=200),
) -> TaskCheckpointListResponse:
    """List immutable task checkpoints."""

    return TaskCheckpointListResponse(
        checkpoints=[
            TaskCheckpointResponse.from_record(record)
            for record in recovery.list_checkpoints(task_id=task_id, limit=limit)
        ]
    )


@router.post(
    "/{task_id}/recover",
    response_model=TaskRecoveryResponse,
)
def recover_task(
    task_id: str,
    recovery: Annotated[TaskRecoveryCoordinator, Depends(get_task_recovery_coordinator)],
) -> TaskRecoveryResponse:
    """Move a paused/interrupted task back to planning."""

    task, checkpoint = recovery.recover(task_id)
    return TaskRecoveryResponse.from_result(task, checkpoint)


@router.post(
    "/{task_id}/wrap-up",
    response_model=AgentTurnResponse,
)
def wrap_up_task(
    task_id: str,
    request: TaskWrapUpRequest,
    coordinator: Annotated[AgentTurnCoordinator, Depends(get_agent_turn_coordinator)],
) -> AgentTurnResponse:
    """Run a reporter turn and complete the task."""

    return AgentTurnResponse.from_result(
        coordinator.wrap_up(task_id=task_id, user_request=request.user_request)
    )

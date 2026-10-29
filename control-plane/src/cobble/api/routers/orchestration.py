"""Planner intent-loop endpoint."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_agent_orchestrator
from cobble.api.schemas.orchestration import (
    OrchestrateRequest,
    OrchestrationResponse,
    TaskIntentListResponse,
    TaskIntentResponse,
)
from cobble.components.agent_orchestrator import AgentOrchestrator

router = APIRouter(prefix="/api/v1/tasks", tags=["agent"])


@router.post("/{task_id}/orchestrate", response_model=OrchestrationResponse)
def orchestrate_task(
    task_id: str,
    request: OrchestrateRequest,
    orchestrator: Annotated[AgentOrchestrator, Depends(get_agent_orchestrator)],
) -> OrchestrationResponse:
    """Run planner -> ToolBroker -> worker intents sequentially."""

    return OrchestrationResponse.from_result(
        orchestrator.run(
            task_id=task_id,
            user_request=request.user_request,
            search_query=request.search_query,
            session_id=request.session_id,
            max_intents=request.max_intents,
        )
    )


@router.get(
    "/{task_id}/intents",
    response_model=TaskIntentListResponse,
)
def list_task_intents(
    task_id: str,
    orchestrator: Annotated[AgentOrchestrator, Depends(get_agent_orchestrator)],
    limit: int = Query(default=100, ge=1, le=500),
) -> TaskIntentListResponse:
    """List persisted planner intents."""

    return TaskIntentListResponse(
        intents=[
            TaskIntentResponse.from_record(record)
            for record in orchestrator.list_intents(task_id=task_id, limit=limit)
        ]
    )


@router.post(
    "/{task_id}/intents/{intent_id}/resume",
    response_model=OrchestrationResponse,
)
def resume_task_intent(
    task_id: str,
    intent_id: str,
    orchestrator: Annotated[AgentOrchestrator, Depends(get_agent_orchestrator)],
) -> OrchestrationResponse:
    """Resume one approval-waiting intent and later pending intents."""

    return OrchestrationResponse.from_result(
        orchestrator.resume_intent(task_id=task_id, intent_id=intent_id)
    )

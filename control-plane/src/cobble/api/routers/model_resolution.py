"""Effective model resolution and partial task/session override routes."""

from typing import Annotated, cast

from fastapi import APIRouter, Depends, Query, Response, status

from cobble.api.dependencies import get_model_resolution_service
from cobble.api.schemas.model_resolution import (
    ModelOverrideRequest,
    ModelOverrideResponse,
    ModelResolutionResponse,
)
from cobble.components.model_resolution_service import ModelResolutionService
from cobble.storage.model_overrides import ModelOverrideRecord

router = APIRouter(prefix="/api/v1/workbench", tags=["configuration"])


@router.get("/model-resolution", response_model=ModelResolutionResponse)
def get_model_resolution(
    service: Annotated[ModelResolutionService, Depends(get_model_resolution_service)],
    environment: str | None = Query(default=None, pattern="^(production|test)$"),
    project_id: str | None = Query(default=None, min_length=1, max_length=128),
    task_id: str | None = Query(default=None, min_length=1, max_length=128),
    session_id: str | None = Query(default=None, min_length=1, max_length=128),
    agent_profile_id: str | None = Query(default=None, min_length=1, max_length=128),
) -> ModelResolutionResponse:
    """Resolve session/task override > Agent > project default > global default."""

    outcome = service.resolve(
        environment=environment,
        project_id=project_id,
        task_id=task_id,
        session_id=session_id,
        agent_profile_id=agent_profile_id,
    )
    document = outcome.model.public_document()
    return ModelResolutionResponse(
        environment=outcome.environment,
        project_id=outcome.project_id,
        task_id=outcome.task_id,
        session_id=outcome.session_id,
        agent_profile_id=outcome.agent_profile_id,
        profile_id=str(document["profile_id"]),
        profile_source=str(document["profile_source"]),
        effective=_json_object(document["effective"]),
        source=_string_map(document["source"]),
        mapping=_string_map(document["mapping"]),
        layers=outcome.layers,
    )


@router.put("/tasks/{task_id}/model-override", response_model=ModelOverrideResponse)
def put_task_model_override(
    task_id: str,
    request: ModelOverrideRequest,
    service: Annotated[ModelResolutionService, Depends(get_model_resolution_service)],
) -> ModelOverrideResponse:
    return _override_response(service.set_override("task", task_id, request.overrides()))


@router.delete(
    "/tasks/{task_id}/model-override",
    status_code=status.HTTP_204_NO_CONTENT,
    response_class=Response,
)
def delete_task_model_override(
    task_id: str,
    service: Annotated[ModelResolutionService, Depends(get_model_resolution_service)],
) -> Response:
    service.clear_override("task", task_id)
    return Response(status_code=status.HTTP_204_NO_CONTENT)


@router.put("/sessions/{session_id}/model-override", response_model=ModelOverrideResponse)
def put_session_model_override(
    session_id: str,
    request: ModelOverrideRequest,
    service: Annotated[ModelResolutionService, Depends(get_model_resolution_service)],
) -> ModelOverrideResponse:
    return _override_response(service.set_override("session", session_id, request.overrides()))


@router.delete(
    "/sessions/{session_id}/model-override",
    status_code=status.HTTP_204_NO_CONTENT,
    response_class=Response,
)
def delete_session_model_override(
    session_id: str,
    service: Annotated[ModelResolutionService, Depends(get_model_resolution_service)],
) -> Response:
    service.clear_override("session", session_id)
    return Response(status_code=status.HTTP_204_NO_CONTENT)


def _override_response(record: ModelOverrideRecord) -> ModelOverrideResponse:
    return ModelOverrideResponse(
        scope_type="task" if record.scope_type == "task" else "session",
        scope_id=record.scope_id,
        overrides=record.overrides,
        created_at=record.created_at,
        updated_at=record.updated_at,
    )


def _json_object(value: object) -> dict[str, object]:
    if not isinstance(value, dict):
        raise AssertionError("resolved model document is not an object")
    return {str(key): item for key, item in cast("dict[str, object]", value).items()}


def _string_map(value: object) -> dict[str, str]:
    if not isinstance(value, dict):
        raise AssertionError("resolved model mapping is not an object")
    return {str(key): str(item) for key, item in value.items()}

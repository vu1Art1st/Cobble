"""Phase 5 aliases under /api/v1/models for model health, probe and discovery.

The canonical resource routes remain /api/v1/workbench/model-profiles; these
aliases exist so the configuration reference names in the plan resolve here too.
"""

from dataclasses import dataclass
from typing import Annotated, Literal, cast

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_configuration_service
from cobble.api.schemas.configuration import (
    ConfigurationHealthResponse,
    ConfigurationValidationResponse,
    ModelListResponse,
)
from cobble.components.configuration import ConfigurationService
from cobble.components.probes import ModelProfileProbe, ProbeFailure
from cobble.errors import InvalidRequestError
from cobble.storage.json_values import JsonObject

router = APIRouter(prefix="/api/v1/models", tags=["configuration"])


@dataclass(frozen=True, slots=True)
class _AdHocProfile:
    config: JsonObject
    secrets: JsonObject


@router.get("/discover", response_model=ModelListResponse)
def discover_models(
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
    profile_id: str | None = Query(default=None, min_length=1, max_length=128),
    model_profile_id: str | None = Query(default=None, min_length=1, max_length=128),
    base_url: str | None = Query(default=None, max_length=2048),
    provider: str = Query(default="openai-compatible", min_length=1, max_length=128),
    api_key: str | None = Query(default=None),
) -> ModelListResponse:
    """List provider models for a saved profile or a bounded base_url probe."""

    selected = profile_id or model_profile_id
    if selected:
        return ModelListResponse(items=list(service.list_models(selected)))
    if not base_url:
        raise InvalidRequestError(
            code="model.base_url_required",
            message="Model discovery requires profile_id or base_url",
        )
    record = _AdHocProfile(
        config={"provider": provider, "base_url": base_url, "model": ""},
        secrets={"api_key": api_key} if api_key else {},
    )
    try:
        items = ModelProfileProbe().discover_models(record)
    except ProbeFailure as exc:
        raise exc
    return ModelListResponse(items=list(items))


@router.get("/{profile_id}/models", response_model=ModelListResponse)
def list_profile_models(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ModelListResponse:
    return ModelListResponse(items=list(service.list_models(profile_id)))


@router.get("/{profile_id}/health", response_model=ConfigurationHealthResponse)
def get_model_health(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ConfigurationHealthResponse:
    health = service.health(profile_id)
    return ConfigurationHealthResponse(
        resource_id=profile_id,
        status=cast(
            "Literal['unknown', 'healthy', 'degraded', 'failing']", health.status
        ),
        last_error=health.last_error,
        latency_ms=health.latency_ms,
        checked_at=health.checked_at,
        check_kind=health.check_kind,
        cooldown_until=health.cooldown_until,
    )


@router.post("/{profile_id}/test", response_model=ConfigurationValidationResponse)
def test_model(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ConfigurationValidationResponse:
    validation = service.validate(profile_id, check_kind="test")
    return ConfigurationValidationResponse(
        valid=validation.valid,
        healthy=validation.healthy,
        tools=[cast("dict[str, object]", item) for item in validation.tools],
        errors=[str(item) for item in validation.errors],
        details=dict(validation.details),
    )

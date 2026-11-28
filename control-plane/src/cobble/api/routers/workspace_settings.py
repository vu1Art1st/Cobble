"""Workspace settings routes: read what is enforced, write what is real."""

from typing import Annotated, Literal

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_workspace_settings_service
from cobble.api.schemas.workspace_settings import (
    WorkspaceSettingsResponse,
    WorkspaceSettingsVersionResponse,
    WorkspaceSettingsWriteRequest,
)
from cobble.components.workspace_settings import WorkspaceSettingsService

router = APIRouter(prefix="/api/v1/workbench", tags=["settings"])

Environment = Literal["production", "test"]


@router.get("/settings", response_model=WorkspaceSettingsResponse)
def read_settings(
    service: Annotated[WorkspaceSettingsService, Depends(get_workspace_settings_service)],
    environment: Annotated[Environment, Query()] = "production",
) -> WorkspaceSettingsResponse:
    """Report the enforced values, the read-only ones, and the unsupported ones.

    Fields the backend does not enforce are reported with their reason and the
    interface that owns them instead of being echoed back as if they applied.
    """

    return WorkspaceSettingsResponse.from_view(service.read(environment))


@router.put("/settings", response_model=WorkspaceSettingsResponse)
def write_settings(
    payload: WorkspaceSettingsWriteRequest,
    service: Annotated[WorkspaceSettingsService, Depends(get_workspace_settings_service)],
    environment: Annotated[Environment, Query()] = "production",
) -> WorkspaceSettingsResponse:
    """Write one new settings revision.

    `expected_revision` is the revision the caller last read, so a concurrent
    write is refused instead of silently overwriting it.
    """

    view = service.write(
        environment=environment,
        values=dict(payload.values),
        expected_revision=payload.expected_revision,
    )
    return WorkspaceSettingsResponse.from_view(view)


@router.get("/settings/versions", response_model=list[WorkspaceSettingsVersionResponse])
def list_settings_versions(
    service: Annotated[WorkspaceSettingsService, Depends(get_workspace_settings_service)],
    environment: Annotated[Environment, Query()] = "production",
    limit: Annotated[int, Query(ge=1, le=200)] = 50,
) -> list[WorkspaceSettingsVersionResponse]:
    """Return the revision history, newest first."""

    return [
        WorkspaceSettingsVersionResponse.from_record(record)
        for record in service.versions(environment, limit=limit)
    ]

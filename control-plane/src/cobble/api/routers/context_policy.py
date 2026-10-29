"""Context Policy settings endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends

from cobble.api.dependencies import get_context_policy_catalog
from cobble.api.schemas.context_policy import (
    ContextPolicyResponse,
    ContextPolicyUpdateRequest,
)
from cobble.context import ContextPolicyCatalog

router = APIRouter(prefix="/api/v1/settings", tags=["settings"])


@router.get("/context-policy", response_model=ContextPolicyResponse)
def get_context_policy(
    catalog: Annotated[ContextPolicyCatalog, Depends(get_context_policy_catalog)],
) -> ContextPolicyResponse:
    """Read the active Context Policy revision."""

    return ContextPolicyResponse.from_snapshot(catalog.active())


@router.put("/context-policy", response_model=ContextPolicyResponse)
def update_context_policy(
    request: ContextPolicyUpdateRequest,
    catalog: Annotated[ContextPolicyCatalog, Depends(get_context_policy_catalog)],
) -> ContextPolicyResponse:
    """Append and activate a new Context Policy revision."""

    return ContextPolicyResponse.from_snapshot(
        catalog.update(request.to_values(), created_by=request.actor)
    )

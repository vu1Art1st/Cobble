"""Prompt registry endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends

from cobble.api.dependencies import get_prompt_registry
from cobble.api.schemas.prompts import PromptListResponse, PromptVersionResponse
from cobble.prompts import PromptRegistry
from cobble.prompts.registry import PromptRole

router = APIRouter(prefix="/api/v1", tags=["prompts"])


@router.get("/prompts", response_model=PromptListResponse)
def list_prompts(
    registry: Annotated[PromptRegistry, Depends(get_prompt_registry)],
) -> PromptListResponse:
    """List immutable common and role Prompt versions."""

    prompts: list[PromptVersionResponse] = []
    for record in registry.list_versions():
        prefix_sha256 = (
            None
            if record.role == "common"
            else registry.stable_prefix_sha256(PromptRole(record.role))
        )
        prompts.append(
            PromptVersionResponse.from_record(
                record,
                stable_prefix_sha256=prefix_sha256,
            )
        )
    return PromptListResponse(
        tool_catalog_version=registry.tool_catalog_version,
        prompts=prompts,
    )

"""ToolDefinition catalog reads: native catalog plus discovered MCP tools."""

from typing import Annotated, Literal

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_configuration_service, get_tool_catalog
from cobble.api.schemas.tool_definitions import (
    ToolDefinitionListResponse,
    ToolDefinitionResponse,
)
from cobble.components.configuration import ConfigurationService
from cobble.tools.catalog import ToolCatalog, arguments_model_name

router = APIRouter(prefix="/api/v1", tags=["tools"])


@router.get("/tool-definitions", response_model=ToolDefinitionListResponse)
def list_tool_definitions(
    catalog: Annotated[ToolCatalog, Depends(get_tool_catalog)],
    configuration: Annotated[ConfigurationService, Depends(get_configuration_service)],
    source: Literal["native", "mcp"] | None = Query(default=None),
    server_id: str | None = Query(default=None),
    allowlist_status: Literal["pending", "approved", "rejected"] | None = Query(default=None),
) -> ToolDefinitionListResponse:
    """List native catalog actions and discovered MCP tools.

    Native actions are the ToolBroker's own allowlist and are executable. MCP
    definitions are listed so a reviewer can see what a server offers; discovery
    never grants execution authority. `server_id` and an `allowlist_status` other
    than `approved` can only describe discovered tools, so either one narrows the
    result to MCP definitions.
    """

    definitions: list[ToolDefinitionResponse] = []
    wants_native = (
        source in (None, "native") and server_id is None and allowlist_status in (None, "approved")
    )
    if wants_native:
        definitions.extend(
            ToolDefinitionResponse.from_action(
                definition,
                arguments_model=arguments_model_name(definition.arguments_model),
            )
            for definition in catalog.definitions()
        )
    if source in (None, "mcp"):
        definitions.extend(
            ToolDefinitionResponse.from_mcp_record(record)
            for record in configuration.list_tool_definitions(
                server_id=server_id,
                allowlist_status=allowlist_status,
            )
        )
    return ToolDefinitionListResponse(
        catalog_version=catalog.catalog_version,
        catalog_sha256=catalog.catalog_sha256,
        tool_definitions=definitions,
    )

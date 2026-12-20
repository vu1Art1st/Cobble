"""MCP tool review and execution.

Review is a BFF decision (it owns MCP server configuration); execution is core's
(it owns process spawning and the protocol). The two live together here so the
approval gate and the call it protects cannot drift apart.
"""

import re
from typing import Annotated, NoReturn

from fastapi import APIRouter, Depends, Header, Request, Response, status

from cobble.api.dependencies import get_configuration_service, get_tool_broker
from cobble.api.schemas.mcp_tools import (
    McpToolCallRequest,
    McpToolDecisionRequest,
    McpToolDecisionResponse,
)
from cobble.api.schemas.tool_definitions import ToolDefinitionResponse
from cobble.components.configuration import ConfigurationService
from cobble.errors import CobbleError, ErrorCategory, InvalidRequestError
from cobble.tools.broker import ToolBroker
from cobble.tools.contracts import ToolCallRequest, ToolCallResult, ToolName, ToolRole

router = APIRouter(prefix="/api/v1/workbench", tags=["mcp"])


def _legacy_removed() -> NoReturn:
    raise CobbleError(
        code="legacy.api_removed",
        category=ErrorCategory.invalid_request,
        message="旧 BFF MCP 工具评审/调用接口已移除；请使用 core 的 MCP 与 Agent 工具 API",
        http_status=410,
        hint="Use core /api/v1/agent/mcp/* endpoints.",
    )


_SLUG = re.compile(r"[^a-z0-9_]+")


def tool_action_slug(tool_name: str) -> str:
    """Project an MCP tool name onto the broker's action grammar."""

    slug = _SLUG.sub("_", tool_name.strip().lower()).strip("_")
    if not slug or not slug[0].isalpha():
        slug = f"tool_{slug}" if slug else "tool"
    return slug[:64]


@router.post(
    "/mcp-tools/{definition_id}/decision",
    response_model=McpToolDecisionResponse,
)
def decide_mcp_tool(
    definition_id: str,
    request: McpToolDecisionRequest,
    response: Response,
    configuration: Annotated[ConfigurationService, Depends(get_configuration_service)],
    if_match: Annotated[str | None, Header(alias="If-Match")] = None,
) -> McpToolDecisionResponse:
    _legacy_removed()


@router.get("/mcp-tools/{definition_id}", response_model=McpToolDecisionResponse)
def get_mcp_tool(
    definition_id: str,
    configuration: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> McpToolDecisionResponse:
    """Read one MCP tool definition with the token its decision needs."""

    definition = configuration.get_tool_definition(definition_id)
    return McpToolDecisionResponse(
        definition=ToolDefinitionResponse.from_mcp_record(definition),
        etag=configuration.tool_definition_etag(definition),
        changed=False,
    )


@router.post("/mcp-tool-calls", response_model=ToolCallResult)
async def call_mcp_tool(
    request: McpToolCallRequest,
    http_request: Request,
    broker: Annotated[ToolBroker, Depends(get_tool_broker)],
    idempotency_key: Annotated[str, Header(alias="Idempotency-Key", min_length=1, max_length=256)],
) -> ToolCallResult:
    _legacy_removed()

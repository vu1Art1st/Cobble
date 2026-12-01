"""MCP tool review and execution.

Review is a BFF decision (it owns MCP server configuration); execution is core's
(it owns process spawning and the protocol). The two live together here so the
approval gate and the call it protects cannot drift apart.
"""

import re
from typing import Annotated

from fastapi import APIRouter, Depends, Header, Request, Response, status

from cobble.api.dependencies import get_configuration_service, get_tool_broker
from cobble.api.schemas.mcp_tools import (
    McpToolCallRequest,
    McpToolDecisionRequest,
    McpToolDecisionResponse,
)
from cobble.api.schemas.tool_definitions import ToolDefinitionResponse
from cobble.components.configuration import ConfigurationService
from cobble.errors import InvalidRequestError
from cobble.tools.broker import ToolBroker
from cobble.tools.contracts import ToolCallRequest, ToolCallResult, ToolName, ToolRole

router = APIRouter(prefix="/api/v1/workbench", tags=["mcp"])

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
    """Approve or reject one discovered MCP tool schema.

    `If-Match` carries the token from the definition listing. It pins the decision
    to the schema the reviewer read: a rediscovery that changes it rotates the
    token and refuses a stale approval.
    """

    if if_match is None or not if_match.strip():
        raise InvalidRequestError(
            code="mcp_tool.if_match_required",
            message="If-Match is required to decide an MCP tool",
            hint="Read the definition and send its etag as If-Match",
        )
    definition, changed = configuration.decide_tool_definition(
        definition_id=definition_id,
        decision=request.decision,
        reason=request.reason,
        expected_etag=if_match.strip(),
    )
    etag = configuration.tool_definition_etag(definition)
    response.headers["ETag"] = etag
    if not changed:
        response.status_code = status.HTTP_200_OK
    return McpToolDecisionResponse(
        definition=ToolDefinitionResponse.from_mcp_record(definition),
        etag=etag,
        changed=changed,
    )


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
    """Execute one approved MCP tool through the broker and core's client."""

    del http_request
    contract = ToolCallRequest(
        case_id=request.case_id,
        task_id=request.task_id,
        tool=ToolName.mcp,
        action=tool_action_slug(request.tool_name),
        arguments={
            "definition_id": request.definition_id,
            "tool_name": request.tool_name,
            "arguments": request.arguments,
        },
        requester="local_ui",
        role=ToolRole.operator,
        idempotency_key=idempotency_key,
        timeout_ms=request.timeout_ms,
    )
    return broker.execute(contract)

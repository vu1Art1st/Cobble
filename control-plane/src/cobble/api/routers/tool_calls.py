"""Local UI execution path for registered ToolBroker actions."""

from typing import Annotated

from fastapi import APIRouter, Depends

from cobble.api.dependencies import get_tool_broker
from cobble.api.schemas.tool_calls import ToolCallInvokeRequest
from cobble.tools.broker import ToolBroker
from cobble.tools.contracts import ToolCallResult

router = APIRouter(prefix="/api/v1", tags=["tool-calls"])


@router.post("/tool-calls", response_model=ToolCallResult)
def invoke_tool(
    request: ToolCallInvokeRequest,
    broker: Annotated[ToolBroker, Depends(get_tool_broker)],
) -> ToolCallResult:
    """Execute one registered action through the single broker boundary."""

    return broker.execute(request.to_contract())

"""Read-only offline tool readiness endpoint."""

from typing import Annotated

from fastapi import APIRouter, Depends, Request

from cobble.api.schemas.tool_readiness import ToolReadinessResponse
from cobble.tools.readiness import OfflineToolReadiness

router = APIRouter(prefix="/api/v1/tools", tags=["tools"])


def get_tool_readiness(request: Request) -> OfflineToolReadiness:
    """Return the application offline tool inspector."""

    readiness: OfflineToolReadiness = request.app.state.tool_readiness
    return readiness


@router.get("/readiness", response_model=ToolReadinessResponse)
def get_tools_readiness(
    readiness: Annotated[OfflineToolReadiness, Depends(get_tool_readiness)],
) -> ToolReadinessResponse:
    """Report manifest entrypoint readiness without executing any tool."""

    return ToolReadinessResponse.from_record(readiness.snapshot())

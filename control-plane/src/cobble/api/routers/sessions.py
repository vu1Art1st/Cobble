"""Session detail and the operator-editable title."""

from typing import Annotated

from fastapi import APIRouter, Depends

from cobble.api.dependencies import get_workbench_session_service
from cobble.api.schemas.sessions import SessionDetailResponse, SessionRenameRequest
from cobble.components.workbench_sessions import WorkbenchSessionService

router = APIRouter(prefix="/api/v1", tags=["sessions"])


@router.get("/sessions/{session_id}", response_model=SessionDetailResponse)
def get_session(
    session_id: str,
    service: Annotated[WorkbenchSessionService, Depends(get_workbench_session_service)],
) -> SessionDetailResponse:
    """Read one Session with its turn and usage aggregates."""

    return SessionDetailResponse.from_detail(service.detail(session_id))


@router.patch("/sessions/{session_id}", response_model=SessionDetailResponse)
def rename_session(
    session_id: str,
    request: SessionRenameRequest,
    service: Annotated[WorkbenchSessionService, Depends(get_workbench_session_service)],
) -> SessionDetailResponse:
    """Set the Session title.

    Status and identity stay with the runtime: an operator names a Session, they
    do not declare it completed.
    """

    return SessionDetailResponse.from_detail(
        service.rename(session_id=session_id, title=request.title)
    )

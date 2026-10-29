"""Read-only Frida session and template inspection endpoints."""

import asyncio
from collections.abc import AsyncIterator
from typing import Annotated

from fastapi import APIRouter, Depends, Query
from fastapi.responses import StreamingResponse

from cobble.api.dependencies import (
    get_case_catalog,
    get_frida_session_manager,
    get_frida_templates,
)
from cobble.api.schemas.frida import (
    FridaSessionListResponse,
    FridaSessionResponse,
    FridaTemplateListResponse,
)
from cobble.components.case_catalog import CaseCatalog
from cobble.tools.frida_sessions import FridaSessionManager
from cobble.tools.frida_templates import FridaTemplateRegistry

router = APIRouter(prefix="/api/v1/frida", tags=["frida"])


@router.get("/templates", response_model=FridaTemplateListResponse)
def list_templates(
    templates: Annotated[FridaTemplateRegistry, Depends(get_frida_templates)],
) -> FridaTemplateListResponse:
    """List the checksum-locked template allowlist."""

    return FridaTemplateListResponse(template_ids=list(templates.template_ids))


@router.get("/sessions", response_model=FridaSessionListResponse)
def list_sessions(
    manager: Annotated[FridaSessionManager, Depends(get_frida_session_manager)],
    cases: Annotated[CaseCatalog, Depends(get_case_catalog)],
    case_id: str = Query(min_length=1),
) -> FridaSessionListResponse:
    """List process-local Frida sessions for one case."""

    cases.get(case_id)
    snapshots = manager.list_sessions(case_id=case_id)
    return FridaSessionListResponse(
        sessions=[FridaSessionResponse.from_snapshot(snapshot) for snapshot in snapshots]
    )


@router.get("/sessions/{session_id}", response_model=FridaSessionResponse)
def get_session(
    session_id: str,
    manager: Annotated[FridaSessionManager, Depends(get_frida_session_manager)],
    cases: Annotated[CaseCatalog, Depends(get_case_catalog)],
    case_id: str = Query(min_length=1),
) -> FridaSessionResponse:
    """Read one process-local Frida session inside its case."""

    cases.get(case_id)
    snapshot = manager.get_session(case_id=case_id, session_id=session_id)
    return FridaSessionResponse.from_snapshot(snapshot)


@router.get("/sessions/{session_id}/events")
async def stream_session_events(
    session_id: str,
    manager: Annotated[FridaSessionManager, Depends(get_frida_session_manager)],
    cases: Annotated[CaseCatalog, Depends(get_case_catalog)],
    case_id: str = Query(min_length=1),
    interval_ms: int = Query(default=1000, ge=250, le=10_000),
) -> StreamingResponse:
    """Stream bounded process-local session snapshots until terminal state."""

    cases.get(case_id)

    async def events() -> AsyncIterator[str]:
        while True:
            snapshot = manager.get_session(case_id=case_id, session_id=session_id)
            response = FridaSessionResponse.from_snapshot(snapshot)
            yield f"event: frida.session\ndata: {response.model_dump_json()}\n\n"
            if snapshot.status != "running":
                return
            await asyncio.sleep(interval_ms / 1000)

    return StreamingResponse(
        events(),
        media_type="text/event-stream",
        headers={"Cache-Control": "no-cache"},
    )

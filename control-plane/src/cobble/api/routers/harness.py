"""Managed DSH runtime lifecycle endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_harness_control, get_session_mirror
from cobble.api.schemas.harness import (
    DshMirrorEventListResponse,
    DshMirrorEventResponse,
    DshMirrorResponse,
    DshSessionResponse,
    DshSessionVerificationResponse,
    HarnessStatusResponse,
    HarnessTurnRequest,
    HarnessTurnResponse,
)
from cobble.components.harness_control import HarnessControl
from cobble.harness.session_mirror import SessionMirror

router = APIRouter(prefix="/api/v1/harness", tags=["harness"])


@router.get("/status", response_model=HarnessStatusResponse)
def get_harness_status(
    control: Annotated[HarnessControl, Depends(get_harness_control)],
) -> HarnessStatusResponse:
    """Return managed runtime status without starting it."""

    return HarnessStatusResponse.from_record(control.status())


@router.post("/start", response_model=HarnessStatusResponse)
def start_harness(
    control: Annotated[HarnessControl, Depends(get_harness_control)],
) -> HarnessStatusResponse:
    """Start and initialize the managed runtime."""

    return HarnessStatusResponse.from_record(control.start())


@router.post("/restart", response_model=HarnessStatusResponse)
def restart_harness(
    control: Annotated[HarnessControl, Depends(get_harness_control)],
) -> HarnessStatusResponse:
    """Restart the managed runtime."""

    return HarnessStatusResponse.from_record(control.restart())


@router.post("/cancel", response_model=HarnessStatusResponse)
def cancel_harness(
    control: Annotated[HarnessControl, Depends(get_harness_control)],
) -> HarnessStatusResponse:
    """Close the runtime as the supported cancellation boundary."""

    return HarnessStatusResponse.from_record(control.cancel())


@router.post(
    "/sessions/{session_id}/resume",
    response_model=HarnessStatusResponse,
)
def resume_harness_session(
    session_id: str,
    control: Annotated[HarnessControl, Depends(get_harness_control)],
) -> HarnessStatusResponse:
    """Restore a persisted Session without sending a prompt."""

    return HarnessStatusResponse.from_record(control.resume(session_id))


@router.post(
    "/sessions/{session_id}/mirror",
    response_model=DshMirrorResponse,
)
def mirror_harness_session(
    session_id: str,
    mirror: Annotated[SessionMirror, Depends(get_session_mirror)],
) -> DshMirrorResponse:
    """Mirror one DSH Session into redacted SQLite events."""

    return DshMirrorResponse.from_record(mirror.mirror(session_id))


@router.get(
    "/sessions/{session_id}",
    response_model=DshSessionResponse,
)
def get_harness_session(
    session_id: str,
    mirror: Annotated[SessionMirror, Depends(get_session_mirror)],
) -> DshSessionResponse:
    """Read mirrored Session metadata."""

    return DshSessionResponse.from_record(mirror.get(session_id))


@router.get(
    "/sessions/{session_id}/events",
    response_model=DshMirrorEventListResponse,
)
def list_harness_session_events(
    session_id: str,
    mirror: Annotated[SessionMirror, Depends(get_session_mirror)],
    after_seq: int = Query(default=-1, ge=-1),
    limit: int = Query(default=200, ge=1, le=500),
) -> DshMirrorEventListResponse:
    """List redacted mirrored events."""

    records = mirror.list_events(
        session_id=session_id,
        after_seq=after_seq,
        limit=limit,
    )
    return DshMirrorEventListResponse(
        events=[DshMirrorEventResponse.from_record(record) for record in records]
    )


@router.get(
    "/sessions/{session_id}/verify",
    response_model=DshSessionVerificationResponse,
)
def verify_harness_session(
    session_id: str,
    mirror: Annotated[SessionMirror, Depends(get_session_mirror)],
) -> DshSessionVerificationResponse:
    """Verify one mirrored Session chain after syncing new source events."""

    return DshSessionVerificationResponse.from_record(mirror.verify(session_id))


@router.post("/turns", response_model=HarnessTurnResponse)
def run_harness_turn(
    request: HarnessTurnRequest,
    control: Annotated[HarnessControl, Depends(get_harness_control)],
    mirror: Annotated[SessionMirror, Depends(get_session_mirror)],
) -> HarnessTurnResponse:
    """Run one prompt through the official SDK."""

    result = control.run_diagnostic(request.prompt, session_id=request.session_id)
    mirrored = mirror.mirror_if_present(result.session_id)
    return HarnessTurnResponse.from_result(
        result,
        mirrored_event_count=0 if mirrored is None else mirrored.new_event_count,
    )

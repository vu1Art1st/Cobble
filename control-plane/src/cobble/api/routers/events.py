"""Durable Workbench event replay and SSE streaming."""

import asyncio
from collections.abc import AsyncIterator
from typing import Annotated, Literal

from fastapi import APIRouter, Depends, Header, Query, Request
from fastapi.responses import StreamingResponse
from starlette.concurrency import run_in_threadpool

from cobble.api.dependencies import (
    get_event_settings,
    get_workbench_event_log,
    get_workbench_service,
)
from cobble.api.schemas.events import (
    EventScopeResponse,
    EventSubjectResponse,
    WorkbenchEventResponse,
)
from cobble.components.workbench import WorkbenchService
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.errors import InvalidRequestError
from cobble.settings import EventStreamSettings
from cobble.storage.workbench_events import WorkbenchEventRecord

router = APIRouter(prefix="/api/v1/workbench", tags=["events"])
ScopeName = Literal["global", "project", "case", "session", "task"]


@router.get("/events")
async def stream_events(
    request: Request,
    event_log: Annotated[WorkbenchEventLog, Depends(get_workbench_event_log)],
    workbench: Annotated[WorkbenchService, Depends(get_workbench_service)],
    event_settings: Annotated[EventStreamSettings, Depends(get_event_settings)],
    scope: Annotated[ScopeName, Query()] = "global",
    project_id: str | None = Query(default=None, min_length=1, max_length=128),
    challenge_id: str | None = Query(default=None, min_length=1, max_length=128),
    case_id: str | None = Query(default=None, min_length=1, max_length=128),
    session_id: str | None = Query(default=None, min_length=1, max_length=128),
    task_id: str | None = Query(default=None, min_length=1, max_length=128),
    environment: str = Query(default="production", pattern="^(production|test)$"),
    last_event_id: str | None = Header(default=None, alias="Last-Event-ID"),
) -> StreamingResponse:
    ids = workbench.validate_event_scope(
        scope=scope,
        project_id=project_id,
        challenge_id=challenge_id,
        case_id=case_id,
        session_id=session_id,
        task_id=task_id,
        environment=environment,
    )
    return _streaming_response(
        request=request,
        event_log=event_log,
        event_settings=event_settings,
        scope=scope,
        ids=ids,
        last_event_id=last_event_id,
    )


@router.get("/sessions/{session_id}/events")
async def stream_session_events(
    session_id: str,
    request: Request,
    event_log: Annotated[WorkbenchEventLog, Depends(get_workbench_event_log)],
    workbench: Annotated[WorkbenchService, Depends(get_workbench_service)],
    event_settings: Annotated[EventStreamSettings, Depends(get_event_settings)],
    last_event_id: str | None = Header(default=None, alias="Last-Event-ID"),
) -> StreamingResponse:
    ids = workbench.session_scope(session_id)
    return _streaming_response(
        request=request,
        event_log=event_log,
        event_settings=event_settings,
        scope="session",
        ids=ids,
        last_event_id=last_event_id,
    )


@router.get("/tasks/{task_id}/events")
async def stream_task_events(
    task_id: str,
    request: Request,
    event_log: Annotated[WorkbenchEventLog, Depends(get_workbench_event_log)],
    workbench: Annotated[WorkbenchService, Depends(get_workbench_service)],
    event_settings: Annotated[EventStreamSettings, Depends(get_event_settings)],
    last_event_id: str | None = Header(default=None, alias="Last-Event-ID"),
) -> StreamingResponse:
    ids = workbench.task_scope(task_id)
    return _streaming_response(
        request=request,
        event_log=event_log,
        event_settings=event_settings,
        scope="task",
        ids=ids,
        last_event_id=last_event_id,
    )


def _streaming_response(
    *,
    request: Request,
    event_log: WorkbenchEventLog,
    event_settings: EventStreamSettings,
    scope: str,
    ids: dict[str, str | None],
    last_event_id: str | None,
) -> StreamingResponse:
    epoch = event_log.current_epoch()
    after_seq = _last_sequence(last_event_id, epoch)
    stream = _event_stream(
        request=request,
        event_log=event_log,
        event_settings=event_settings,
        scope=scope,
        ids=ids,
        after_seq=after_seq,
    )
    return StreamingResponse(
        stream,
        media_type="text/event-stream",
        headers={
            "Cache-Control": "no-cache",
            "Connection": "keep-alive",
            "X-Accel-Buffering": "no",
        },
    )


async def _event_stream(
    *,
    request: Request,
    event_log: WorkbenchEventLog,
    event_settings: EventStreamSettings,
    scope: str,
    ids: dict[str, str | None],
    after_seq: int,
) -> AsyncIterator[str]:
    yield f"retry: {event_settings.retry_ms}\n\n"
    current_seq = after_seq
    last_keepalive = asyncio.get_running_loop().time()
    while True:
        if await request.is_disconnected():
            return
        records = await run_in_threadpool(
            event_log.list_after,
            scope_kind=scope,
            after_seq=current_seq,
            limit=500,
            project_id=ids.get("project_id"),
            challenge_id=ids.get("challenge_id"),
            case_id=ids.get("case_id"),
            session_id=ids.get("session_id"),
            task_id=ids.get("task_id"),
        )
        if records:
            for record in records:
                current_seq = record.seq
                yield _format_event(record, scope)
            last_keepalive = asyncio.get_running_loop().time()
            continue
        now = asyncio.get_running_loop().time()
        if now - last_keepalive >= event_settings.keepalive_seconds:
            yield ": keepalive\n\n"
            last_keepalive = now
        await asyncio.sleep(0.25)


def _last_sequence(value: str | None, current_epoch: str) -> int:
    if value is None or not value:
        return 0
    epoch, separator, sequence_text = value.partition(":")
    if not separator or not epoch:
        raise InvalidRequestError(
            code="event.last_event_id_invalid",
            message="Last-Event-ID must use <stream_epoch>:<seq>",
        )
    try:
        sequence = int(sequence_text)
    except ValueError as exc:
        raise InvalidRequestError(
            code="event.last_event_id_invalid",
            message="Last-Event-ID must use <stream_epoch>:<seq>",
        ) from exc
    if sequence < 0:
        raise InvalidRequestError(
            code="event.last_event_id_invalid",
            message="Last-Event-ID sequence must be non-negative",
        )
    if epoch != current_epoch:
        return 0
    return sequence


def _format_event(record: WorkbenchEventRecord, scope: str) -> str:
    payload = WorkbenchEventResponse(
        event_id=f"{record.stream_epoch}:{record.seq}",
        stream_epoch=record.stream_epoch,
        seq=record.seq,
        type=record.event_type,
        occurred_at=record.created_at,
        scope=EventScopeResponse(
            kind=scope,
            project_id=record.project_id,
            challenge_id=record.challenge_id,
            case_id=record.case_id,
            session_id=record.session_id,
            task_id=record.task_id,
        ),
        subject=EventSubjectResponse(type=record.subject_type, id=record.subject_id),
        correlation_id=record.correlation_id,
        data=dict(record.payload),
    )
    return (
        f"id: {record.stream_epoch}:{record.seq}\n"
        f"event: {record.event_type}\n"
        f"data: {payload.model_dump_json()}\n\n"
    )

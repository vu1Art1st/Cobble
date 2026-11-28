"""Task, timeline, and SSE endpoints."""

import asyncio
from collections.abc import AsyncIterator
from typing import Annotated

from fastapi import APIRouter, Depends, Header, Query, Request, status
from fastapi.responses import StreamingResponse
from starlette.concurrency import run_in_threadpool

from cobble.api.dependencies import (
    get_audit_log,
    get_event_settings,
    get_evidence_catalog,
    get_task_catalog,
    get_task_event_log,
    get_task_execution_journal,
)
from cobble.api.schemas.evidence import EvidenceResponse
from cobble.api.schemas.tasks import (
    TaskCreateRequest,
    TaskEventRecordView,
    TaskEventResponse,
    TaskFlagEvidenceRequest,
    TaskResponse,
    TimelineResponse,
)
from cobble.components.audit_log import AuditLog
from cobble.components.evidence_catalog import EvidenceCatalog
from cobble.components.task_catalog import TaskCatalog
from cobble.components.task_events import TaskEventLog
from cobble.components.task_execution import TaskExecutionJournal
from cobble.errors import InvalidRequestError
from cobble.settings import EventStreamSettings

router = APIRouter(prefix="/api/v1", tags=["tasks"])


@router.post(
    "/cases/{case_id}/tasks",
    response_model=TaskResponse,
    status_code=status.HTTP_201_CREATED,
)
def create_task(
    case_id: str,
    request: TaskCreateRequest,
    catalog: Annotated[TaskCatalog, Depends(get_task_catalog)],
) -> TaskResponse:
    """Create a task in a case."""

    return TaskResponse.from_record(catalog.create(case_id=case_id, goal=request.goal))


@router.get("/tasks/{task_id}", response_model=TaskResponse)
def get_task(
    task_id: str,
    catalog: Annotated[TaskCatalog, Depends(get_task_catalog)],
) -> TaskResponse:
    """Read one task."""

    return TaskResponse.from_record(catalog.get(task_id))


@router.post(
    "/tasks/{task_id}/flag-evidence",
    response_model=EvidenceResponse,
    status_code=status.HTTP_201_CREATED,
)
def capture_flag_evidence(
    task_id: str,
    request: TaskFlagEvidenceRequest,
    tasks: Annotated[TaskCatalog, Depends(get_task_catalog)],
    evidence: Annotated[EvidenceCatalog, Depends(get_evidence_catalog)],
    audit: Annotated[AuditLog, Depends(get_audit_log)],
) -> EvidenceResponse:
    """Persist a user-confirmed Flag as an observed, searchable Artifact."""

    task = tasks.get(task_id)
    record = evidence.capture_flag(
        case_id=task.case_id,
        task_id=task.id,
        flag=request.flag,
        note=request.note,
    )
    audit.append(
        case_id=task.case_id,
        kind="flag.evidence_created",
        actor="local_operator",
        payload={
            "task_id": task.id,
            "evidence_id": record.id,
            "artifact_id": record.artifact_id,
        },
    )
    return EvidenceResponse.from_record(record)


def _control_actor() -> str:
    """The single local operator identity used by workbench controls."""

    return "local_operator"


@router.post("/tasks/{task_id}/pause", response_model=TaskResponse)
def pause_task(
    task_id: str,
    journal: Annotated[TaskExecutionJournal, Depends(get_task_execution_journal)],
) -> TaskResponse:
    """Pause a running task. Pausing a paused task changes nothing."""

    return TaskResponse.from_record(journal.pause(task_id, actor=_control_actor()))


@router.post("/tasks/{task_id}/resume", response_model=TaskResponse)
def resume_task(
    task_id: str,
    journal: Annotated[TaskExecutionJournal, Depends(get_task_execution_journal)],
) -> TaskResponse:
    """Resume a paused task into planning."""

    return TaskResponse.from_record(journal.resume(task_id, actor=_control_actor()))


@router.post("/tasks/{task_id}/cancel", response_model=TaskResponse)
def cancel_task(
    task_id: str,
    journal: Annotated[TaskExecutionJournal, Depends(get_task_execution_journal)],
) -> TaskResponse:
    """Cancel a task. Cancelling a cancelled task changes nothing."""

    return TaskResponse.from_record(journal.cancel(task_id, actor=_control_actor()))


@router.post("/tasks/{task_id}/retry", response_model=TaskResponse)
def retry_task(
    task_id: str,
    journal: Annotated[TaskExecutionJournal, Depends(get_task_execution_journal)],
) -> TaskResponse:
    """Restart a failed, cancelled or interrupted task from planning."""

    return TaskResponse.from_record(journal.retry(task_id, actor=_control_actor()))


@router.get("/tasks/{task_id}/timeline", response_model=TimelineResponse)
def get_timeline(
    task_id: str,
    catalog: Annotated[TaskCatalog, Depends(get_task_catalog)],
    after_seq: int = Query(default=0, ge=0),
    limit: int = Query(default=200, ge=1, le=500),
) -> TimelineResponse:
    """Read a task timeline after an optional sequence number."""

    events = catalog.timeline(task_id=task_id, after_seq=after_seq, limit=limit)
    return TimelineResponse(events=[TaskEventResponse.from_record(event) for event in events])


@router.get("/tasks/{task_id}/events")
async def stream_task_events(
    task_id: str,
    request: Request,
    catalog: Annotated[TaskCatalog, Depends(get_task_catalog)],
    event_log: Annotated[TaskEventLog, Depends(get_task_event_log)],
    event_settings: Annotated[EventStreamSettings, Depends(get_event_settings)],
    last_event_id: str | None = Header(default=None, alias="Last-Event-ID"),
) -> StreamingResponse:
    """Stream persisted task events and resume after Last-Event-ID."""

    catalog.get(task_id)
    last_seq = _parse_last_event_id(last_event_id)
    stream = _event_stream(
        request=request,
        task_id=task_id,
        last_seq=last_seq,
        event_log=event_log,
        event_settings=event_settings,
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
    task_id: str,
    last_seq: int,
    event_log: TaskEventLog,
    event_settings: EventStreamSettings,
) -> AsyncIterator[str]:
    yield f"retry: {event_settings.retry_ms}\n\n"
    current_seq = last_seq
    async with event_log.subscribe(task_id) as waiter:
        while True:
            if await request.is_disconnected():
                return
            records = await run_in_threadpool(
                event_log.list_after,
                task_id=task_id,
                after_seq=current_seq,
                limit=200,
            )
            if records:
                for record in records:
                    current_seq = record.seq
                    yield _format_event(record)
                continue
            try:
                await asyncio.wait_for(
                    waiter.wait(),
                    timeout=event_settings.keepalive_seconds,
                )
                waiter.clear()
            except TimeoutError:
                yield ": keepalive\n\n"


def _parse_last_event_id(value: str | None) -> int:
    if value is None or not value:
        return 0
    try:
        sequence = int(value)
    except ValueError as exc:
        raise InvalidRequestError(
            code="event.last_event_id_invalid",
            message="Last-Event-ID must be a non-negative integer",
        ) from exc
    if sequence < 0:
        raise InvalidRequestError(
            code="event.last_event_id_invalid",
            message="Last-Event-ID must be a non-negative integer",
        )
    return sequence


def _format_event(record: TaskEventRecordView) -> str:
    payload = TaskEventResponse.from_record(record)
    return f"id: {record.seq}\nevent: {record.kind}\ndata: {payload.model_dump_json()}\n\n"

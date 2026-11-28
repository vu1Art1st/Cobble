"""Task and timeline HTTP contracts."""

from typing import Protocol

from pydantic import BaseModel, ConfigDict, Field, JsonValue

from cobble.agent.state import can_cancel, can_pause, can_resume, can_retry


class TaskRecordView(Protocol):
    """Fields required to project a task record."""

    @property
    def id(self) -> str: ...

    @property
    def case_id(self) -> str: ...

    @property
    def schema_version(self) -> str: ...

    @property
    def goal(self) -> str: ...

    @property
    def status(self) -> str: ...

    @property
    def created_at(self) -> str: ...

    @property
    def updated_at(self) -> str: ...


class TaskEventRecordView(Protocol):
    """Fields required to project a task event."""

    @property
    def id(self) -> str: ...

    @property
    def case_id(self) -> str: ...

    @property
    def task_id(self) -> str: ...

    @property
    def schema_version(self) -> str: ...

    @property
    def seq(self) -> int: ...

    @property
    def kind(self) -> str: ...

    @property
    def actor(self) -> str: ...

    @property
    def payload(self) -> dict[str, JsonValue]: ...

    @property
    def payload_sha256(self) -> str: ...

    @property
    def created_at(self) -> str: ...


class TaskCreateRequest(BaseModel):
    """Create a task under a case."""

    model_config = ConfigDict(extra="forbid")

    goal: str = Field(min_length=1, max_length=4000)


class TaskFlagEvidenceRequest(BaseModel):
    """Persist a user-confirmed Flag as local evidence."""

    model_config = ConfigDict(extra="forbid")

    flag: str = Field(min_length=1, max_length=512)
    note: str = Field(default="", max_length=4000)


class TaskResponse(BaseModel):
    """Task summary returned to local clients."""

    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    schema_version: str
    goal: str
    status: str
    created_at: str
    updated_at: str
    # Operator controls this task state currently permits.
    can_pause: bool
    can_resume: bool
    can_cancel: bool
    can_retry: bool

    @classmethod
    def from_record(cls, record: TaskRecordView) -> TaskResponse:
        """Project a persisted task into the wire contract."""

        return cls(
            id=record.id,
            case_id=record.case_id,
            schema_version=record.schema_version,
            goal=record.goal,
            status=record.status,
            created_at=record.created_at,
            updated_at=record.updated_at,
            can_pause=can_pause(record.status),
            can_resume=can_resume(record.status),
            can_cancel=can_cancel(record.status),
            can_retry=can_retry(record.status),
        )


class TaskEventResponse(BaseModel):
    """One persisted task event."""

    model_config = ConfigDict(extra="forbid")

    event_id: str
    case_id: str
    task_id: str
    schema_version: str
    seq: int
    kind: str
    actor: str
    payload: dict[str, JsonValue]
    payload_sha256: str
    created_at: str

    @classmethod
    def from_record(cls, record: TaskEventRecordView) -> TaskEventResponse:
        """Project a stored event into timeline and SSE contracts."""

        return cls(
            event_id=record.id,
            case_id=record.case_id,
            task_id=record.task_id,
            schema_version=record.schema_version,
            seq=record.seq,
            kind=record.kind,
            actor=record.actor,
            payload=record.payload,
            payload_sha256=record.payload_sha256,
            created_at=record.created_at,
        )


class TimelineResponse(BaseModel):
    """Ordered task timeline."""

    model_config = ConfigDict(extra="forbid")

    events: list[TaskEventResponse]

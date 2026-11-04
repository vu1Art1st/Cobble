"""Workbench SSE contracts."""

from pydantic import BaseModel, ConfigDict


class EventScopeResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    kind: str
    project_id: str | None = None
    challenge_id: str | None = None
    case_id: str | None = None
    session_id: str | None = None
    task_id: str | None = None


class EventSubjectResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    type: str
    id: str


class WorkbenchEventResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    event_id: str
    stream_epoch: str
    seq: int
    type: str
    occurred_at: str
    scope: EventScopeResponse
    subject: EventSubjectResponse
    correlation_id: str
    data: dict[str, object]

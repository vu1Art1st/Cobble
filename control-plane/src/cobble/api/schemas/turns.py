"""Workbench Turn history contracts."""

from typing import Protocol

from pydantic import BaseModel, ConfigDict, JsonValue

from cobble.storage.json_values import JsonObject


class TurnRecordView(Protocol):
    """Fields required to project a turn record."""

    @property
    def id(self) -> str: ...

    @property
    def case_id(self) -> str: ...

    @property
    def task_id(self) -> str: ...

    @property
    def session_id(self) -> str: ...

    @property
    def turn_no(self) -> int: ...

    @property
    def role(self) -> str: ...

    @property
    def input_summary(self) -> str: ...

    @property
    def status(self) -> str: ...

    @property
    def finish_reason(self) -> str | None: ...

    @property
    def usage(self) -> JsonObject: ...

    @property
    def error(self) -> JsonObject: ...

    @property
    def llm_call_id(self) -> str | None: ...

    @property
    def tool_run_ids(self) -> tuple[str, ...]: ...

    @property
    def created_at(self) -> str: ...

    @property
    def updated_at(self) -> str: ...

    @property
    def finished_at(self) -> str | None: ...

    @property
    def cancel_requested_at(self) -> str | None: ...


class TurnMessageRecordView(Protocol):
    """Fields required to project one stored message excerpt."""

    @property
    def id(self) -> str: ...

    @property
    def turn_id(self) -> str: ...

    @property
    def seq(self) -> int: ...

    @property
    def role(self) -> str: ...

    @property
    def content(self) -> str: ...

    @property
    def truncated(self) -> bool: ...

    @property
    def created_at(self) -> str: ...


class TurnResponse(BaseModel):
    """One Agent turn, projected for the product surface."""

    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    task_id: str
    session_id: str
    turn_no: int
    role: str
    input_summary: str
    status: str
    finish_reason: str | None
    usage: JsonObject
    llm_call_id: str | None
    tool_run_ids: list[str]
    error: JsonObject
    created_at: str
    updated_at: str
    finished_at: str | None
    cancel_requested_at: str | None

    @classmethod
    def from_record(cls, record: TurnRecordView) -> TurnResponse:
        """Project a stored turn into the wire contract."""

        return cls(
            id=record.id,
            case_id=record.case_id,
            task_id=record.task_id,
            session_id=record.session_id,
            turn_no=record.turn_no,
            role=record.role,
            input_summary=record.input_summary,
            status=record.status,
            finish_reason=record.finish_reason,
            usage=record.usage,
            llm_call_id=record.llm_call_id,
            tool_run_ids=list(record.tool_run_ids),
            error=record.error,
            created_at=record.created_at,
            updated_at=record.updated_at,
            finished_at=record.finished_at,
            cancel_requested_at=record.cancel_requested_at,
        )


class TurnListResponse(BaseModel):
    """Turns returned for one task."""

    model_config = ConfigDict(extra="forbid")

    turns: list[TurnResponse]


class TurnMessageResponse(BaseModel):
    """One bounded message excerpt inside a turn."""

    model_config = ConfigDict(extra="forbid")

    id: str
    turn_id: str
    seq: int
    role: str
    content: str
    truncated: bool
    created_at: str

    @classmethod
    def from_record(cls, record: TurnMessageRecordView) -> TurnMessageResponse:
        """Project a stored excerpt into the wire contract."""

        return cls(
            id=record.id,
            turn_id=record.turn_id,
            seq=record.seq,
            role=record.role,
            content=record.content,
            truncated=record.truncated,
            created_at=record.created_at,
        )


class TurnMessageListResponse(BaseModel):
    """Messages returned for one turn."""

    model_config = ConfigDict(extra="forbid")

    turn_id: str
    messages: list[TurnMessageResponse]


__all__ = [
    "JsonValue",
    "TurnListResponse",
    "TurnMessageListResponse",
    "TurnMessageRecordView",
    "TurnMessageResponse",
    "TurnRecordView",
    "TurnResponse",
]

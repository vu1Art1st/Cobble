"""Approval and tool run review contracts."""

from typing import Literal, Protocol

from pydantic import BaseModel, ConfigDict, Field, JsonValue


class ApprovalRecordView(Protocol):
    """Fields required to project an approval."""

    @property
    def id(self) -> str: ...

    @property
    def case_id(self) -> str: ...

    @property
    def run_id(self) -> str: ...

    @property
    def schema_version(self) -> str: ...

    @property
    def tool(self) -> str: ...

    @property
    def action(self) -> str: ...

    @property
    def risk(self) -> str: ...

    @property
    def requester(self) -> str: ...

    @property
    def role(self) -> str: ...

    @property
    def arguments_summary(self) -> str: ...

    @property
    def arguments_sha256(self) -> str: ...

    @property
    def status(self) -> str: ...

    @property
    def reason(self) -> str: ...

    @property
    def decided_by(self) -> str | None: ...

    @property
    def created_at(self) -> str: ...

    @property
    def decided_at(self) -> str | None: ...

    @property
    def consumed_at(self) -> str | None: ...


class ApprovalResponse(BaseModel):
    """One approval record."""

    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    run_id: str
    schema_version: str
    tool: str
    action: str
    risk: str
    requester: str
    role: str
    arguments_summary: str
    arguments_sha256: str
    status: str
    reason: str
    decided_by: str | None
    created_at: str
    decided_at: str | None
    consumed_at: str | None

    @classmethod
    def from_record(cls, record: ApprovalRecordView) -> "ApprovalResponse":
        """Project an approval into the REST contract."""

        return cls(
            id=record.id,
            case_id=record.case_id,
            run_id=record.run_id,
            schema_version=record.schema_version,
            tool=record.tool,
            action=record.action,
            risk=record.risk,
            requester=record.requester,
            role=record.role,
            arguments_summary=record.arguments_summary,
            arguments_sha256=record.arguments_sha256,
            status=record.status,
            reason=record.reason,
            decided_by=record.decided_by,
            created_at=record.created_at,
            decided_at=record.decided_at,
            consumed_at=record.consumed_at,
        )


class ApprovalListResponse(BaseModel):
    """Approvals returned for one case."""

    model_config = ConfigDict(extra="forbid")

    approvals: list[ApprovalResponse]


class ApprovalDecisionRequest(BaseModel):
    """Approve or reject one pending action."""

    model_config = ConfigDict(extra="forbid")

    decision: Literal["approved", "rejected"]
    actor: str = Field(min_length=1, max_length=128)
    reason: str = Field(min_length=1, max_length=4000)
    # Required: the digest of the arguments the reviewer actually saw.
    arguments_sha256: str = Field(min_length=64, max_length=64, pattern="^[0-9a-f]{64}$")


class ToolRunRecordView(Protocol):
    """Fields required to project one tool run."""

    @property
    def id(self) -> str: ...

    @property
    def case_id(self) -> str: ...

    @property
    def task_id(self) -> str | None: ...

    @property
    def schema_version(self) -> str: ...

    @property
    def tool(self) -> str: ...

    @property
    def action(self) -> str: ...

    @property
    def risk(self) -> str: ...

    @property
    def status(self) -> str: ...

    @property
    def requester(self) -> str: ...

    @property
    def role(self) -> str: ...

    @property
    def idempotency_key(self) -> str: ...

    @property
    def request(self) -> dict[str, JsonValue]: ...

    @property
    def request_sha256(self) -> str: ...

    @property
    def result(self) -> dict[str, JsonValue] | None: ...

    @property
    def error(self) -> dict[str, JsonValue] | None: ...

    @property
    def created_at(self) -> str: ...

    @property
    def started_at(self) -> str | None: ...

    @property
    def finished_at(self) -> str | None: ...

    @property
    def elapsed_ms(self) -> int | None: ...


class ToolRunResponse(BaseModel):
    """Safe tool run projection without raw Artifact bytes."""

    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    task_id: str | None
    schema_version: str
    tool: str
    action: str
    risk: str
    status: str
    requester: str
    role: str
    idempotency_key: str
    request: dict[str, JsonValue]
    request_sha256: str
    result: dict[str, JsonValue] | None
    error: dict[str, JsonValue] | None
    created_at: str
    started_at: str | None
    finished_at: str | None
    elapsed_ms: int | None

    @classmethod
    def from_record(cls, record: ToolRunRecordView) -> "ToolRunResponse":
        """Project a tool run into the REST contract."""

        return cls(
            id=record.id,
            case_id=record.case_id,
            task_id=record.task_id,
            schema_version=record.schema_version,
            tool=record.tool,
            action=record.action,
            risk=record.risk,
            status=record.status,
            requester=record.requester,
            role=record.role,
            idempotency_key=record.idempotency_key,
            request=record.request,
            request_sha256=record.request_sha256,
            result=record.result,
            error=record.error,
            created_at=record.created_at,
            started_at=record.started_at,
            finished_at=record.finished_at,
            elapsed_ms=record.elapsed_ms,
        )


class ToolRunListResponse(BaseModel):
    """Recent tool runs for one case."""

    model_config = ConfigDict(extra="forbid")

    tool_runs: list[ToolRunResponse]

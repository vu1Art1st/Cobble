"""Audit verification and export contracts."""

from typing import Protocol

from pydantic import BaseModel, ConfigDict


class AuditVerificationView(Protocol):
    """Fields required to project a verification result."""

    @property
    def ok(self) -> bool: ...

    @property
    def event_count(self) -> int: ...

    @property
    def last_seq(self) -> int: ...

    @property
    def last_hash(self) -> str | None: ...

    @property
    def first_bad_seq(self) -> int | None: ...

    @property
    def reason(self) -> str | None: ...


class AuditVerificationResponse(BaseModel):
    """One case audit-chain verification result."""

    model_config = ConfigDict(extra="forbid")

    ok: bool
    event_count: int
    last_seq: int
    last_hash: str | None
    first_bad_seq: int | None
    reason: str | None

    @classmethod
    def from_record(
        cls,
        record: AuditVerificationView,
    ) -> "AuditVerificationResponse":
        """Project a verification result."""

        return cls(
            ok=record.ok,
            event_count=record.event_count,
            last_seq=record.last_seq,
            last_hash=record.last_hash,
            first_bad_seq=record.first_bad_seq,
            reason=record.reason,
        )


class AuditExportView(Protocol):
    """Fields required to project an export result."""

    @property
    def relative_path(self) -> str: ...

    @property
    def manifest_sha256(self) -> str: ...

    @property
    def event_count(self) -> int: ...

    @property
    def last_seq(self) -> int: ...

    @property
    def last_hash(self) -> str | None: ...

    @property
    def verification(self) -> AuditVerificationView: ...


class AuditExportResponse(BaseModel):
    """Relative path and hashes for one local audit export."""

    model_config = ConfigDict(extra="forbid")

    relative_path: str
    manifest_sha256: str
    event_count: int
    last_seq: int
    last_hash: str | None
    verification: AuditVerificationResponse

    @classmethod
    def from_record(cls, record: AuditExportView) -> "AuditExportResponse":
        """Project an export result."""

        return cls(
            relative_path=record.relative_path,
            manifest_sha256=record.manifest_sha256,
            event_count=record.event_count,
            last_seq=record.last_seq,
            last_hash=record.last_hash,
            verification=AuditVerificationResponse.from_record(record.verification),
        )


class GlobalAuditEventResponse(BaseModel):
    """One event from the chain for acts that belong to no case."""

    model_config = ConfigDict(extra="forbid")

    id: str
    seq: int
    kind: str
    actor: str
    payload: dict[str, object]
    event_hash: str
    created_at: str

    @classmethod
    def from_record(cls, record: object) -> "GlobalAuditEventResponse":
        return cls(
            id=str(getattr(record, "id")),
            seq=int(getattr(record, "seq")),
            kind=str(getattr(record, "kind")),
            actor=str(getattr(record, "actor")),
            payload=dict(getattr(record, "payload")),
            event_hash=str(getattr(record, "event_hash")),
            created_at=str(getattr(record, "created_at")),
        )


class GlobalAuditResponse(BaseModel):
    """The global chain plus its verification result."""

    model_config = ConfigDict(extra="forbid")

    events: list[GlobalAuditEventResponse]
    verification: AuditVerificationResponse

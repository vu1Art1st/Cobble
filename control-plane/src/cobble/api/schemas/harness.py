"""Managed DSH runtime HTTP contracts."""

from typing import Protocol

from pydantic import BaseModel, ConfigDict, Field, JsonValue

from cobble.harness.dsh_runtime import DshTurnResult


class HarnessStatusView(Protocol):
    """Fields required to project runtime status."""

    @property
    def enabled(self) -> bool: ...

    @property
    def mode(self) -> str: ...

    @property
    def running(self) -> bool: ...

    @property
    def profile(self) -> str: ...

    @property
    def provider(self) -> str: ...

    @property
    def model(self) -> str: ...

    @property
    def sdk_version(self) -> str: ...

    @property
    def runtime_version(self) -> str: ...

    @property
    def last_session_id(self) -> str | None: ...


class HarnessStatusResponse(BaseModel):
    """Safe managed runtime status."""

    model_config = ConfigDict(extra="forbid")

    enabled: bool
    mode: str
    running: bool
    profile: str
    provider: str
    model: str
    sdk_version: str
    runtime_version: str
    last_session_id: str | None

    @classmethod
    def from_record(cls, record: HarnessStatusView) -> "HarnessStatusResponse":
        """Project runtime status without launch paths or environment."""

        return cls(
            enabled=record.enabled,
            mode=record.mode,
            running=record.running,
            profile=record.profile,
            provider=record.provider,
            model=record.model,
            sdk_version=record.sdk_version,
            runtime_version=record.runtime_version,
            last_session_id=record.last_session_id,
        )


class HarnessTurnRequest(BaseModel):
    """Run one text turn through the managed runtime."""

    model_config = ConfigDict(extra="forbid")

    prompt: str = Field(min_length=1, max_length=32_000)
    session_id: str | None = Field(
        default=None,
        pattern=r"^session-[A-Za-z0-9-]{1,120}$",
    )


class HarnessTurnResponse(BaseModel):
    """Bounded result projection for one managed turn."""

    model_config = ConfigDict(extra="forbid")

    session_id: str
    final_response: str
    finish_reason: str | None
    event_count: int = Field(ge=0)
    notification_count: int = Field(ge=0)
    mirrored_event_count: int = Field(ge=0)

    @classmethod
    def from_result(
        cls,
        result: DshTurnResult,
        *,
        mirrored_event_count: int = 0,
    ) -> "HarnessTurnResponse":
        """Project SDK output without raw Session events."""

        return cls(
            session_id=result.session_id,
            final_response=result.final_response,
            finish_reason=result.finish_reason,
            event_count=len(result.events),
            notification_count=result.notification_count,
            mirrored_event_count=mirrored_event_count,
        )


class DshSessionView(Protocol):
    """Fields required to project mirrored Session metadata."""

    @property
    def id(self) -> str: ...

    @property
    def schema_version(self) -> str: ...

    @property
    def format_version(self) -> int: ...

    @property
    def source_size_bytes(self) -> int: ...

    @property
    def source_sha256(self) -> str: ...

    @property
    def status(self) -> str: ...

    @property
    def created_at(self) -> str: ...

    @property
    def updated_at(self) -> str: ...

    @property
    def last_seq(self) -> int: ...

    @property
    def last_event_hash(self) -> str: ...


class DshSessionResponse(BaseModel):
    """Redacted mirrored Session metadata."""

    model_config = ConfigDict(extra="forbid")

    id: str
    schema_version: str
    format_version: int
    source_size_bytes: int
    source_sha256: str
    status: str
    created_at: str
    updated_at: str
    last_seq: int
    last_event_hash: str

    @classmethod
    def from_record(cls, record: DshSessionView) -> "DshSessionResponse":
        """Project Session metadata without the source path."""

        return cls(
            id=record.id,
            schema_version=record.schema_version,
            format_version=record.format_version,
            source_size_bytes=record.source_size_bytes,
            source_sha256=record.source_sha256,
            status=record.status,
            created_at=record.created_at,
            updated_at=record.updated_at,
            last_seq=record.last_seq,
            last_event_hash=record.last_event_hash,
        )


class DshMirrorResultView(Protocol):
    """Fields required to project a mirror result."""

    @property
    def session_id(self) -> str: ...

    @property
    def new_event_count(self) -> int: ...

    @property
    def last_seq(self) -> int: ...

    @property
    def last_event_hash(self) -> str: ...

    @property
    def status(self) -> str: ...


class DshMirrorResponse(BaseModel):
    """Outcome of one incremental Session mirror."""

    model_config = ConfigDict(extra="forbid")

    session_id: str
    new_event_count: int = Field(ge=0)
    last_seq: int
    last_event_hash: str
    status: str

    @classmethod
    def from_record(cls, record: DshMirrorResultView) -> "DshMirrorResponse":
        """Project a mirror result without source paths."""

        return cls(
            session_id=record.session_id,
            new_event_count=record.new_event_count,
            last_seq=record.last_seq,
            last_event_hash=record.last_event_hash,
            status=record.status,
        )


class DshMirrorEventView(Protocol):
    """Fields required to project one redacted mirror event."""

    @property
    def id(self) -> str: ...

    @property
    def session_id(self) -> str: ...

    @property
    def schema_version(self) -> str: ...

    @property
    def seq(self) -> int: ...

    @property
    def event_type(self) -> str: ...

    @property
    def event_time_ms(self) -> int: ...

    @property
    def payload_sha256(self) -> str: ...

    @property
    def meta(self) -> dict[str, JsonValue]: ...

    @property
    def prev_hash(self) -> str | None: ...

    @property
    def event_hash(self) -> str: ...

    @property
    def mirrored_at(self) -> str: ...


class DshMirrorEventResponse(BaseModel):
    """One redacted Session mirror event."""

    model_config = ConfigDict(extra="forbid")

    id: str
    session_id: str
    schema_version: str
    seq: int
    event_type: str
    event_time_ms: int
    payload_sha256: str
    meta: dict[str, JsonValue]
    prev_hash: str | None
    event_hash: str
    mirrored_at: str

    @classmethod
    def from_record(cls, record: DshMirrorEventView) -> "DshMirrorEventResponse":
        """Project one redacted event."""

        return cls(
            id=record.id,
            session_id=record.session_id,
            schema_version=record.schema_version,
            seq=record.seq,
            event_type=record.event_type,
            event_time_ms=record.event_time_ms,
            payload_sha256=record.payload_sha256,
            meta=record.meta,
            prev_hash=record.prev_hash,
            event_hash=record.event_hash,
            mirrored_at=record.mirrored_at,
        )


class DshMirrorEventListResponse(BaseModel):
    """Redacted Session event page."""

    model_config = ConfigDict(extra="forbid")

    events: list[DshMirrorEventResponse]


class DshSessionVerificationView(Protocol):
    """Fields required to project Session mirror verification."""

    @property
    def ok(self) -> bool: ...

    @property
    def event_count(self) -> int: ...

    @property
    def last_seq(self) -> int: ...

    @property
    def last_event_hash(self) -> str: ...

    @property
    def first_bad_seq(self) -> int | None: ...

    @property
    def reason(self) -> str | None: ...


class DshSessionVerificationResponse(BaseModel):
    """One Session mirror chain verification result."""

    model_config = ConfigDict(extra="forbid")

    ok: bool
    event_count: int
    last_seq: int
    last_event_hash: str
    first_bad_seq: int | None
    reason: str | None

    @classmethod
    def from_record(
        cls,
        record: DshSessionVerificationView,
    ) -> "DshSessionVerificationResponse":
        """Project verification without source content."""

        return cls(
            ok=record.ok,
            event_count=record.event_count,
            last_seq=record.last_seq,
            last_event_hash=record.last_event_hash,
            first_bad_seq=record.first_bad_seq,
            reason=record.reason,
        )

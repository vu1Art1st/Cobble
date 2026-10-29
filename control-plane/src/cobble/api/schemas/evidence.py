"""Evidence HTTP contracts."""

from typing import Protocol

from pydantic import BaseModel, ConfigDict


class EvidenceRecordView(Protocol):
    """Fields required to project an evidence reference."""

    @property
    def id(self) -> str: ...

    @property
    def case_id(self) -> str: ...

    @property
    def artifact_id(self) -> str: ...

    @property
    def chunk_id(self) -> str | None: ...

    @property
    def schema_version(self) -> str: ...

    @property
    def confidence(self) -> str: ...

    @property
    def locator(self) -> str: ...

    @property
    def note(self) -> str: ...

    @property
    def created_at(self) -> str: ...


class EvidenceResponse(BaseModel):
    """One explicit evidence reference."""

    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    artifact_id: str
    chunk_id: str | None
    schema_version: str
    confidence: str
    locator: str
    note: str
    created_at: str

    @classmethod
    def from_record(cls, record: EvidenceRecordView) -> "EvidenceResponse":
        """Project a stored evidence reference into the wire contract."""

        return cls(
            id=record.id,
            case_id=record.case_id,
            artifact_id=record.artifact_id,
            chunk_id=record.chunk_id,
            schema_version=record.schema_version,
            confidence=record.confidence,
            locator=record.locator,
            note=record.note,
            created_at=record.created_at,
        )


class EvidenceListResponse(BaseModel):
    """Case-scoped evidence references."""

    model_config = ConfigDict(extra="forbid")

    evidence: list[EvidenceResponse]


class EvidenceSearchResultResponse(BaseModel):
    """One bounded FTS result with a safe artifact locator."""

    model_config = ConfigDict(extra="forbid")

    chunk_id: str
    evidence_id: str | None
    artifact_id: str
    locator: str
    snippet: str
    truncated: bool
    rank: float


class EvidenceSearchResponse(BaseModel):
    """Case-scoped FTS results."""

    model_config = ConfigDict(extra="forbid")

    query: str
    results: list[EvidenceSearchResultResponse]

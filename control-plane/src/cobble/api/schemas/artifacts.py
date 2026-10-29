"""Artifact HTTP contracts."""

from typing import Protocol

from pydantic import BaseModel, ConfigDict


class ArtifactRecordView(Protocol):
    """Fields required to project one Artifact."""

    @property
    def id(self) -> str: ...

    @property
    def case_id(self) -> str: ...

    @property
    def schema_version(self) -> str: ...

    @property
    def sha256(self) -> str: ...

    @property
    def mime_type(self) -> str: ...

    @property
    def size_bytes(self) -> int: ...

    @property
    def source_kind(self) -> str: ...

    @property
    def created_at(self) -> str: ...


class ArtifactResponse(BaseModel):
    """Safe Artifact metadata without an absolute storage path."""

    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    schema_version: str
    sha256: str
    mime_type: str
    size_bytes: int
    source_kind: str
    created_at: str

    @classmethod
    def from_record(cls, record: ArtifactRecordView) -> "ArtifactResponse":
        """Project an Artifact record into the public contract."""

        return cls(
            id=record.id,
            case_id=record.case_id,
            schema_version=record.schema_version,
            sha256=record.sha256,
            mime_type=record.mime_type,
            size_bytes=record.size_bytes,
            source_kind=record.source_kind,
            created_at=record.created_at,
        )


class ArtifactListResponse(BaseModel):
    """Artifacts returned inside one case."""

    model_config = ConfigDict(extra="forbid")

    artifacts: list[ArtifactResponse]

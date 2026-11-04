"""Case HTTP contracts."""

from typing import Literal, Protocol

from pydantic import BaseModel, ConfigDict, Field


class CaseRecordView(Protocol):
    """Fields required to project a case record."""

    @property
    def id(self) -> str: ...

    @property
    def schema_version(self) -> str: ...

    @property
    def name(self) -> str: ...

    @property
    def scope(self) -> str: ...

    @property
    def status(self) -> str: ...

    @property
    def project_id(self) -> str: ...

    @property
    def challenge_id(self) -> str: ...

    @property
    def environment(self) -> str: ...

    @property
    def created_at(self) -> str: ...

    @property
    def updated_at(self) -> str: ...


class CaseCreateRequest(BaseModel):
    """Create a locally authorized case."""

    model_config = ConfigDict(extra="forbid")

    name: str = Field(min_length=1, max_length=120)
    scope: str = Field(min_length=1, max_length=4000)
    environment: Literal["production", "test"] = "production"
    project_id: str | None = Field(default=None, min_length=1, max_length=128)
    challenge_id: str | None = Field(default=None, min_length=1, max_length=128)


class CaseResponse(BaseModel):
    """Case summary returned to local clients."""

    model_config = ConfigDict(extra="forbid")

    id: str
    schema_version: str
    name: str
    scope: str
    status: str
    project_id: str
    challenge_id: str
    environment: str
    created_at: str
    updated_at: str

    @classmethod
    def from_record(cls, record: CaseRecordView) -> "CaseResponse":
        """Project a persisted case into the wire contract."""

        return cls(
            id=record.id,
            schema_version=record.schema_version,
            name=record.name,
            scope=record.scope,
            status=record.status,
            project_id=record.project_id,
            challenge_id=record.challenge_id,
            environment=record.environment,
            created_at=record.created_at,
            updated_at=record.updated_at,
        )


class CaseListResponse(BaseModel):
    """Recent cases."""

    model_config = ConfigDict(extra="forbid")

    cases: list[CaseResponse]

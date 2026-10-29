"""Prompt registry HTTP contracts."""

from typing import Protocol

from pydantic import BaseModel, ConfigDict


class PromptVersionView(Protocol):
    """Fields required to project a registered Prompt version."""

    @property
    def id(self) -> str: ...

    @property
    def schema_version(self) -> str: ...

    @property
    def template_id(self) -> str: ...

    @property
    def role(self) -> str: ...

    @property
    def version(self) -> str: ...

    @property
    def template_sha256(self) -> str: ...

    @property
    def status(self) -> str: ...

    @property
    def created_at(self) -> str: ...


class PromptVersionResponse(BaseModel):
    """Immutable Prompt version metadata without template bodies."""

    model_config = ConfigDict(extra="forbid")

    id: str
    schema_version: str
    template_id: str
    role: str
    version: str
    template_sha256: str
    stable_prefix_sha256: str | None
    status: str
    created_at: str

    @classmethod
    def from_record(
        cls,
        record: PromptVersionView,
        *,
        stable_prefix_sha256: str | None = None,
    ) -> "PromptVersionResponse":
        """Project a Prompt version into the REST contract."""

        return cls(
            id=record.id,
            schema_version=record.schema_version,
            template_id=record.template_id,
            role=record.role,
            version=record.version,
            template_sha256=record.template_sha256,
            stable_prefix_sha256=stable_prefix_sha256,
            status=record.status,
            created_at=record.created_at,
        )


class PromptListResponse(BaseModel):
    """Registered common and role Prompt versions."""

    model_config = ConfigDict(extra="forbid")

    tool_catalog_version: str
    prompts: list[PromptVersionResponse]

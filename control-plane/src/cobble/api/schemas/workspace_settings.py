"""Wire contracts for the workspace settings surface."""

from pydantic import BaseModel, Field

from cobble.components.workspace_settings import SettingsFieldView, WorkspaceSettingsView
from cobble.storage.workspace_settings import WorkspaceSettingsVersionRecord


class SettingsFieldResponse(BaseModel):
    """One settings field, with the reason it is not writable when it is not."""

    field: str
    writable: bool
    value: str | None = None
    reason: str | None = None
    owner: str | None = None

    @classmethod
    def from_view(cls, view: SettingsFieldView) -> SettingsFieldResponse:
        return cls(
            field=view.field,
            writable=view.writable,
            value=None if view.value is None else str(view.value),
            reason=view.reason,
            owner=view.owner,
        )


class WorkspaceSettingsResponse(BaseModel):
    """The enforced settings of one environment."""

    environment: str
    revision: int
    values: dict[str, int]
    fields: list[SettingsFieldResponse]
    updated_at: str

    @classmethod
    def from_view(cls, view: WorkspaceSettingsView) -> WorkspaceSettingsResponse:
        return cls(
            environment=view.environment,
            revision=view.revision,
            values={name: value for name, value in view.values.items() if isinstance(value, int)},
            fields=[SettingsFieldResponse.from_view(field) for field in view.fields],
            updated_at=view.updated_at,
        )


class WorkspaceSettingsWriteRequest(BaseModel):
    """Write one new revision, guarded by the revision the caller last saw."""

    expected_revision: int = Field(ge=0)
    values: dict[str, int | str | bool]


class WorkspaceSettingsVersionResponse(BaseModel):
    """One historical revision."""

    revision: int
    values: dict[str, int | str | bool | None]
    actor: str
    created_at: str

    @classmethod
    def from_record(
        cls, record: WorkspaceSettingsVersionRecord
    ) -> WorkspaceSettingsVersionResponse:
        return cls(
            revision=record.revision,
            values=dict(record.values),
            actor=record.actor,
            created_at=record.created_at,
        )

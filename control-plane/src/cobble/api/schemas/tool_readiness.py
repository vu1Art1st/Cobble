"""HTTP contracts for offline tool readiness."""

from typing import Protocol

from pydantic import BaseModel, ConfigDict


class ToolReadinessEntryView(Protocol):
    """Fields required to project one offline tool."""

    @property
    def name(self) -> str: ...

    @property
    def category(self) -> str: ...

    @property
    def risk(self) -> str: ...

    @property
    def entrypoint(self) -> str: ...

    @property
    def status(self) -> str: ...


class ToolReadinessView(Protocol):
    """Fields required to project tool readiness."""

    @property
    def state(self) -> str: ...

    @property
    def available(self) -> bool: ...

    @property
    def total(self) -> int: ...

    @property
    def ready(self) -> int: ...

    @property
    def unavailable(self) -> int: ...

    @property
    def error(self) -> str | None: ...

    @property
    def tools(self) -> tuple[ToolReadinessEntryView, ...]: ...


class ToolReadinessEntryResponse(BaseModel):
    """One offline tool entrypoint status."""

    model_config = ConfigDict(extra="forbid")

    name: str
    category: str
    risk: str
    entrypoint: str
    status: str


class ToolReadinessResponse(BaseModel):
    """Checked-in offline tool readiness without execution or downloads."""

    model_config = ConfigDict(extra="forbid")

    state: str
    available: bool
    total: int
    ready: int
    unavailable: int
    error: str | None
    tools: list[ToolReadinessEntryResponse]

    @classmethod
    def from_record(cls, record: ToolReadinessView) -> "ToolReadinessResponse":
        """Project readiness without host-specific filesystem paths."""

        return cls(
            state=record.state,
            available=record.available,
            total=record.total,
            ready=record.ready,
            unavailable=record.unavailable,
            error=record.error,
            tools=[
                ToolReadinessEntryResponse(
                    name=tool.name,
                    category=tool.category,
                    risk=tool.risk,
                    entrypoint=tool.entrypoint,
                    status=tool.status,
                )
                for tool in record.tools
            ],
        )

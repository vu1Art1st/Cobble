"""HTTP contracts for side-effect-free harness diagnostics."""

from typing import Protocol

from pydantic import BaseModel, ConfigDict


class HarnessDiagnosticCheckView(Protocol):
    """Fields required to project one diagnostic check."""

    @property
    def id(self) -> str: ...

    @property
    def status(self) -> str: ...

    @property
    def message(self) -> str: ...

    @property
    def hint(self) -> str | None: ...


class HarnessDiagnosticView(Protocol):
    """Fields required to project the diagnostic snapshot."""

    @property
    def state(self) -> str: ...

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
    def sdk_available(self) -> bool: ...

    @property
    def sdk_version(self) -> str: ...

    @property
    def runtime_version(self) -> str: ...

    @property
    def checks(self) -> tuple[HarnessDiagnosticCheckView, ...]: ...


class HarnessDiagnosticCheckResponse(BaseModel):
    """One safe diagnostic result."""

    model_config = ConfigDict(extra="forbid")

    id: str
    status: str
    message: str
    hint: str | None


class HarnessDiagnosticsResponse(BaseModel):
    """Harness readiness without paths, environment, or runtime startup."""

    model_config = ConfigDict(extra="forbid")

    state: str
    enabled: bool
    mode: str
    running: bool
    profile: str
    provider: str
    model: str
    sdk_available: bool
    sdk_version: str
    runtime_version: str
    checks: list[HarnessDiagnosticCheckResponse]

    @classmethod
    def from_record(cls, record: HarnessDiagnosticView) -> "HarnessDiagnosticsResponse":
        """Project a diagnostic snapshot without exposing host paths."""

        return cls(
            state=record.state,
            enabled=record.enabled,
            mode=record.mode,
            running=record.running,
            profile=record.profile,
            provider=record.provider,
            model=record.model,
            sdk_available=record.sdk_available,
            sdk_version=record.sdk_version,
            runtime_version=record.runtime_version,
            checks=[
                HarnessDiagnosticCheckResponse(
                    id=check.id,
                    status=check.status,
                    message=check.message,
                    hint=check.hint,
                )
                for check in record.checks
            ],
        )

"""FastAPI-facing lifecycle control for the managed DSH runtime."""

from dataclasses import dataclass

from cobble.errors import DshRuntimeError, InvalidRequestError
from cobble.harness.diagnostics import HarnessDiagnosticSnapshot, diagnose_harness
from cobble.harness.dsh_runtime import (
    DshRuntimeAdapter,
    DshRuntimeConfig,
    DshTurnResult,
    dsh_runtime_version,
    dsh_sdk_version,
)
from cobble.settings import HarnessSettings


@dataclass(frozen=True, slots=True)
class HarnessStatusSnapshot:
    """Safe runtime status projection."""

    enabled: bool
    mode: str
    running: bool
    profile: str
    provider: str
    model: str
    sdk_version: str
    runtime_version: str
    last_session_id: str | None


class HarnessControl:
    """Control one managed runtime or expose a disabled state."""

    def __init__(
        self,
        *,
        settings: HarnessSettings,
        adapter: DshRuntimeAdapter | None,
    ) -> None:
        self._settings = settings
        self._adapter = adapter

    @classmethod
    def from_settings(cls, settings: HarnessSettings) -> "HarnessControl":
        """Build a lazy adapter when the harness is enabled."""

        if not settings.enabled:
            return cls(settings=settings, adapter=None)
        adapter = DshRuntimeAdapter(
            DshRuntimeConfig(
                profile=settings.profile,
                patches=settings.effective_patches,
                dsh_home=settings.dsh_home,
                workspace=settings.workspace,
                provider=settings.provider,
                model=settings.model,
                reasoning_effort=settings.reasoning_effort,
                max_tokens=settings.max_tokens,
                initialize_timeout_seconds=settings.initialize_timeout_seconds,
                request_timeout_seconds=settings.request_timeout_seconds,
                shutdown_timeout_seconds=settings.shutdown_timeout_seconds,
            )
        )
        return cls(settings=settings, adapter=adapter)

    def status(self) -> HarnessStatusSnapshot:
        """Return safe current status without starting the runtime."""

        if self._adapter is None:
            return HarnessStatusSnapshot(
                enabled=False,
                mode=self._settings.mode,
                running=False,
                profile=self._settings.profile,
                provider=self._settings.provider,
                model=self._settings.model,
                sdk_version=dsh_sdk_version(),
                runtime_version=dsh_runtime_version(),
                last_session_id=None,
            )
        status = self._adapter.status()
        return HarnessStatusSnapshot(
            enabled=True,
            mode=self._settings.mode,
            running=status.running,
            profile=status.profile,
            provider=status.provider,
            model=status.model,
            sdk_version=status.sdk_version,
            runtime_version=status.runtime_version,
            last_session_id=status.last_session_id,
        )

    def diagnostics(self) -> HarnessDiagnosticSnapshot:
        """Return safe readiness checks without starting the runtime."""

        running = self._adapter is not None and self._adapter.status().running
        return diagnose_harness(self._settings, running=running)

    @property
    def mode(self) -> str:
        """Return the mutually exclusive harness operating mode."""

        return self._settings.mode

    def start(self) -> HarnessStatusSnapshot:
        """Start and initialize the runtime."""

        self._require_adapter().start()
        return self.status()

    def restart(self) -> HarnessStatusSnapshot:
        """Restart the managed runtime."""

        self._require_adapter().restart()
        return self.status()

    def cancel(self) -> HarnessStatusSnapshot:
        """Close the runtime as the cancellation boundary."""

        self._require_adapter().cancel()
        return self.status()

    def resume(self, session_id: str) -> HarnessStatusSnapshot:
        """Restore a persisted Session."""

        self._require_adapter().resume_session(session_id)
        return self.status()

    def run(self, prompt: str, session_id: str | None = None) -> DshTurnResult:
        """Run one prompt through the managed SDK."""

        return self._require_adapter().run(prompt, session_id=session_id)

    def run_diagnostic(self, prompt: str, session_id: str | None = None) -> DshTurnResult:
        """Run one generic harness prompt only in diagnostic mode."""

        if self._settings.mode != "diagnostic":
            raise InvalidRequestError(
                code="harness.turn_mode_agent_only",
                message="Generic harness turns are disabled in Agent mode",
                hint="Use POST /api/v1/tasks/{task_id}/turns",
            )
        return self.run(prompt, session_id=session_id)

    def close(self) -> None:
        """Release the runtime, if any."""

        if self._adapter is not None:
            self._adapter.close()

    def _require_adapter(self) -> DshRuntimeAdapter:
        if self._adapter is None:
            raise DshRuntimeError(
                "DSH runtime is disabled",
                code="model.runtime_disabled",
                retryable=False,
            )
        return self._adapter

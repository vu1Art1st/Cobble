"""Optional Python SDK adapter for the managed DSH runtime."""

from __future__ import annotations

import logging
from collections.abc import Callable, Mapping
from dataclasses import dataclass
from importlib import import_module
from importlib.metadata import PackageNotFoundError, version
from importlib.util import find_spec
from pathlib import Path
from threading import RLock
from typing import Any, Literal, Protocol

from pydantic import BaseModel, ConfigDict, Field, model_validator

from cobble.errors import DshRuntimeError, ModelTurnError

_DSH_AVAILABLE = find_spec("deepseek_harness") is not None
_LOGGER = logging.getLogger(__name__)

_LEGACY_PROFILES = {
    "cobble-sdk": "cairn-sdk",
    "cobble-headless": "cairn-headless",
}


def effective_profile_name(profile: str, dsh_home: Path) -> str:
    """Prefer the Cobble profile directory, falling back to the legacy name.

    ADR-0032 keeps the old profile directory for one release cycle. Returning
    the old name lets an existing installation keep starting, while callers
    diagnose the migration hint.
    """

    legacy = _LEGACY_PROFILES.get(profile)
    if legacy is None:
        return profile
    current_dir = dsh_home / "profiles" / profile
    legacy_dir = dsh_home / "profiles" / legacy
    if not current_dir.is_dir() and legacy_dir.is_dir():
        _LOGGER.warning(
            "DSH profile %s is missing; using legacy profile %s for this release",
            profile,
            legacy,
        )
        return legacy
    return profile


def dsh_import_available() -> bool:
    """Report whether the optional SDK can be imported at runtime."""

    return _DSH_AVAILABLE


def _dsh_module() -> Any:
    """Import the optional SDK only at the execution boundary."""

    if not _DSH_AVAILABLE:
        raise DshRuntimeError(
            "DSH is not installed",
            hint="Install the optional harness extra or keep harness.enabled=false",
        )
    return import_module("deepseek_harness")


def _is_dsh_error(exc: Exception) -> bool:
    return exc.__class__.__module__.startswith("deepseek_harness")


class DshRuntimeConfig(BaseModel):
    """Validated launch and model selection for one managed runtime."""

    model_config = ConfigDict(extra="forbid", frozen=True, arbitrary_types_allowed=True)

    profile: str = Field(min_length=1, max_length=64)
    patches: tuple[Path, ...] = ()
    dsh_home: Path
    workspace: Path
    provider: str = Field(min_length=1, max_length=128)
    model: str = Field(min_length=1, max_length=256)
    reasoning_effort: str | None = Field(default=None, max_length=32)
    max_tokens: int | None = Field(default=None, ge=1, le=1_000_000)
    api_format: Literal["openai", "anthropic", "openai-responses"] | None = None
    base_url: str | None = Field(default=None, max_length=2048)
    api_key: str | None = Field(default=None, max_length=4096, repr=False)
    env: dict[str, str] = Field(default_factory=dict, repr=False)
    initialize_timeout_seconds: float = Field(default=30.0, gt=0, le=300)
    request_timeout_seconds: float | None = Field(default=None, gt=0, le=3600)
    shutdown_timeout_seconds: float = Field(default=5.0, gt=0, le=60)

    @model_validator(mode="after")
    def validate_paths(self) -> DshRuntimeConfig:
        """Require existing workspace, Harness home, and patch files."""

        if not self.workspace.is_dir():
            raise ValueError("workspace must be an existing directory")
        if not self.dsh_home.is_dir():
            raise ValueError("dsh_home must be an existing directory")
        for patch in self.patches:
            if not patch.is_file():
                raise ValueError("every DSH patch must be an existing file")
        return self


@dataclass(frozen=True, slots=True)
class DshRuntimeStatus:
    """Current managed runtime state."""

    running: bool
    profile: str
    provider: str
    model: str
    sdk_version: str
    runtime_version: str
    last_session_id: str | None


@dataclass(frozen=True, slots=True)
class DshTurnResult:
    """Bounded projection of one official SDK run."""

    session_id: str
    final_response: str
    finish_reason: str | None
    events: tuple[dict[str, object], ...]
    notification_count: int
    usage: DshTokenUsage
    error_code: str | None
    error_message: str | None
    error_retryable: bool = False


@dataclass(frozen=True, slots=True)
class DshTokenUsage:
    """Provider usage extracted from DSH Session events."""

    input_tokens: int
    output_tokens: int
    total_tokens: int
    cache_read_tokens: int
    cache_write_tokens: int
    reasoning_tokens: int
    usage_source: str
    usage_complete: bool


class _HarnessLike(Protocol):
    def start(self) -> None: ...

    def close(self) -> None: ...

    def run(
        self,
        input: str | list[dict[str, object]],
        *,
        session_id: str | None = None,
        on_notification: Callable[[object], None] | None = None,
    ) -> object: ...

    def resume_session(self, session_id: str) -> object: ...


def _default_harness_factory(config: Any) -> _HarnessLike:
    harness: _HarnessLike = _dsh_module().DeepSeekHarness(config)
    return harness


class DshRuntimeAdapter:
    """Own one official DSH Python runtime and expose bounded operations."""

    def __init__(
        self,
        config: DshRuntimeConfig,
        *,
        harness_factory: Callable[[Any], _HarnessLike] | None = None,
    ) -> None:
        self._config = config
        self._factory = harness_factory or _default_harness_factory
        self._lock = RLock()
        self._harness: _HarnessLike | None = None
        self._last_session_id: str | None = None

    @property
    def config(self) -> DshRuntimeConfig:
        """Return immutable launch configuration."""

        return self._config

    def start(self) -> None:
        """Start and initialize the official runtime once."""

        with self._lock:
            if self._harness is not None:
                return
            harness = self._factory(self._sdk_config())
            try:
                harness.start()
            except Exception as exc:
                if not _is_dsh_error(exc):
                    raise
                try:
                    harness.close()
                finally:
                    raise DshRuntimeError(
                        "DSH runtime could not be initialized",
                        hint="Check the pinned profile, patches, and runtime manifest",
                    ) from exc
            self._harness = harness

    def close(self) -> None:
        """Close the runtime and release its process tree."""

        with self._lock:
            harness = self._harness
            self._harness = None
        if harness is not None:
            harness.close()

    def restart(self) -> None:
        """Close and initialize a fresh runtime process."""

        self.close()
        self.start()

    def cancel(self) -> None:
        """Cancel by closing the runtime; DSH has no mid-turn wire cancel."""

        self.close()

    def resume_session(self, session_id: str) -> None:
        """Restore a persisted Session without sending a prompt."""

        harness = self._ensure_harness()
        try:
            harness.resume_session(session_id)
        except Exception as exc:
            if not _is_dsh_error(exc):
                raise
            raise DshRuntimeError(
                "DSH Session could not be resumed",
                code="model.session_resume_failed",
                retryable=False,
            ) from exc
        self._last_session_id = session_id

    def run(
        self,
        prompt: str,
        *,
        session_id: str | None = None,
        on_notification: Callable[[object], None] | None = None,
    ) -> DshTurnResult:
        """Run one prompt through the official SDK."""

        harness = self._ensure_harness()
        try:
            result = harness.run(
                prompt,
                session_id=session_id,
                on_notification=on_notification,
            )
        except Exception as exc:
            if not _is_dsh_error(exc):
                raise
            raise ModelTurnError(
                "DSH turn failed",
                hint="Inspect the DSH Session Log and runtime stderr",
            ) from exc
        projected = _project_result(result)
        self._last_session_id = projected.session_id
        return projected

    def status(self) -> DshRuntimeStatus:
        """Return current state and pinned package versions."""

        return DshRuntimeStatus(
            running=self._harness is not None,
            profile=effective_profile_name(self._config.profile, self._config.dsh_home),
            provider=self._config.provider,
            model=self._config.model,
            sdk_version=dsh_sdk_version(),
            runtime_version=dsh_runtime_version(),
            last_session_id=self._last_session_id,
        )

    def _ensure_harness(self) -> _HarnessLike:
        self.start()
        with self._lock:
            if self._harness is None:
                raise DshRuntimeError("DSH runtime is not available", retryable=True)
            return self._harness

    def _sdk_config(self) -> Any:
        return _dsh_module().DeepSeekHarnessConfig(
            provider=self._config.provider,
            model=self._config.model,
            reasoning_effort=self._config.reasoning_effort,
            max_tokens=self._config.max_tokens,
            base_url=self._config.base_url,
            api_key=self._config.api_key,
            cwd=str(self._config.workspace),
            runtime_cwd=str(self._config.workspace),
            profile=self._config.profile,
            patches=tuple(str(path) for path in self._config.patches),
            dsh_home=str(self._config.dsh_home),
            env=dict(self._config.env),
            initialize_timeout_seconds=self._config.initialize_timeout_seconds,
            request_timeout_seconds=self._config.request_timeout_seconds,
            shutdown_timeout_seconds=self._config.shutdown_timeout_seconds,
        )


def _project_result(value: object) -> DshTurnResult:
    session_id = getattr(value, "session_id", None)
    final_response = getattr(value, "final_response", None)
    finish_reason = getattr(value, "finish_reason", None)
    events = getattr(value, "events", None)
    notifications = getattr(value, "notifications", None)
    if (
        not isinstance(session_id, str)
        or not isinstance(final_response, str)
        or not isinstance(events, list)
        or not isinstance(notifications, list)
    ):
        raise DshRuntimeError(
            "DSH SDK returned an invalid run result",
            code="model.runtime_protocol_invalid",
            retryable=False,
        )
    projected_events = tuple(
        {str(key): item for key, item in event.items()}
        for event in events
        if isinstance(event, Mapping)
    )
    result_finish_reason = None if finish_reason is None else str(finish_reason)
    turn_error = _extract_turn_error(projected_events, result_finish_reason)
    # Only a provider failure is classified further; a rejected builtin tool call
    # already carries its own code and must not be relabelled as a provider fault.
    classified = (
        _classify_provider_error(turn_error[1])
        if turn_error is not None and turn_error[0] == "model.provider_turn_failed"
        else None
    )
    return DshTurnResult(
        session_id=session_id,
        final_response=final_response,
        finish_reason=result_finish_reason,
        events=projected_events,
        notification_count=len(notifications),
        usage=_extract_usage(projected_events),
        error_code=(classified or turn_error)[0] if turn_error is not None else None,
        error_message=None if turn_error is None else turn_error[1],
        error_retryable=False if classified is None else classified[1],
    )


def _classify_provider_error(message: str) -> tuple[str, bool]:
    """Name the provider failure class, and whether retrying can help.

    The harness reports the provider's own words; a caller needs a stable code to
    branch on. Rate limiting and a timeout are transient, an exhausted quota is
    the operator's decision to make.
    """

    upper = message.upper()
    rate_limited = ("RATE_LIMIT", "RATE LIMIT", "HTTP 429", "STATUS 429", "(429)")
    if any(marker in upper for marker in rate_limited):
        return ("model.provider_rate_limited", True)
    if "QUOTA" in upper:
        return ("model.provider_quota_exhausted", False)
    if "TIMEOUT" in upper or "TIMED OUT" in upper or "ETIMEDOUT" in upper:
        return ("model.provider_timeout", True)
    if "MISSING_CREDENTIAL" in upper or "INVALID_CREDENTIAL" in upper:
        return ("model.provider_credential_missing", False)
    if "UNKNOWN_MODEL" in upper:
        return ("model.provider_model_unknown", False)
    return ("model.provider_turn_failed", False)


def _extract_usage(events: tuple[dict[str, object], ...]) -> DshTokenUsage:
    attempt_usage: list[Mapping[str, object]] = []
    message_usage: list[Mapping[str, object]] = []
    for event in events:
        event_type = event.get("type")
        data = event.get("data")
        if not isinstance(data, dict):
            continue
        usage = data.get("usage")
        if event_type == "assistant/attempt":
            stream = data.get("stream")
            if not isinstance(stream, list):
                continue
            usage = None
            for chunk in reversed(stream):
                if not isinstance(chunk, dict):
                    continue
                chunk_value = chunk.get("chunk")
                if not isinstance(chunk_value, dict) or chunk_value.get("type") != "usage":
                    continue
                candidate = chunk_value.get("usage")
                if isinstance(candidate, dict):
                    usage = candidate
                    break
            if isinstance(usage, dict) and not _usage_is_zero(usage):
                attempt_usage.append(usage)
        elif isinstance(usage, dict) and not _usage_is_zero(usage):
            message_usage.append(usage)

    selected = attempt_usage or message_usage
    if selected:
        projected = tuple(_usage_from_mapping(usage) for usage in selected)
        return DshTokenUsage(
            input_tokens=sum(usage.input_tokens for usage in projected),
            output_tokens=sum(usage.output_tokens for usage in projected),
            total_tokens=sum(usage.total_tokens for usage in projected),
            cache_read_tokens=sum(usage.cache_read_tokens for usage in projected),
            cache_write_tokens=sum(usage.cache_write_tokens for usage in projected),
            reasoning_tokens=sum(usage.reasoning_tokens for usage in projected),
            usage_source="provider",
            usage_complete=all(usage.usage_complete for usage in projected),
        )
    return DshTokenUsage(
        input_tokens=0,
        output_tokens=0,
        total_tokens=0,
        cache_read_tokens=0,
        cache_write_tokens=0,
        reasoning_tokens=0,
        usage_source="unavailable",
        usage_complete=False,
    )


def _usage_is_zero(value: Mapping[str, object]) -> bool:
    names = (
        "inputTokens",
        "input_tokens",
        "outputTokens",
        "output_tokens",
        "totalTokens",
        "total_tokens",
        "cacheReadTokens",
        "cache_read_tokens",
        "cacheWriteTokens",
        "cache_write_tokens",
        "reasoningTokens",
        "reasoning_tokens",
    )
    for name in names:
        candidate = value.get(name)
        if isinstance(candidate, int) and not isinstance(candidate, bool) and candidate > 0:
            return False
    return True


def _extract_turn_error(
    events: tuple[dict[str, object], ...],
    finish_reason: str | None,
) -> tuple[str, str] | None:
    for event in events:
        event_type = event.get("type")
        if event_type not in {"tool/call", "tool/call/request", "tool/execute"}:
            continue
        data = event.get("data")
        tool = _tool_name(data if isinstance(data, dict) else None)
        return (
            "model.tool_bypass_rejected",
            f"DSH attempted to execute builtin tool {tool or 'unknown'}",
        )

    for event in reversed(events):
        event_type = event.get("type")
        data = event.get("data")
        if event_type == "turn/end" and isinstance(data, dict):
            reason = data.get("reason")
            if not isinstance(reason, dict):
                continue
            kind = reason.get("kind")
            if kind in {"error", "failed", "provider_error", "runtime_error"}:
                message = _error_message(reason) or _error_message(data)
                return (
                    "model.provider_turn_failed",
                    message or "Provider turn failed",
                )
        if event_type in {"turn/error", "provider/error", "assistant/error", "session/error"}:
            message = _error_message(data if isinstance(data, dict) else None)
            return (
                "model.provider_turn_failed",
                message or "Provider turn failed",
            )

    if finish_reason in {"error", "failed", "provider_error", "runtime_error"}:
        return ("model.provider_turn_failed", "Provider turn failed")
    return None


def _tool_name(data: Mapping[str, object] | None) -> str | None:
    if data is None:
        return None
    for container in (data, data.get("call"), data.get("request")):
        if not isinstance(container, Mapping):
            continue
        for key in ("tool", "name"):
            value = container.get(key)
            if isinstance(value, str) and value:
                return value
    return None


def _error_message(data: Mapping[str, object] | None) -> str | None:
    if data is None:
        return None
    for key in ("message", "error", "detail", "reason"):
        value = data.get(key)
        if isinstance(value, str) and value:
            return value
        if isinstance(value, Mapping):
            nested = _error_message(value)
            if nested is not None:
                return nested
    return None


def _usage_from_mapping(value: Mapping[str, object]) -> DshTokenUsage:
    input_tokens = _usage_int(value, "inputTokens", "input_tokens")
    output_tokens = _usage_int(value, "outputTokens", "output_tokens")
    total_tokens = _usage_int(value, "totalTokens", "total_tokens")
    cache_read_tokens = _usage_int(value, "cacheReadTokens", "cache_read_tokens") or 0
    cache_write_tokens = _usage_int(value, "cacheWriteTokens", "cache_write_tokens") or 0
    reasoning_tokens = _usage_int(value, "reasoningTokens", "reasoning_tokens") or 0
    derived_total = (
        None if input_tokens is None or output_tokens is None else input_tokens + output_tokens
    )
    effective_total = total_tokens if total_tokens is not None else derived_total
    complete = (
        effective_total is not None and input_tokens is not None and output_tokens is not None
    )
    return DshTokenUsage(
        input_tokens=input_tokens or 0,
        output_tokens=output_tokens or 0,
        total_tokens=effective_total or 0,
        cache_read_tokens=cache_read_tokens,
        cache_write_tokens=cache_write_tokens,
        reasoning_tokens=reasoning_tokens,
        usage_source="provider",
        usage_complete=complete,
    )


def _usage_int(value: Mapping[str, object], *names: str) -> int | None:
    for name in names:
        candidate = value.get(name)
        if isinstance(candidate, bool):
            continue
        if isinstance(candidate, int) and candidate >= 0:
            return candidate
    return None


def package_version(package: str) -> str:
    """Read one installed Python package version without raising."""

    try:
        return version(package)
    except PackageNotFoundError:
        return "unknown"


def dsh_sdk_version() -> str:
    """Return the locked official Python SDK version."""

    return package_version("deepseek-harness-sdk")


def dsh_runtime_version() -> str:
    """Return the locked bundled runtime version."""

    return package_version("deepseek-harness-runtime-bin")

"""Checksummed Context Policy loading, revision, and budget planning."""

import math
from dataclasses import dataclass
from enum import StrEnum
from hashlib import sha256
from pathlib import Path
from typing import Literal, Self, cast

import yaml  # type: ignore[import-untyped]
from pydantic import BaseModel, ConfigDict, Field, ValidationError, model_validator

from cobble.errors import ConfigurationError, InvalidRequestError, StorageError
from cobble.settings import ContextPolicySettings
from cobble.storage.context_policies import ContextPolicyRecord, ContextPolicyRepository
from cobble.storage.json_values import JsonObject
from cobble.storage.values import require_text


class ContextState(StrEnum):
    """Budget actions derived from a configured waterline."""

    normal = "normal"
    summarize = "summarize"
    compact = "compact"
    trim = "trim"
    block = "block"


class ContextPolicyValues(BaseModel):
    """User-configurable Context Policy values."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    policy_id: str = Field(pattern=r"^[a-z][a-z0-9_-]{2,63}$")
    context_window: int = Field(ge=1024, le=1_000_000)
    max_output_tokens: int = Field(ge=1, le=500_000)
    safety_buffer_tokens: int = Field(ge=0, le=500_000)
    warn_ratio: float = Field(gt=0, lt=1)
    compact_ratio: float = Field(gt=0, lt=1)
    trim_ratio: float = Field(gt=0, lt=1)
    block_ratio: float = Field(gt=0, lt=1)
    recent_tool_run_limit: int = Field(ge=1, le=200)
    retrieval_max_chunks: int = Field(ge=0, le=200)
    tool_output_summary_chars: int = Field(ge=100, le=100_000)
    tool_output_preview_lines: int = Field(ge=1, le=200)
    auto_compact: bool
    summary_batch_size: int = Field(ge=1, le=100)
    cold_digest_batch_size: int = Field(ge=1, le=100)
    active_summary_limit: int = Field(ge=1, le=100)
    summary_max_chars: int = Field(ge=100, le=100_000)

    @model_validator(mode="after")
    def validate_budget(self) -> Self:
        """Keep the policy internally consistent."""

        if self.max_output_tokens + self.safety_buffer_tokens >= self.context_window:
            raise ValueError("output reserve and safety buffer must leave input budget")
        if not (self.warn_ratio < self.compact_ratio < self.trim_ratio < self.block_ratio < 1):
            raise ValueError("context watermarks must be ordered warn < compact < trim < block")
        return self

    @property
    def input_budget_tokens(self) -> int:
        """Return the prompt input budget after reserves."""

        return self.context_window - self.max_output_tokens - self.safety_buffer_tokens

    def threshold_tokens(self, ratio: float) -> int:
        """Project one ratio to a conservative token boundary."""

        return math.ceil(self.input_budget_tokens * ratio)

    def evaluate(self, used_tokens: int) -> ContextState:
        """Return the action state for current prompt pressure."""

        if used_tokens < 0:
            raise ValueError("used_tokens must not be negative")
        ratio = used_tokens / self.input_budget_tokens
        if ratio >= self.block_ratio:
            return ContextState.block
        if ratio >= self.trim_ratio:
            return ContextState.trim
        if ratio >= self.compact_ratio:
            return ContextState.compact
        if ratio >= self.warn_ratio:
            return ContextState.summarize
        return ContextState.normal


class ContextPolicyRevision(ContextPolicyValues):
    """Checked-in seed revision including immutable metadata."""

    schema_version: Literal["1.0"]
    version: int = Field(ge=1)


class ContextPolicyLock(BaseModel):
    """Pinned Context Policy seed metadata."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    schema_version: Literal["1.0"]
    file: str = Field(pattern=r"^[A-Za-z0-9_.-]+\.yaml$")
    version: int = Field(ge=1)
    sha256: str = Field(pattern=r"^[0-9a-f]{64}$")


@dataclass(frozen=True, slots=True)
class ContextPolicySnapshot:
    """One persisted Context Policy revision used by the control plane."""

    id: str
    policy: ContextPolicyRevision
    policy_sha256: str
    created_by: str
    created_at: str


class ContextPolicyCatalog:
    """Initialize, read, and append immutable Context Policy revisions."""

    def __init__(
        self,
        *,
        repository: ContextPolicyRepository,
        seed: ContextPolicyRevision,
    ) -> None:
        self._repository = repository
        self._seed = seed

    @property
    def policy_id(self) -> str:
        """Return the single configured policy identity."""

        return self._seed.policy_id

    @classmethod
    def from_settings(
        cls,
        settings: ContextPolicySettings,
        *,
        repository: ContextPolicyRepository,
    ) -> "ContextPolicyCatalog":
        """Verify the seed file and lock before creating the catalog."""

        lock = _load_lock(settings.lock_path)
        if settings.policy_path.name != lock.file:
            raise ConfigurationError("Context Policy filename does not match its lock file")
        try:
            policy_bytes = settings.policy_path.read_bytes()
        except OSError as exc:
            raise ConfigurationError("Context Policy file could not be read") from exc
        actual_sha256 = sha256(policy_bytes).hexdigest()
        if actual_sha256 != lock.sha256:
            raise ConfigurationError(
                "Context Policy checksum does not match its lock file",
                hint="Restore the locked policy or append a reviewed local revision",
            )
        seed = _load_policy(policy_bytes)
        if seed.version != lock.version:
            raise ConfigurationError("Context Policy version does not match its lock file")
        return cls(repository=repository, seed=seed)

    def initialize(self) -> ContextPolicySnapshot:
        """Register the configured seed revision if it does not exist."""

        record = self._repository.ensure_version(
            policy_id=self._seed.policy_id,
            version=self._seed.version,
            policy_values=_policy_values(self._seed),
            created_by="config",
        )
        return _snapshot(record)

    def active(self) -> ContextPolicySnapshot:
        """Return the latest immutable revision."""

        record = self._repository.get_latest(self._seed.policy_id)
        if record is None:
            raise StorageError("Context Policy has not been initialized")
        return _snapshot(record)

    def update(
        self,
        values: ContextPolicyValues,
        *,
        created_by: str = "local_api",
    ) -> ContextPolicySnapshot:
        """Append a new revision without mutating prior policies."""

        if values.policy_id != self._seed.policy_id:
            raise InvalidRequestError(
                code="context.policy_id_unknown",
                message="Context Policy ID is not configured",
            )
        actor = require_text(created_by, field="context_policy_actor", max_length=128)
        record = self._repository.append_next(
            policy_id=values.policy_id,
            policy_values=_policy_values(values),
            created_by=actor,
        )
        return _snapshot(record)


def _load_lock(path: Path) -> ContextPolicyLock:
    try:
        raw = path.read_text(encoding="utf-8")
        return ContextPolicyLock.model_validate_json(raw)
    except (OSError, ValidationError) as exc:
        raise ConfigurationError("Context Policy lock file is invalid") from exc


def _load_policy(policy_bytes: bytes) -> ContextPolicyRevision:
    try:
        document = cast(object, yaml.safe_load(policy_bytes.decode("utf-8")))
        return ContextPolicyRevision.model_validate(document)
    except (UnicodeDecodeError, yaml.YAMLError, ValidationError) as exc:
        raise ConfigurationError("Context Policy is invalid") from exc


def _policy_values(policy: ContextPolicyValues) -> JsonObject:
    return cast(
        JsonObject,
        policy.model_dump(
            mode="json",
            exclude={"schema_version", "policy_id", "version"},
        ),
    )


def _snapshot(record: ContextPolicyRecord) -> ContextPolicySnapshot:
    try:
        policy = ContextPolicyRevision.model_validate(record.policy)
    except ValidationError as exc:
        raise StorageError("Stored Context Policy revision is invalid") from exc
    if (
        policy.policy_id != record.policy_id
        or policy.version != record.version
        or policy.schema_version != record.schema_version
    ):
        raise StorageError("Stored Context Policy metadata is inconsistent")
    return ContextPolicySnapshot(
        id=record.id,
        policy=policy,
        policy_sha256=record.policy_sha256,
        created_by=record.created_by,
        created_at=record.created_at,
    )

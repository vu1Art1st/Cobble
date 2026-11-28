"""Checksum-locked tool catalog loading and action authorization."""

import json
from dataclasses import dataclass
from hashlib import sha256
from pathlib import Path
from typing import cast

import yaml  # type: ignore[import-untyped]
from pydantic import BaseModel, ConfigDict, Field, ValidationError

from cobble.errors import ConfigurationError, InvalidRequestError
from cobble.settings import ToolsSettings
from cobble.tools.contracts import RiskLevel, ToolLane, ToolName
from cobble.tools.schemas import ARGUMENT_MODELS


class ToolLimits(BaseModel):
    """Tool result and process limits from the checked-in catalog."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    summary_chars: int = Field(ge=100, le=100_000)
    preview_lines: int = Field(ge=1, le=200)
    preview_bytes: int = Field(ge=256, le=1024 * 1024)
    default_timeout_ms: int = Field(ge=100, le=600_000)
    max_timeout_ms: int = Field(ge=100, le=600_000)
    max_output_bytes: int = Field(ge=1024, le=64 * 1024 * 1024)


class ActionCatalogConfig(BaseModel):
    """One configured action."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    risk: RiskLevel
    lane: ToolLane
    writer: bool
    idempotent: bool
    arguments_model: str
    timeout_ms: int = Field(ge=100, le=600_000)


class ToolCatalogConfig(BaseModel):
    """One tool namespace."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    actions: dict[str, ActionCatalogConfig]


class CatalogDocument(BaseModel):
    """Checked-in tool catalog document."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    schema_version: str = Field(pattern=r"^1\.0$")
    catalog_version: str = Field(min_length=1, max_length=128)
    limits: ToolLimits
    tools: dict[ToolName, ToolCatalogConfig]


class CatalogLock(BaseModel):
    """Tool catalog lock metadata."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    schema_version: str = Field(pattern=r"^1\.0$")
    catalog_version: str = Field(min_length=1, max_length=128)
    catalog_sha256: str = Field(pattern=r"^[0-9a-f]{64}$")


@dataclass(frozen=True, slots=True)
class ToolActionDefinition:
    """Resolved action metadata used by ToolBroker."""

    tool: ToolName
    action: str
    risk: RiskLevel
    lane: ToolLane
    writer: bool
    idempotent: bool
    arguments_model: type[BaseModel]
    timeout_ms: int


class ToolCatalog:
    """Load one verified catalog and resolve registered actions."""

    def __init__(
        self,
        *,
        catalog_version: str,
        catalog_sha256: str,
        limits: ToolLimits,
        actions: dict[tuple[ToolName, str], ToolActionDefinition],
    ) -> None:
        self._catalog_version = catalog_version
        self._catalog_sha256 = catalog_sha256
        self._limits = limits
        self._actions = actions

    @property
    def catalog_version(self) -> str:
        """Return the verified catalog version."""

        return self._catalog_version

    @property
    def catalog_sha256(self) -> str:
        """Return the verified catalog SHA256."""

        return self._catalog_sha256

    @property
    def limits(self) -> ToolLimits:
        """Return bounded output and timeout limits."""

        return self._limits

    @classmethod
    def load(cls, settings: ToolsSettings) -> "ToolCatalog":
        """Load and verify the catalog against its lock file."""

        catalog_bytes = _read_bytes(settings.catalog_path, "Tool catalog")
        lock = _load_lock(settings.lock_path)
        actual_sha256 = sha256(catalog_bytes).hexdigest()
        if actual_sha256 != lock.catalog_sha256:
            raise ConfigurationError(
                "Tool catalog checksum does not match its lock file",
                hint="Restore the locked catalog or update the lock through review",
            )
        document = _load_document(catalog_bytes)
        if document.catalog_version != lock.catalog_version:
            raise ConfigurationError(
                "Tool catalog version does not match its lock file",
            )
        actions = _resolve_actions(document)
        return cls(
            catalog_version=document.catalog_version,
            catalog_sha256=actual_sha256,
            limits=document.limits,
            actions=actions,
        )

    def definitions(self) -> tuple[ToolActionDefinition, ...]:
        """List every registered action, ordered for a stable contract."""

        return tuple(
            self._actions[key]
            for key in sorted(self._actions, key=lambda item: (item[0].value, item[1]))
        )

    def resolve(self, tool: ToolName, action: str) -> ToolActionDefinition:
        """Return one registered action or reject the call."""

        definition = self._actions.get((tool, action))
        if definition is None:
            raise InvalidRequestError(
                code="tool.action_unregistered",
                message="Tool action is not registered",
            )
        return definition


_ARGUMENT_MODEL_NAMES: dict[type[BaseModel], str] = {
    model: name for name, model in ARGUMENT_MODELS.items()
}


def arguments_model_name(model: type[BaseModel]) -> str:
    """Return the catalog name of a resolved argument model."""

    return _ARGUMENT_MODEL_NAMES.get(model, model.__name__)


def _read_bytes(path: Path, label: str) -> bytes:
    try:
        return path.read_bytes()
    except OSError as exc:
        raise ConfigurationError(f"{label} could not be read") from exc


def _load_lock(path: Path) -> CatalogLock:
    try:
        loaded = cast(object, json.loads(path.read_text(encoding="utf-8")))
        return CatalogLock.model_validate(loaded)
    except (OSError, json.JSONDecodeError, ValidationError) as exc:
        raise ConfigurationError("Tool catalog lock is invalid") from exc


def _load_document(catalog_bytes: bytes) -> CatalogDocument:
    try:
        loaded = cast(object, yaml.safe_load(catalog_bytes.decode("utf-8")))
        return CatalogDocument.model_validate(loaded)
    except (UnicodeDecodeError, yaml.YAMLError, ValidationError) as exc:
        raise ConfigurationError("Tool catalog is invalid") from exc


def _resolve_actions(
    document: CatalogDocument,
) -> dict[tuple[ToolName, str], ToolActionDefinition]:
    resolved: dict[tuple[ToolName, str], ToolActionDefinition] = {}
    for tool, tool_config in document.tools.items():
        for action, action_config in tool_config.actions.items():
            argument_model = ARGUMENT_MODELS.get(action_config.arguments_model)
            if argument_model is None:
                raise ConfigurationError(
                    "Tool catalog references an unknown argument model",
                )
            if action_config.timeout_ms > document.limits.max_timeout_ms:
                raise ConfigurationError("Tool action timeout exceeds the catalog limit")
            if action_config.writer and not action_config.idempotent:
                raise ConfigurationError("Tool writer actions must be idempotent")
            if action_config.writer and action_config.risk not in {RiskLevel.r2, RiskLevel.r3}:
                raise ConfigurationError("Tool writer actions must require approval risk")
            resolved[(tool, action)] = ToolActionDefinition(
                tool=tool,
                action=action,
                risk=action_config.risk,
                lane=action_config.lane,
                writer=action_config.writer,
                idempotent=action_config.idempotent,
                arguments_model=argument_model,
                timeout_ms=action_config.timeout_ms,
            )
    if not resolved:
        raise ConfigurationError("Tool catalog has no registered actions")
    return resolved

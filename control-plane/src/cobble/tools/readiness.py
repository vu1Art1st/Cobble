"""Offline tool manifest readiness checks for the local workbench."""

import json
from dataclasses import dataclass
from os import X_OK, access
from pathlib import Path
from shutil import which
from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, ValidationError

ToolEntryStatus = Literal["ready", "missing", "not_executable", "invalid"]
ReadinessState = Literal["ready", "degraded"]


class ToolManifestEntry(BaseModel):
    """Minimum checked-in manifest fields required for readiness."""

    model_config = ConfigDict(extra="ignore", frozen=True)

    name: str = Field(min_length=1, max_length=128)
    category: str = Field(min_length=1, max_length=64)
    command: tuple[str, ...] = Field(min_length=1)
    risk: str = Field(min_length=1, max_length=32)


class ToolManifest(BaseModel):
    """Checked-in offline tool manifest."""

    model_config = ConfigDict(extra="ignore", frozen=True)

    version: int = Field(ge=1)
    tools: tuple[ToolManifestEntry, ...]


@dataclass(frozen=True, slots=True)
class ToolReadinessEntry:
    """One offline tool entrypoint readiness result."""

    name: str
    category: str
    risk: str
    entrypoint: str
    status: ToolEntryStatus


@dataclass(frozen=True, slots=True)
class ToolReadinessSnapshot:
    """Projection of all declared offline tool entrypoints."""

    state: ReadinessState
    available: bool
    total: int
    ready: int
    unavailable: int
    error: str | None
    tools: tuple[ToolReadinessEntry, ...]


class OfflineToolReadiness:
    """Check manifest entrypoints without executing or downloading tools."""

    def __init__(self, manifest_path: Path, *, root: Path | None = None) -> None:
        self._manifest_path = manifest_path
        self._root = (root or manifest_path.parent.parent).resolve()

    def snapshot(self) -> ToolReadinessSnapshot:
        """Return current entrypoint readiness and a safe failure summary."""

        try:
            manifest = _load_manifest(self._manifest_path)
        except (OSError, UnicodeError, ValueError, ValidationError):
            return ToolReadinessSnapshot(
                state="degraded",
                available=False,
                total=0,
                ready=0,
                unavailable=0,
                error="Offline tool manifest is missing or invalid",
                tools=(),
            )
        names = [tool.name for tool in manifest.tools]
        if len(names) != len(set(names)):
            return ToolReadinessSnapshot(
                state="degraded",
                available=False,
                total=0,
                ready=0,
                unavailable=0,
                error="Offline tool manifest contains duplicate names",
                tools=(),
            )
        tools = tuple(self._probe(tool) for tool in manifest.tools)
        ready = sum(tool.status == "ready" for tool in tools)
        return ToolReadinessSnapshot(
            state="ready" if ready == len(tools) else "degraded",
            available=True,
            total=len(tools),
            ready=ready,
            unavailable=len(tools) - ready,
            error=None,
            tools=tools,
        )

    def _probe(self, tool: ToolManifestEntry) -> ToolReadinessEntry:
        entrypoint = tool.command[0]
        return ToolReadinessEntry(
            name=tool.name,
            category=tool.category,
            risk=tool.risk,
            entrypoint=entrypoint,
            status=self._entrypoint_status(entrypoint),
        )

    def _entrypoint_status(self, entrypoint: str) -> ToolEntryStatus:
        candidate = Path(entrypoint)
        if candidate.is_absolute() or ".." in candidate.parts:
            return "invalid"
        if len(candidate.parts) == 1:
            system_entrypoint = which(entrypoint)
            if system_entrypoint is None:
                return "missing"
            return "ready" if access(system_entrypoint, X_OK) else "not_executable"
        repository_entrypoint = (self._root / candidate).resolve()
        if not repository_entrypoint.is_relative_to(self._root):
            return "invalid"
        if not repository_entrypoint.is_file():
            return "missing"
        return "ready" if access(repository_entrypoint, X_OK) else "not_executable"


def _load_manifest(path: Path) -> ToolManifest:
    raw = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(raw, dict):
        raise ValueError("tool manifest root must be an object")
    return ToolManifest.model_validate(raw)

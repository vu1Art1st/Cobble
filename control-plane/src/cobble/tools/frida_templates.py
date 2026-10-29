"""Checksum-locked fixed Frida JavaScript templates."""

import json
from hashlib import sha256
from pathlib import Path
from typing import cast

from pydantic import BaseModel, ConfigDict, Field, ValidationError

from cobble.errors import ConfigurationError, InvalidRequestError
from cobble.settings import DeviceSettings


class FridaTemplateEntry(BaseModel):
    """One locked Frida template file."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    file: str = Field(pattern=r"^[a-z0-9_]+\.js$")
    sha256: str = Field(pattern=r"^[0-9a-f]{64}$")


class FridaTemplateLock(BaseModel):
    """Checked-in Frida template allowlist."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    schema_version: str = Field(pattern=r"^1\.0$")
    templates: dict[str, FridaTemplateEntry]


class FridaTemplateRegistry:
    """Load only explicitly locked Frida scripts."""

    def __init__(self, *, root: Path, templates: dict[str, str]) -> None:
        self._root = root
        self._templates = templates

    @classmethod
    def load(cls, settings: DeviceSettings) -> "FridaTemplateRegistry":
        """Load and verify every configured template."""

        lock = _load_lock(settings.frida_templates_lock_path)
        loaded: dict[str, str] = {}
        for template_id, entry in lock.templates.items():
            path = settings.frida_templates_path / entry.file
            try:
                content = path.read_bytes()
            except OSError as exc:
                raise ConfigurationError(
                    "Frida template could not be read",
                    hint=f"Check template {template_id}",
                ) from exc
            if sha256(content).hexdigest() != entry.sha256:
                raise ConfigurationError(
                    "Frida template checksum does not match its lock file",
                    hint=f"Restore template {template_id} or update the lock through review",
                )
            try:
                loaded[template_id] = content.decode("utf-8")
            except UnicodeDecodeError as exc:
                raise ConfigurationError("Frida template must be UTF-8") from exc
        if not loaded:
            raise ConfigurationError("Frida template lock has no templates")
        return cls(root=settings.frida_templates_path, templates=loaded)

    @property
    def template_ids(self) -> tuple[str, ...]:
        """Return the immutable template allowlist."""

        return tuple(sorted(self._templates))

    def load_script(self, template_id: str) -> str:
        """Return one allowed template or fail closed."""

        script = self._templates.get(template_id)
        if script is None:
            raise InvalidRequestError(
                code="frida.template_unknown",
                message="Frida template is not in the allowlist",
            )
        return script

    @property
    def root(self) -> Path:
        """Return the configured template root."""

        return self._root


def _load_lock(path: Path) -> FridaTemplateLock:
    try:
        loaded = cast(object, json.loads(path.read_text(encoding="utf-8")))
        return FridaTemplateLock.model_validate(loaded)
    except (OSError, json.JSONDecodeError, ValidationError) as exc:
        raise ConfigurationError("Frida template lock is invalid") from exc

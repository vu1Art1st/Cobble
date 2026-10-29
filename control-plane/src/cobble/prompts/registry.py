"""Checksummed Prompt templates, immutable registration, and rendering."""

import json
import re
from collections.abc import Mapping
from dataclasses import dataclass
from enum import StrEnum
from hashlib import sha256
from pathlib import Path
from typing import Literal, Self, cast

import yaml  # type: ignore[import-untyped]
from pydantic import BaseModel, ConfigDict, Field, ValidationError, field_validator, model_validator

from cobble.errors import ConfigurationError, InvalidRequestError
from cobble.settings import PromptsSettings
from cobble.storage.json_values import JsonObject, encode_json_object
from cobble.storage.prompts import (
    PromptVersionInput,
    PromptVersionRecord,
    PromptVersionRepository,
)

_PLACEHOLDER_PATTERN = re.compile(r"\$\{([a-z][a-z0-9_]*)\}")
_VERSION_PATTERN = r"^[0-9]+\.[0-9]+\.[0-9]+$"
_VARIABLE_PATTERN = r"^[a-z][a-z0-9_]*$"


class PromptRole(StrEnum):
    """Stable Prompt roles used by CairnRE Agent turns."""

    planner = "planner"
    device_worker = "device_worker"
    static_worker = "static_worker"
    network_worker = "network_worker"
    summarizer = "summarizer"
    reporter = "reporter"


class CommonPromptTemplate(BaseModel):
    """Shared immutable system policy."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    schema_version: Literal["1.0"]
    template_id: Literal["common"]
    version: str = Field(pattern=_VERSION_PATTERN)
    system_policy: str = Field(min_length=1)

    @field_validator("system_policy")
    @classmethod
    def normalize_system_policy(cls, value: str) -> str:
        """Normalize insignificant outer whitespace."""

        return _require_template_text(value, field="system_policy")


class RolePromptTemplate(BaseModel):
    """One role-specific Prompt contract."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    schema_version: Literal["1.0"]
    template_id: str = Field(pattern=_VARIABLE_PATTERN)
    role: PromptRole
    version: str = Field(pattern=_VERSION_PATTERN)
    role_contract: str = Field(min_length=1)
    output_contract: str = Field(min_length=1)
    required_variables: tuple[str, ...] = Field(min_length=1)
    dynamic_template: str = Field(min_length=1)

    @field_validator("role_contract", "output_contract", "dynamic_template")
    @classmethod
    def normalize_template_text(cls, value: str) -> str:
        """Normalize insignificant outer whitespace."""

        return _require_template_text(value, field="template_text")

    @field_validator("required_variables")
    @classmethod
    def validate_required_variables(cls, value: tuple[str, ...]) -> tuple[str, ...]:
        """Require unique lowercase variable names."""

        for variable in value:
            if re.fullmatch(_VARIABLE_PATTERN, variable) is None:
                raise ValueError("required_variables contains an invalid name")
        if len(set(value)) != len(value):
            raise ValueError("required_variables contains a duplicate name")
        return value

    @model_validator(mode="after")
    def validate_dynamic_placeholders(self) -> Self:
        """Keep template placeholders and the variable allowlist identical."""

        placeholders = set(_PLACEHOLDER_PATTERN.findall(self.dynamic_template))
        if placeholders != set(self.required_variables):
            raise ValueError("dynamic_template placeholders must match required_variables")
        return self


class PromptLockEntry(BaseModel):
    """One pinned Prompt template file."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    file: str = Field(min_length=1, max_length=256)
    version: str = Field(pattern=_VERSION_PATTERN)
    sha256: str = Field(pattern=r"^[0-9a-f]{64}$")


class PromptLock(BaseModel):
    """Prompt lock root document."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    schema_version: Literal["1.0"]
    common: PromptLockEntry
    roles: dict[str, PromptLockEntry]


@dataclass(frozen=True, slots=True)
class RenderedPrompt:
    """Deterministic stable prefix and dynamic context projection."""

    role: PromptRole
    template_id: str
    version: str
    stable_prefix: str
    stable_prefix_sha256: str
    dynamic_context: str
    dynamic_sha256: str
    rendered_text: str
    rendered_sha256: str


@dataclass(frozen=True, slots=True)
class _VerifiedRolePrompt:
    template: RolePromptTemplate
    template_sha256: str
    template_json: str
    stable_prefix: str
    stable_prefix_material: JsonObject
    stable_prefix_sha256: str


class PromptRegistry:
    """Verify, register, list, and render immutable Prompt versions."""

    def __init__(
        self,
        *,
        common: CommonPromptTemplate,
        common_sha256: str,
        common_json: str,
        roles: dict[PromptRole, _VerifiedRolePrompt],
        tool_catalog_version: str,
        repository: PromptVersionRepository,
    ) -> None:
        self._common = common
        self._common_sha256 = common_sha256
        self._common_json = common_json
        self._roles = roles
        self._tool_catalog_version = tool_catalog_version
        self._repository = repository

    @property
    def roles(self) -> tuple[PromptRole, ...]:
        """Return roles in stable order."""

        return tuple(PromptRole)

    @property
    def tool_catalog_version(self) -> str:
        """Return the catalog version bound into every stable prefix."""

        return self._tool_catalog_version

    @classmethod
    def load(
        cls,
        settings: PromptsSettings,
        *,
        tool_catalog_version: str,
        repository: PromptVersionRepository,
    ) -> "PromptRegistry":
        """Verify all locked templates and prepare immutable registrations."""

        lock = _load_lock(settings.lock_path)
        _validate_role_set(lock.roles)
        templates_root = settings.templates_path.resolve()
        _validate_template_file_set(templates_root, lock)
        common, common_sha256 = _load_common(templates_root, lock.common)
        common_json, _ = encode_json_object(cast(JsonObject, common.model_dump(mode="json")))
        roles: dict[PromptRole, _VerifiedRolePrompt] = {}
        for role in PromptRole:
            entry = lock.roles[role.value]
            template, template_sha256 = _load_role(templates_root, role, entry)
            template_json, _ = encode_json_object(
                cast(JsonObject, template.model_dump(mode="json"))
            )
            prefix = _render_stable_prefix(common, template, tool_catalog_version)
            prefix_material = _prefix_material(common, template, tool_catalog_version)
            prefix_json, prefix_sha256 = encode_json_object(prefix_material)
            del prefix_json
            roles[role] = _VerifiedRolePrompt(
                template=template,
                template_sha256=template_sha256,
                template_json=template_json,
                stable_prefix=prefix,
                stable_prefix_material=prefix_material,
                stable_prefix_sha256=prefix_sha256,
            )
        return cls(
            common=common,
            common_sha256=common_sha256,
            common_json=common_json,
            roles=roles,
            tool_catalog_version=tool_catalog_version,
            repository=repository,
        )

    def initialize(self) -> None:
        """Register the checked-in versions without mutating existing rows."""

        versions: list[PromptVersionInput] = [
            PromptVersionInput(
                schema_version=self._common.schema_version,
                template_id=self._common.template_id,
                role="common",
                version=self._common.version,
                template_sha256=self._common_sha256,
                template_json=self._common_json,
            )
        ]
        for role in PromptRole:
            verified = self._roles[role]
            versions.append(
                PromptVersionInput(
                    schema_version=verified.template.schema_version,
                    template_id=verified.template.template_id,
                    role=role.value,
                    version=verified.template.version,
                    template_sha256=verified.template_sha256,
                    template_json=verified.template_json,
                )
            )
        self._repository.register_many(tuple(versions))

    def list_versions(self) -> tuple[PromptVersionRecord, ...]:
        """List registered versions in role order with common first."""

        order = {"common": 0, **{role.value: index for index, role in enumerate(PromptRole, 1)}}
        records = self._repository.list_all()
        return tuple(sorted(records, key=lambda item: (order.get(item.role, 99), item.role)))

    def stable_prefix_sha256(self, role: PromptRole) -> str:
        """Return the stable cache-prefix hash for one role."""

        return self._roles[role].stable_prefix_sha256

    def stable_prefix(self, role: PromptRole) -> str:
        """Return the exact stable Prompt text for one role."""

        return self._roles[role].stable_prefix

    def stable_prefix_material(self, role: PromptRole) -> JsonObject:
        """Return the canonical material covered by the stable prefix hash."""

        return dict(self._roles[role].stable_prefix_material)

    def template_identity(self, role: PromptRole) -> tuple[str, str]:
        """Return the template ID and version bound to one role."""

        template = self._roles[role].template
        return template.template_id, template.version

    def render(
        self,
        role: PromptRole,
        variables: Mapping[str, str],
    ) -> RenderedPrompt:
        """Render one role with strict variable validation."""

        verified = self._roles[role]
        template = verified.template
        provided = set(variables)
        required = set(template.required_variables)
        missing = sorted(required - provided)
        unknown = sorted(provided - required)
        if missing:
            raise InvalidRequestError(
                code="prompt.variable_missing",
                message="Prompt rendering is missing required variables",
                hint=f"Provide: {', '.join(missing)}",
            )
        if unknown:
            raise InvalidRequestError(
                code="prompt.variable_unknown",
                message="Prompt rendering received unknown variables",
                hint=f"Remove: {', '.join(unknown)}",
            )
        for name, value in variables.items():
            if not isinstance(value, str):
                raise InvalidRequestError(
                    code="prompt.variable_invalid",
                    message="Prompt variables must be strings",
                    hint=f"Variable {name} must be text",
                )
        dynamic_context = _PLACEHOLDER_PATTERN.sub(
            lambda match: variables[match.group(1)],
            template.dynamic_template,
        )
        dynamic_sha256 = sha256(dynamic_context.encode("utf-8")).hexdigest()
        rendered_text = f"{verified.stable_prefix}\n\n<CACHE_BOUNDARY>\n\n{dynamic_context}"
        rendered_sha256 = sha256(rendered_text.encode("utf-8")).hexdigest()
        return RenderedPrompt(
            role=role,
            template_id=template.template_id,
            version=template.version,
            stable_prefix=verified.stable_prefix,
            stable_prefix_sha256=verified.stable_prefix_sha256,
            dynamic_context=dynamic_context,
            dynamic_sha256=dynamic_sha256,
            rendered_text=rendered_text,
            rendered_sha256=rendered_sha256,
        )


def _load_lock(path: Path) -> PromptLock:
    try:
        raw = path.read_text(encoding="utf-8")
        loaded = cast(object, json.loads(raw, object_pairs_hook=_unique_json_object))
        return PromptLock.model_validate(loaded)
    except (OSError, json.JSONDecodeError, ValidationError, ValueError) as exc:
        raise ConfigurationError("Prompt lock file is invalid") from exc


def _unique_json_object(pairs: list[tuple[str, object]]) -> dict[str, object]:
    result: dict[str, object] = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate JSON key: {key}")
        result[key] = value
    return result


def _validate_role_set(roles: dict[str, PromptLockEntry]) -> None:
    expected = {role.value for role in PromptRole}
    actual = set(roles)
    if actual != expected:
        unknown = sorted(actual - expected)
        missing = sorted(expected - actual)
        raise ConfigurationError(
            "Prompt lock roles do not match the supported role set",
            hint=f"Unknown: {unknown or 'none'}; missing: {missing or 'none'}",
        )


def _validate_template_file_set(templates_root: Path, lock: PromptLock) -> None:
    if not templates_root.is_dir():
        raise ConfigurationError("Prompt template directory was not found")
    locked_paths = [lock.common.file, *(entry.file for entry in lock.roles.values())]
    normalized: list[Path] = []
    for relative in locked_paths:
        candidate = Path(relative)
        if candidate.is_absolute() or ".." in candidate.parts:
            raise ConfigurationError("Prompt lock contains an unsafe template path")
        resolved = (templates_root / candidate).resolve()
        if not resolved.is_relative_to(templates_root):
            raise ConfigurationError("Prompt lock template path escapes the template root")
        normalized.append(resolved)
    if len(set(normalized)) != len(normalized):
        raise ConfigurationError("Prompt lock assigns one template file more than once")
    actual_files = {path.resolve() for path in templates_root.rglob("*.yaml")}
    expected_files = set(normalized)
    if actual_files != expected_files:
        raise ConfigurationError(
            "Prompt template files do not match the lock file",
            hint="Remove unreferenced templates or add the missing locked files",
        )


def _load_common(
    templates_root: Path,
    entry: PromptLockEntry,
) -> tuple[CommonPromptTemplate, str]:
    template_bytes, template_sha256 = _read_template(templates_root, entry)
    document = _load_yaml_document(template_bytes)
    try:
        template = CommonPromptTemplate.model_validate(document)
    except ValidationError as exc:
        raise ConfigurationError("Common Prompt template is invalid") from exc
    if template.version != entry.version:
        raise ConfigurationError("Common Prompt version does not match its lock entry")
    return template, template_sha256


def _load_role(
    templates_root: Path,
    role: PromptRole,
    entry: PromptLockEntry,
) -> tuple[RolePromptTemplate, str]:
    template_bytes, template_sha256 = _read_template(templates_root, entry)
    document = _load_yaml_document(template_bytes)
    try:
        template = RolePromptTemplate.model_validate(document)
    except ValidationError as exc:
        raise ConfigurationError("Role Prompt template is invalid") from exc
    if template.version != entry.version:
        raise ConfigurationError("Role Prompt version does not match its lock entry")
    if template.role != role or template.template_id != role.value:
        raise ConfigurationError("Role Prompt identity does not match its lock entry")
    return template, template_sha256


def _read_template(templates_root: Path, entry: PromptLockEntry) -> tuple[bytes, str]:
    path = (templates_root / entry.file).resolve()
    try:
        template_bytes = path.read_bytes()
    except OSError as exc:
        raise ConfigurationError("Locked Prompt template could not be read") from exc
    actual_sha256 = sha256(template_bytes).hexdigest()
    if actual_sha256 != entry.sha256:
        raise ConfigurationError(
            "Prompt template checksum does not match its lock file",
            hint="Restore the locked template or publish a new reviewed version",
        )
    return template_bytes, actual_sha256


def _load_yaml_document(template_bytes: bytes) -> object:
    try:
        return cast(object, yaml.safe_load(template_bytes.decode("utf-8")))
    except (UnicodeDecodeError, yaml.YAMLError) as exc:
        raise ConfigurationError("Prompt template YAML is invalid") from exc


def _render_stable_prefix(
    common: CommonPromptTemplate,
    role: RolePromptTemplate,
    tool_catalog_version: str,
) -> str:
    return "\n\n".join(
        (
            (
                f'<system_policy id="common@{common.version}">\n'
                f"{common.system_policy}\n</system_policy>"
            ),
            (
                f'<role_contract id="{role.role.value}@{role.version}">\n'
                f"{role.role_contract}\n</role_contract>"
            ),
            (
                f'<output_contract id="{role.role.value}@{role.version}">\n'
                f"{role.output_contract}\n</output_contract>"
            ),
            f'<tool_catalog version="{tool_catalog_version}" />',
        )
    )


def _prefix_material(
    common: CommonPromptTemplate,
    role: RolePromptTemplate,
    tool_catalog_version: str,
) -> JsonObject:
    return {
        "common": {
            "template_id": common.template_id,
            "version": common.version,
            "system_policy": common.system_policy,
        },
        "role": {
            "template_id": role.template_id,
            "version": role.version,
            "role_contract": role.role_contract,
            "output_contract": role.output_contract,
        },
        "schema_version": "1.0",
        "tool_catalog": {"version": tool_catalog_version},
    }


def _require_template_text(value: str, *, field: str) -> str:
    normalized = value.strip()
    if not normalized:
        raise ValueError(f"{field} must not be blank")
    return normalized

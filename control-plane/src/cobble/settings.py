"""Validated application settings loaded through a single store."""

import logging
import shutil
from collections.abc import Mapping
from ipaddress import ip_address
from pathlib import Path
from typing import Any, Literal, Self, cast

import yaml  # type: ignore[import-untyped]
from pydantic import BaseModel, ConfigDict, Field, ValidationError, field_validator, model_validator

from cobble.errors import ConfigurationError

_LOGGER = logging.getLogger(__name__)

MODEL_ONLY_PATCH = (
    Path(__file__).resolve().parents[3] / "harness" / "patches" / "cobble-model-only.yml"
)
DEFAULT_CONFIG_PATH = Path(__file__).resolve().parents[2] / "config" / "app.yaml"

_ENV_BINDINGS: dict[str, tuple[str, ...]] = {
    "COBBLE_SERVER_HOST": ("server", "host"),
    "COBBLE_SERVER_PORT": ("server", "port"),
    "COBBLE_SERVER_LOG_LEVEL": ("server", "log_level"),
    "COBBLE_SERVER_ACCESS_LOG": ("server", "access_log"),
    "COBBLE_SERVER_REQUIRE_IDEMPOTENCY_KEY": ("server", "require_idempotency_key"),
    "COBBLE_STORAGE_DATA_ROOT": ("storage", "data_root"),
    "COBBLE_STORAGE_SQLITE_PATH": ("storage", "sqlite_path"),
    "COBBLE_STORAGE_MIGRATIONS_PATH": ("storage", "migrations_path"),
    "COBBLE_STORAGE_BUSY_TIMEOUT_MS": ("storage", "busy_timeout_ms"),
    "COBBLE_STORAGE_ARTIFACT_READ_LIMIT_BYTES": (
        "storage",
        "artifact_read_limit_bytes",
    ),
    "COBBLE_STORAGE_ARTIFACT_INGEST_LIMIT_BYTES": (
        "storage",
        "artifact_ingest_limit_bytes",
    ),
    "COBBLE_STORAGE_CHUNK_MAX_CHARS": ("storage", "chunk_max_chars"),
    "COBBLE_STORAGE_SEARCH_DEFAULT_LIMIT": ("storage", "search_default_limit"),
    "COBBLE_STORAGE_SEARCH_MAX_LIMIT": ("storage", "search_max_limit"),
    "COBBLE_EVENTS_KEEPALIVE_SECONDS": ("events", "keepalive_seconds"),
    "COBBLE_EVENTS_RETRY_MS": ("events", "retry_ms"),
    "COBBLE_DEVICE_ADB_EXECUTABLE": ("device", "adb_executable"),
    "COBBLE_DEVICE_FRIDA_EXECUTABLE": ("device", "frida_executable"),
    "COBBLE_DEVICE_FRIDA_PS_EXECUTABLE": ("device", "frida_ps_executable"),
    "COBBLE_DEVICE_FRIDA_SERVER_PATH": ("device", "frida_server_path"),
    "COBBLE_DEVICE_FRIDA_TEMPLATES_PATH": ("device", "frida_templates_path"),
    "COBBLE_DEVICE_FRIDA_TEMPLATES_LOCK_PATH": (
        "device",
        "frida_templates_lock_path",
    ),
    "COBBLE_DEVICE_FRIDA_EXPECTED_VERSION": ("device", "frida_expected_version"),
    "COBBLE_DEVICE_FRIDA_SERVER_SHA256": ("device", "frida_server_sha256"),
    "COBBLE_DEVICE_DEFAULT_SERIAL": ("device", "default_serial"),
    "COBBLE_DEVICE_ADB_SERVER_HOST": ("device", "adb_server_host"),
    "COBBLE_DEVICE_ADB_SERVER_PORT": ("device", "adb_server_port"),
    "COBBLE_DEVICE_EMULATOR_HOST": ("device", "emulator_host"),
    "COBBLE_DEVICE_EMULATOR_PORT": ("device", "emulator_port"),
    "COBBLE_DEVICE_FRIDA_SERVER_PORT": ("device", "frida_server_port"),
    "COBBLE_DEVICE_FRIDA_SESSION_READY_SECONDS": (
        "device",
        "frida_session_ready_seconds",
    ),
    "COBBLE_DEVICE_FRIDA_SESSION_LEASE_SECONDS": (
        "device",
        "frida_session_lease_seconds",
    ),
    "COBBLE_DEVICE_FRIDA_JAVA_SMOKE_TIMEOUT_SECONDS": (
        "device",
        "frida_java_smoke_timeout_seconds",
    ),
    "COBBLE_REVERSE_JADX_EXECUTABLE": ("reverse", "jadx_executable"),
    "COBBLE_REVERSE_JADX_EXPECTED_VERSION": ("reverse", "jadx_expected_version"),
    "COBBLE_REVERSE_JADX_MAX_SOURCE_BYTES": ("reverse", "jadx_max_source_bytes"),
    "COBBLE_TOOLS_CATALOG_PATH": ("tools", "catalog_path"),
    "COBBLE_TOOLS_LOCK_PATH": ("tools", "lock_path"),
    "COBBLE_PROMPTS_TEMPLATES_PATH": ("prompts", "templates_path"),
    "COBBLE_PROMPTS_LOCK_PATH": ("prompts", "lock_path"),
    "COBBLE_CONTEXT_POLICY_PATH": ("context_policy", "policy_path"),
    "COBBLE_CONTEXT_POLICY_LOCK_PATH": ("context_policy", "lock_path"),
    "COBBLE_AUTOMATION_SHELL_ENABLED": ("automation", "shell", "enabled"),
    "COBBLE_AUTOMATION_SHELL_EXECUTABLE": ("automation", "shell", "executable"),
    "COBBLE_AUTOMATION_SHELL_MODE": ("automation", "shell", "mode"),
    "COBBLE_AUTOMATION_WEB_ENABLED": ("automation", "web", "enabled"),
    "COBBLE_AUTOMATION_WEB_ALLOW_PRIVATE": ("automation", "web", "allow_private"),
    "COBBLE_AUTOMATION_WEB_ALLOW_PUBLIC": ("automation", "web", "allow_public"),
    "COBBLE_AUTOMATION_SUBAGENT_ENABLED": ("automation", "subagent", "enabled"),
    "COBBLE_HARNESS_ENABLED": ("harness", "enabled"),
    "COBBLE_HARNESS_MODE": ("harness", "mode"),
    "COBBLE_HARNESS_PROFILE": ("harness", "profile"),
    "COBBLE_HARNESS_PROMPT_STATE_PATCH": ("harness", "prompt_state_patch"),
    "COBBLE_HARNESS_DSH_HOME": ("harness", "dsh_home"),
    "COBBLE_HARNESS_WORKSPACE": ("harness", "workspace"),
    "COBBLE_HARNESS_PROVIDER": ("harness", "provider"),
    "COBBLE_HARNESS_MODEL": ("harness", "model"),
    "COBBLE_HARNESS_REASONING_EFFORT": ("harness", "reasoning_effort"),
    "COBBLE_HARNESS_MAX_TOKENS": ("harness", "max_tokens"),
    "COBBLE_HARNESS_INITIALIZE_TIMEOUT_SECONDS": (
        "harness",
        "initialize_timeout_seconds",
    ),
    "COBBLE_HARNESS_REQUEST_TIMEOUT_SECONDS": ("harness", "request_timeout_seconds"),
    "COBBLE_HARNESS_SHUTDOWN_TIMEOUT_SECONDS": ("harness", "shutdown_timeout_seconds"),
}


class ServerSettings(BaseModel):
    """Loopback-only HTTP listener settings."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    host: str
    port: int = Field(ge=1, le=65535)
    log_level: str
    access_log: bool
    # Production requires an Idempotency-Key on every fact-creating mutation.
    # Local development may relax it; the checked-in default stays strict.
    require_idempotency_key: bool = True

    @field_validator("host")
    @classmethod
    def validate_loopback_host(cls, value: str) -> str:
        """Reject non-loopback P0 listeners."""

        try:
            address = ip_address(value)
        except ValueError as exc:
            raise ValueError("host must be a loopback IP address") from exc
        if not address.is_loopback:
            raise ValueError("host must be a loopback IP address")
        return value

    @field_validator("log_level")
    @classmethod
    def validate_log_level(cls, value: str) -> str:
        """Allow only standard local log levels."""

        if value not in {"critical", "error", "warning", "info", "debug", "trace"}:
            raise ValueError("unsupported server log_level")
        return value


class StorageSettings(BaseModel):
    """SQLite and migration paths after resolution."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    data_root: Path
    sqlite_path: Path
    migrations_path: Path
    busy_timeout_ms: int = Field(ge=1, le=60_000)
    artifact_read_limit_bytes: int = Field(ge=1024, le=64 * 1024 * 1024)
    artifact_ingest_limit_bytes: int = Field(ge=1024, le=512 * 1024 * 1024)
    chunk_max_chars: int = Field(ge=256, le=65_536)
    search_default_limit: int = Field(ge=1, le=100)
    search_max_limit: int = Field(ge=1, le=500)

    @model_validator(mode="after")
    def validate_search_limits(self) -> Self:
        """Keep the default within the configured hard limit."""

        if self.search_default_limit > self.search_max_limit:
            raise ValueError("search_default_limit must not exceed search_max_limit")
        return self


class EventStreamSettings(BaseModel):
    """Bounded task event streaming settings."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    keepalive_seconds: int = Field(ge=1, le=300)
    retry_ms: int = Field(ge=250, le=60_000)


class DeviceSettings(BaseModel):
    """Local Android and Frida toolchain settings after resolution."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    adb_executable: Path | None = None
    frida_executable: Path | None = None
    frida_ps_executable: Path | None = None
    frida_server_path: Path | None = None
    frida_templates_path: Path
    frida_templates_lock_path: Path
    frida_expected_version: str = Field(min_length=1, max_length=64)
    frida_server_sha256: str | None = Field(
        default=None,
        pattern=r"^[0-9a-f]{64}$",
    )
    default_serial: str | None = Field(
        default=None,
        pattern=r"^[A-Za-z0-9._:-]{1,128}$",
    )
    adb_server_host: str
    adb_server_port: int = Field(ge=1, le=65535)
    emulator_host: str
    emulator_port: int = Field(ge=1, le=65535)
    frida_server_port: int = Field(ge=1, le=65535)
    frida_session_ready_seconds: float = Field(gt=0, le=30)
    frida_session_lease_seconds: int = Field(ge=60, le=86_400)
    frida_java_smoke_timeout_seconds: float = Field(gt=0, le=60)

    @field_validator("adb_server_host", "emulator_host")
    @classmethod
    def validate_loopback_host(cls, value: str) -> str:
        """Require local tool endpoints to remain loopback-only."""

        try:
            address = ip_address(value)
        except ValueError as exc:
            raise ValueError("device hosts must be loopback IP addresses") from exc
        if not address.is_loopback:
            raise ValueError("device hosts must be loopback IP addresses")
        return value


class ToolsSettings(BaseModel):
    """Tool catalog and lock paths after resolution."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    catalog_path: Path
    lock_path: Path


class ReverseSettings(BaseModel):
    """Local static-analysis tool settings after path resolution."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    jadx_executable: Path | None = None
    jadx_expected_version: str = Field(min_length=1, max_length=64)
    jadx_max_source_bytes: int = Field(ge=1024, le=16 * 1024 * 1024)


class PromptsSettings(BaseModel):
    """Versioned Prompt template and lock paths after resolution."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    templates_path: Path
    lock_path: Path


class ContextPolicySettings(BaseModel):
    """Seed Context Policy and lock paths after resolution."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    policy_path: Path
    lock_path: Path


class ShellSettings(BaseModel):
    """Governed non-interactive shell execution settings."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    enabled: bool = True
    executable: Path | None = None
    mode: Literal["posix", "powershell"] = "posix"
    max_timeout_ms: int = Field(default=30_000, ge=100, le=300_000)


class WebSettings(BaseModel):
    """Bounded HTTP analysis settings for authorized CTF targets."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    enabled: bool = True
    allow_private: bool = True
    allow_public: bool = False
    max_response_bytes: int = Field(default=1_048_576, ge=1024, le=8_388_608)
    max_redirects: int = Field(default=5, ge=0, le=10)


class SubagentSettings(BaseModel):
    """Native child-task planning limits."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    enabled: bool = True
    max_concurrent: int = Field(default=4, ge=1, le=32)
    default_budget_tokens: int = Field(default=20_000, ge=1_000, le=1_000_000)


class AutomationSettings(BaseModel):
    """Native automation capabilities that do not require DSH or pi-ai."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    shell: ShellSettings = Field(default_factory=ShellSettings)
    web: WebSettings = Field(default_factory=WebSettings)
    subagent: SubagentSettings = Field(default_factory=SubagentSettings)


class HarnessSettings(BaseModel):
    """Managed DSH runtime launch and model selection."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    enabled: bool
    mode: Literal["diagnostic", "agent"]
    profile: str = Field(min_length=1, max_length=64)
    patches: tuple[Path, ...]
    prompt_state_patch: Path | None = None
    dsh_home: Path
    workspace: Path
    provider: str = Field(min_length=1, max_length=128)
    model: str = Field(min_length=1, max_length=256)
    reasoning_effort: str | None = Field(default=None, max_length=32)
    max_tokens: int | None = Field(default=None, ge=1, le=1_000_000)
    initialize_timeout_seconds: float = Field(gt=0, le=300)
    request_timeout_seconds: float | None = Field(default=None, gt=0, le=3600)
    shutdown_timeout_seconds: float = Field(gt=0, le=60)

    @property
    def effective_patches(self) -> tuple[Path, ...]:
        """Apply mandatory model-only policy and optional Prompt state in Agent mode."""

        if self.mode == "agent":
            patches = (*self.patches, MODEL_ONLY_PATCH)
            if self.prompt_state_patch is not None:
                return (*patches, self.prompt_state_patch)
            return patches
        return self.patches


class AppSettings(BaseModel):
    """Top-level immutable settings object."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    schema_version: str
    server: ServerSettings
    storage: StorageSettings
    events: EventStreamSettings
    device: DeviceSettings
    reverse: ReverseSettings
    tools: ToolsSettings
    prompts: PromptsSettings
    context_policy: ContextPolicySettings
    automation: AutomationSettings = Field(default_factory=AutomationSettings)
    harness: HarnessSettings

    @field_validator("schema_version")
    @classmethod
    def validate_schema_version(cls, value: str) -> str:
        """Reject unknown top-level configuration formats."""

        if value != "1.0":
            raise ValueError("unsupported settings schema_version")
        return value


class SettingsStore:
    """Validated configuration with explicit typed getters."""

    def __init__(self, settings: AppSettings, config_file: Path) -> None:
        self._settings = settings
        self._config_file = config_file

    @property
    def config_file(self) -> Path:
        """Return the configuration file used for this store."""

        return self._config_file

    @classmethod
    def load(
        cls,
        config_file: Path | None = None,
        *,
        environ: Mapping[str, str] | None = None,
    ) -> SettingsStore:
        """Load YAML and apply the explicitly supported environment overrides."""

        environment = environ if environ is not None else _process_environment()
        selected_file = _select_config_file(config_file, environment)
        raw_settings = _load_yaml(selected_file)
        merged_settings = _apply_environment(raw_settings, environment)
        try:
            settings = AppSettings.model_validate(merged_settings)
        except ValidationError as exc:
            raise ConfigurationError(
                "Application configuration is invalid",
                hint="Check schema_version, loopback host, port, and storage paths",
            ) from exc
        resolved = _resolve_paths(settings, selected_file.parent)
        return cls(resolved, selected_file.resolve())

    def get_app(self) -> AppSettings:
        """Return the complete immutable settings object."""

        return self._settings

    def get_server(self) -> ServerSettings:
        """Return validated server settings."""

        return self._settings.server

    def get_storage(self) -> StorageSettings:
        """Return resolved storage settings."""

        return self._settings.storage

    def get_events(self) -> EventStreamSettings:
        """Return task event streaming settings."""

        return self._settings.events

    def get_device(self) -> DeviceSettings:
        """Return resolved Android and Frida tool settings."""

        return self._settings.device

    def get_reverse(self) -> ReverseSettings:
        """Return resolved static-analysis tool settings."""

        return self._settings.reverse

    def get_tools(self) -> ToolsSettings:
        """Return resolved tool catalog settings."""

        return self._settings.tools

    def get_prompts(self) -> PromptsSettings:
        """Return resolved Prompt template settings."""

        return self._settings.prompts

    def get_context_policy(self) -> ContextPolicySettings:
        """Return resolved Context Policy settings."""

        return self._settings.context_policy

    def get_automation(self) -> AutomationSettings:
        """Return native shell, web, and subagent settings."""

        return self._settings.automation

    def get_harness(self) -> HarnessSettings:
        """Return optional external DSH runtime settings."""

        return self._settings.harness


def _process_environment() -> Mapping[str, str]:
    import os

    return os.environ


def _select_config_file(config_file: Path | None, environ: Mapping[str, str]) -> Path:
    if config_file is not None:
        selected = config_file
    elif config_file_value := environ.get("COBBLE_CONFIG_FILE"):
        selected = Path(config_file_value)
    elif legacy_config_file := environ.get("CAIRNRE_CONFIG_FILE"):
        _LOGGER.warning(
            "environment variable CAIRNRE_CONFIG_FILE is deprecated; use COBBLE_CONFIG_FILE"
        )
        selected = Path(legacy_config_file)
    else:
        selected = DEFAULT_CONFIG_PATH
    if not selected.is_file():
        raise ConfigurationError(
            "Application configuration file was not found",
            hint="Set COBBLE_CONFIG_FILE or create backend/config/app.yaml",
        )
    return selected.resolve()


def _load_yaml(config_file: Path) -> dict[str, Any]:
    try:
        loaded = cast(object, yaml.safe_load(config_file.read_text(encoding="utf-8")))
    except (OSError, yaml.YAMLError) as exc:
        raise ConfigurationError(
            "Application configuration could not be read",
            hint="Verify the YAML file permissions and syntax",
        ) from exc
    if not isinstance(loaded, dict):
        raise ConfigurationError(
            "Application configuration must be a mapping",
            hint="Use the checked-in app.yaml structure",
        )
    return {str(key): value for key, value in loaded.items()}


def _apply_environment(
    raw_settings: dict[str, Any],
    environ: Mapping[str, str],
) -> dict[str, Any]:
    merged = _deep_copy_mapping(raw_settings)
    for environment_name, path in _ENV_BINDINGS.items():
        legacy_name = f"CAIRNRE_{environment_name.removeprefix('COBBLE_')}"
        current = environ.get(environment_name)
        legacy = environ.get(legacy_name)
        if current is not None:
            if legacy is not None and legacy != current:
                _LOGGER.warning(
                    "both %s and deprecated %s are set; %s wins",
                    environment_name,
                    legacy_name,
                    environment_name,
                )
            _set_nested(merged, path, current)
        elif legacy is not None:
            _LOGGER.warning(
                "environment variable %s is deprecated; use %s",
                legacy_name,
                environment_name,
            )
            _set_nested(merged, path, legacy)
    return merged


def _deep_copy_mapping(value: dict[str, Any]) -> dict[str, Any]:
    copied: dict[str, Any] = {}
    for key, item in value.items():
        if isinstance(item, dict):
            copied[key] = _deep_copy_mapping(cast(dict[str, Any], item))
        else:
            copied[key] = item
    return copied


def _set_nested(target: dict[str, Any], path: tuple[str, ...], value: str) -> None:
    current = target
    for part in path[:-1]:
        nested = current.get(part)
        if not isinstance(nested, dict):
            nested = {}
            current[part] = nested
        current = cast(dict[str, Any], nested)
    current[path[-1]] = value


def _resolve_paths(settings: AppSettings, config_directory: Path) -> AppSettings:
    storage = settings.storage
    data_root = _resolve_path(config_directory, storage.data_root)
    sqlite_path = _resolve_path(config_directory, storage.sqlite_path)
    migrations_path = _resolve_path(config_directory, storage.migrations_path)
    # ADR-0032: a fresh install uses cobble.sqlite3. If only the Cairn-era file
    # exists, keep reading it and warn instead of silently opening an empty DB.
    if sqlite_path.name == "cobble.sqlite3" and not sqlite_path.exists():
        legacy = sqlite_path.with_name("cairnre.sqlite3")
        if legacy.is_file():
            _LOGGER.warning(
                "legacy SQLite database %s found; using it. Copy it to %s after backing up",
                legacy,
                sqlite_path,
            )
            sqlite_path = legacy
    if not sqlite_path.is_relative_to(data_root):
        raise ConfigurationError(
            "SQLite path must be inside the configured data root",
            hint="Set storage.sqlite_path below storage.data_root",
        )
    resolved_storage = storage.model_copy(
        update={
            "data_root": data_root,
            "sqlite_path": sqlite_path,
            "migrations_path": migrations_path,
        }
    )
    device = settings.device
    resolved_device = device.model_copy(
        update={
            "adb_executable": _resolve_optional_executable(
                config_directory,
                device.adb_executable,
            ),
            "frida_executable": _resolve_optional_executable(
                config_directory,
                device.frida_executable,
            ),
            "frida_ps_executable": _resolve_optional_executable(
                config_directory,
                device.frida_ps_executable,
            ),
            "frida_server_path": (
                None
                if device.frida_server_path is None
                else _resolve_path(config_directory, device.frida_server_path)
            ),
            "frida_templates_path": _resolve_path(
                config_directory,
                device.frida_templates_path,
            ),
            "frida_templates_lock_path": _resolve_path(
                config_directory,
                device.frida_templates_lock_path,
            ),
        }
    )
    reverse = settings.reverse
    resolved_reverse = reverse.model_copy(
        update={
            "jadx_executable": _resolve_optional_executable(
                config_directory,
                reverse.jadx_executable,
            ),
        }
    )
    tools = settings.tools
    catalog_path = _resolve_path(config_directory, tools.catalog_path)
    lock_path = _resolve_path(config_directory, tools.lock_path)
    if not catalog_path.is_file() or not lock_path.is_file():
        raise ConfigurationError(
            "Tool catalog or lock file was not found",
            hint="Check the tools section in app.yaml",
        )
    resolved_tools = tools.model_copy(
        update={
            "catalog_path": catalog_path,
            "lock_path": lock_path,
        }
    )
    prompts = settings.prompts
    templates_path = _resolve_path(config_directory, prompts.templates_path)
    prompts_lock_path = _resolve_path(config_directory, prompts.lock_path)
    if not templates_path.is_dir() or not prompts_lock_path.is_file():
        raise ConfigurationError(
            "Prompt templates or lock file was not found",
            hint="Check the prompts section in app.yaml",
        )
    resolved_prompts = prompts.model_copy(
        update={
            "templates_path": templates_path,
            "lock_path": prompts_lock_path,
        }
    )
    context_policy = settings.context_policy
    context_policy_path = _resolve_path(config_directory, context_policy.policy_path)
    context_policy_lock_path = _resolve_path(config_directory, context_policy.lock_path)
    if not context_policy_path.is_file() or not context_policy_lock_path.is_file():
        raise ConfigurationError(
            "Context Policy or lock file was not found",
            hint="Check the context_policy section in app.yaml",
        )
    resolved_context_policy = context_policy.model_copy(
        update={
            "policy_path": context_policy_path,
            "lock_path": context_policy_lock_path,
        }
    )
    automation = settings.automation
    shell = automation.shell
    resolved_automation = automation.model_copy(
        update={
            "shell": shell.model_copy(
                update={
                    "executable": _resolve_optional_executable(
                        config_directory,
                        shell.executable,
                    )
                }
            )
        }
    )
    harness = settings.harness
    prompt_state_patch = (
        None
        if harness.prompt_state_patch is None
        else _resolve_path(config_directory, harness.prompt_state_patch)
    )
    resolved_harness = harness.model_copy(
        update={
            "patches": tuple(_resolve_path(config_directory, patch) for patch in harness.patches),
            "prompt_state_patch": prompt_state_patch,
            "dsh_home": _resolve_path(config_directory, harness.dsh_home),
            "workspace": _resolve_path(config_directory, harness.workspace),
        }
    )
    if resolved_harness.enabled:
        if not resolved_harness.workspace.is_dir() or not resolved_harness.dsh_home.is_dir():
            raise ConfigurationError(
                "Harness workspace or DSH home was not found",
                hint="Run scripts/dsh-profiles.ps1 -Install before starting the harness",
            )
        if any(not patch.is_file() for patch in resolved_harness.patches):
            raise ConfigurationError(
                "Harness patch file was not found",
                hint="Check the harness patches list in app.yaml",
            )
        if resolved_harness.mode == "agent" and prompt_state_patch is None:
            raise ConfigurationError(
                "Agent harness mode requires a Prompt state patch",
                hint="Set harness.prompt_state_patch in app.yaml",
            )
        if prompt_state_patch is not None and not prompt_state_patch.is_file():
            raise ConfigurationError(
                "Harness Prompt state patch file was not found",
                hint="Check harness.prompt_state_patch in app.yaml",
            )
    return settings.model_copy(
        update={
            "storage": resolved_storage,
            "device": resolved_device,
            "reverse": resolved_reverse,
            "tools": resolved_tools,
            "prompts": resolved_prompts,
            "context_policy": resolved_context_policy,
            "automation": resolved_automation,
            "harness": resolved_harness,
        }
    )


def _resolve_path(config_directory: Path, value: Path) -> Path:
    candidate = value if value.is_absolute() else config_directory / value
    return candidate.resolve()


def _resolve_optional_executable(
    config_directory: Path,
    value: Path | None,
) -> Path | None:
    if value is None:
        return None
    if value.is_absolute():
        return value.resolve()
    if len(value.parts) == 1:
        located = shutil.which(str(value))
        return None if located is None else Path(located).resolve()
    return _resolve_path(config_directory, value)

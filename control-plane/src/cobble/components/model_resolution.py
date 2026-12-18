"""Explicit ModelProfile resolution and wire-format mapping.

A ModelProfile is configuration data with implicit defaults. Execution paths
must not each read those defaults on their own: this module resolves one
explicit effective model document and the matching transport mapping for both
the DSH harness path and the Cobble core gateway path.
"""

from __future__ import annotations

from collections.abc import Mapping, Sequence
from dataclasses import dataclass, field
from typing import Literal, cast

from pydantic import JsonValue

from cobble.components.configuration import ConfigurationRecord
from cobble.errors import InvalidRequestError
from cobble.storage.json_values import JsonObject

ModelFormat = Literal["openai", "anthropic", "openai-responses"]

DEFAULT_MODEL_FIELDS: dict[str, object] = {
    "provider": "",
    "format": "openai",
    "base_url": "",
    "model": "",
    "context_window": 32768,
    "max_tokens": 4096,
    "reasoning_effort": None,
    "thinking_type": "enabled",
    "request_timeout_seconds": 600.0,
    "idle_timeout_seconds": 60.0,
    "max_retries": 0,
    "rate_limit_per_minute": None,
    "rate_per_second": None,
    "proxy": None,
}

OVERRIDE_FIELDS: tuple[str, ...] = (
    "provider",
    "format",
    "base_url",
    "model",
    "context_window",
    "max_tokens",
    "reasoning_effort",
    "thinking_type",
    "request_timeout_seconds",
    "idle_timeout_seconds",
    "max_retries",
    "rate_limit_per_minute",
    "rate_per_second",
    "proxy",
)


@dataclass(frozen=True, slots=True)
class FormatSpec:
    """One wire format's transport facts for both execution paths."""

    name: ModelFormat
    gateway_path: str
    auth_scheme: str
    dsh_provider: str
    dsh_api: str
    env_api_key: str
    env_base_url: str
    anthropic_version: str | None = None


FORMAT_SPECS: dict[str, FormatSpec] = {
    "openai": FormatSpec(
        name="openai",
        gateway_path="/chat/completions",
        auth_scheme="bearer",
        dsh_provider="cobble-openai",
        dsh_api="openai-completions",
        env_api_key="OPENAI_API_KEY",
        env_base_url="OPENAI_BASE_URL",
    ),
    "anthropic": FormatSpec(
        name="anthropic",
        gateway_path="/messages",
        auth_scheme="anthropic-x-api-key",
        dsh_provider="cobble-anthropic",
        dsh_api="anthropic-messages",
        env_api_key="ANTHROPIC_API_KEY",
        env_base_url="ANTHROPIC_BASE_URL",
        anthropic_version="2023-06-01",
    ),
    "openai-responses": FormatSpec(
        name="openai-responses",
        gateway_path="/responses",
        auth_scheme="bearer",
        dsh_provider="cobble-openai-responses",
        dsh_api="openai-responses",
        env_api_key="OPENAI_API_KEY",
        env_base_url="OPENAI_BASE_URL",
    ),
}


@dataclass(frozen=True, slots=True)
class ResolvedModel:
    """One effective model document plus the origin of every field."""

    profile_id: str
    profile_source: str
    fields: JsonObject
    sources: dict[str, str]
    api_key: str | None = field(default=None, repr=False)

    @property
    def format(self) -> ModelFormat:
        return cast("ModelFormat", str(self.fields["format"]))

    @property
    def provider(self) -> str:
        return str(self.fields["provider"])

    @property
    def base_url(self) -> str:
        return str(self.fields["base_url"])

    @property
    def model(self) -> str:
        return str(self.fields["model"])

    @property
    def max_tokens(self) -> int:
        value = self.fields["max_tokens"]
        return int(value) if isinstance(value, int | float) else 4096

    @property
    def request_timeout_seconds(self) -> float:
        value = self.fields["request_timeout_seconds"]
        return float(value) if isinstance(value, int | float) else 600.0

    @property
    def runtime_reasoning_effort(self) -> str | None:
        if self.fields.get("thinking_type") == "disabled":
            return None
        value = self.fields.get("reasoning_effort")
        return value if isinstance(value, str) and value else None

    @property
    def spec(self) -> FormatSpec:
        return format_spec(self.format)

    def public_document(self) -> dict[str, object]:
        """Serialize without any write-only secret."""

        return {
            "profile_id": self.profile_id,
            "profile_source": self.profile_source,
            "effective": dict(self.fields),
            "source": dict(self.sources),
            "mapping": {
                "gateway_path": self.spec.gateway_path,
                "auth_scheme": self.spec.auth_scheme,
                "dsh_provider": self.spec.dsh_provider,
                "dsh_api": self.spec.dsh_api,
                "env_api_key": self.spec.env_api_key,
                "env_base_url": self.spec.env_base_url,
            },
        }


def format_spec(name: str) -> FormatSpec:
    spec = FORMAT_SPECS.get(name)
    if spec is None:
        raise InvalidRequestError(
            code="model.format_unsupported",
            message=f"ModelProfile format {name!r} is not supported",
            hint="Use openai, anthropic or openai-responses",
        )
    return spec


def dsh_provider_environment(model: ResolvedModel) -> dict[str, str]:
    """Environment consumed by the DSH format-provider patch.

    The provider alias is chosen by format; the base URL and key are explicit
    values from the resolved profile, never ambient defaults.
    """

    environment: dict[str, str] = {"COBBLE_MODEL_FORMAT": model.format}
    if model.api_key:
        environment["COBBLE_MODEL_API_KEY"] = model.api_key
    if model.base_url:
        environment["COBBLE_MODEL_BASE_URL"] = model.base_url
    environment["COBBLE_MODEL"] = model.model
    return environment


def resolve_profile(
    profile: ConfigurationRecord,
    *,
    profile_source: str = "model_profile",
    overrides: Sequence[tuple[str, Mapping[str, object]]] = (),
) -> ResolvedModel:
    """Resolve one profile plus ordered (highest priority first) field overrides."""

    fields: JsonObject = {}
    sources: dict[str, str] = {}
    for name, default in DEFAULT_MODEL_FIELDS.items():
        raw = profile.config.get(name, default)
        fields[name] = _json_scalar(raw, default)
        sources[name] = profile_source
    for layer, override in overrides:
        for name in OVERRIDE_FIELDS:
            if name not in override:
                continue
            value = override[name]
            if value is None:
                continue
            if sources[name] != profile_source:
                continue
            fields[name] = _json_scalar(value, DEFAULT_MODEL_FIELDS[name])
            sources[name] = layer
    format_spec(str(fields["format"]))
    if fields.get("thinking_type") not in {"enabled", "disabled"}:
        raise InvalidRequestError(
            code="model.thinking_type_invalid",
            message="ModelProfile thinking_type must be enabled or disabled",
        )
    if not isinstance(fields.get("provider"), str) or not str(fields["provider"]).strip():
        raise InvalidRequestError(
            code="model.provider_required",
            message="Resolved model is missing its provider",
        )
    if not isinstance(fields.get("base_url"), str) or not str(fields["base_url"]).strip():
        raise InvalidRequestError(
            code="model.base_url_required",
            message="Resolved model is missing its base_url",
        )
    if not isinstance(fields.get("model"), str) or not str(fields["model"]).strip():
        raise InvalidRequestError(
            code="model.model_required",
            message="Resolved model is missing its model id",
        )
    api_key_value = profile.secrets.get("api_key")
    api_key = api_key_value if isinstance(api_key_value, str) and api_key_value else None
    return ResolvedModel(
        profile_id=profile.id,
        profile_source=profile_source,
        fields=fields,
        sources=sources,
        api_key=api_key,
    )


def _json_scalar(value: object, default: object) -> JsonValue:
    if isinstance(value, str | int | float | bool) or value is None:
        return value
    if isinstance(value, list):
        return [
            cast("JsonValue", item)
            for item in value
            if isinstance(item, str | int | float | bool | None)
        ]
    if isinstance(value, dict):
        return {
            str(key): item
            for key, item in value.items()
            if isinstance(item, str | int | float | bool | None)
        }
    return cast("JsonValue", default)

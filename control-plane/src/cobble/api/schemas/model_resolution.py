"""HTTP contracts for layered model resolution and partial overrides."""

from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, JsonValue, model_validator

ModelOverrideScope = Literal["task", "session"]


class ModelOverrideRequest(BaseModel):
    """Partial model fields stored at one task or session layer."""

    model_config = ConfigDict(extra="forbid")

    model_profile_id: str | None = Field(default=None, min_length=1, max_length=128)
    provider: str | None = Field(default=None, min_length=1, max_length=128)
    format: Literal["openai", "anthropic", "openai-responses"] | None = None
    base_url: str | None = Field(default=None, min_length=1, max_length=2048)
    model: str | None = Field(default=None, min_length=1, max_length=256)
    context_window: int | None = Field(default=None, ge=1024, le=10_000_000)
    max_tokens: int | None = Field(default=None, ge=1, le=1_000_000)
    reasoning_effort: str | None = Field(default=None, max_length=32)
    thinking_type: Literal["disabled", "enabled"] | None = None
    request_timeout_seconds: float | None = Field(default=None, gt=0, le=3600)
    idle_timeout_seconds: float | None = Field(default=None, gt=0, le=3600)
    max_retries: int | None = Field(default=None, ge=0, le=10)
    rate_limit_per_minute: int | None = Field(default=None, ge=1, le=100_000)
    rate_per_second: int | None = Field(default=None, ge=1, le=100_000)
    proxy: str | None = Field(default=None, max_length=2048)

    @model_validator(mode="after")
    def validate_non_empty(self) -> ModelOverrideRequest:
        if not any(value is not None for value in self.__dict__.values()):
            raise ValueError("model override must set at least one field")
        return self

    def overrides(self) -> dict[str, JsonValue]:
        return {
            str(key): value
            for key, value in self.model_dump(exclude_unset=True, exclude_none=True).items()
        }


class ModelOverrideResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    scope_type: ModelOverrideScope
    scope_id: str
    overrides: dict[str, JsonValue]
    created_at: str
    updated_at: str


class ModelResolutionResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    environment: str
    project_id: str | None
    task_id: str | None
    session_id: str | None
    agent_profile_id: str | None
    profile_id: str
    profile_source: str
    effective: dict[str, JsonValue]
    source: dict[str, str]
    mapping: dict[str, str]
    layers: dict[str, dict[str, JsonValue]]

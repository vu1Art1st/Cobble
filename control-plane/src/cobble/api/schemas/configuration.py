"""Configuration resource HTTP contracts with write-only credentials."""

from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, SecretStr, model_validator

Environment = Literal["production", "test"]
Scope = Literal["global", "project"]


class _ResourceBase(BaseModel):
    model_config = ConfigDict(extra="forbid")

    name: str = Field(min_length=1, max_length=120)
    enabled: bool = True
    scope: Scope = "global"
    project_id: str | None = None
    environment: Environment = "production"

    @model_validator(mode="after")
    def validate_scope(self) -> _ResourceBase:
        if self.scope == "global" and self.project_id is not None:
            raise ValueError("global resources cannot set project_id")
        if self.scope == "project" and not self.project_id:
            raise ValueError("project resources require project_id")
        return self


class ModelProfileCreate(_ResourceBase):
    provider: str = Field(min_length=1, max_length=128)
    format: Literal["openai", "anthropic", "openai-responses"] = "openai"
    base_url: str = Field(min_length=1, max_length=2048)
    model: str = Field(min_length=1, max_length=256)
    context_window: int = Field(default=32768, ge=1024, le=10_000_000)
    max_tokens: int = Field(default=4096, ge=1, le=1_000_000)
    reasoning_effort: str | None = Field(default=None, max_length=32)
    thinking_type: Literal["disabled", "enabled"] = "enabled"
    request_timeout_seconds: float = Field(default=600, gt=0, le=3600)
    idle_timeout_seconds: float = Field(default=60, gt=0, le=3600)
    max_retries: int = Field(default=0, ge=0, le=10)
    rate_limit_per_minute: int | None = Field(default=None, ge=1, le=100_000)
    rate_per_second: int | None = Field(default=None, ge=1, le=100_000)
    proxy: str | None = Field(default=None, max_length=2048)
    is_default: bool = False
    api_key: SecretStr | None = None


class ModelProfileUpdate(BaseModel):
    model_config = ConfigDict(extra="forbid")

    name: str | None = Field(default=None, min_length=1, max_length=120)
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
    is_default: bool | None = None
    enabled: bool | None = None
    api_key: SecretStr | None = None


class ModelProfileResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    kind: Literal["model_profile"]
    name: str
    provider: str
    format: str
    base_url: str
    model: str
    context_window: int
    max_tokens: int
    reasoning_effort: str | None
    thinking_type: str
    request_timeout_seconds: float
    idle_timeout_seconds: float
    max_retries: int
    rate_limit_per_minute: int | None
    rate_per_second: int | None
    proxy: str | None
    is_default: bool = False
    enabled: bool
    scope: str
    project_id: str | None
    environment: str
    revision: int
    status: Literal["unknown", "healthy", "degraded", "failing"] = "unknown"
    last_error: str | None = None
    checked_at: str | None = None
    latency_ms: int | None = None
    cooldown_until: str | None = None
    credential_configured: bool
    credential_hint: str | None
    created_at: str
    updated_at: str


class McpServerCreate(_ResourceBase):
    transport: Literal["stdio", "http", "sse"]
    command: list[str] | None = None
    url: str | None = Field(default=None, max_length=2048)
    headers: dict[str, str] = Field(default_factory=dict)
    env: dict[str, str] = Field(default_factory=dict)
    timeout_seconds: float = Field(default=30, gt=0, le=600)
    max_concurrency: int = Field(default=4, ge=1, le=128)
    failure_threshold: int = Field(default=5, ge=1, le=100)
    cooldown_seconds: float = Field(default=30, gt=0, le=3600)

    @model_validator(mode="after")
    def validate_transport(self) -> McpServerCreate:
        if self.transport == "stdio" and not self.command:
            raise ValueError("stdio MCP servers require command")
        if self.transport in {"http", "sse"} and not self.url:
            raise ValueError("http/sse MCP servers require url")
        return self


class McpServerUpdate(BaseModel):
    model_config = ConfigDict(extra="forbid")

    name: str | None = Field(default=None, min_length=1, max_length=120)
    transport: Literal["stdio", "http", "sse"] | None = None
    command: list[str] | None = None
    url: str | None = Field(default=None, max_length=2048)
    headers: dict[str, str] | None = None
    env: dict[str, str] | None = None
    timeout_seconds: float | None = Field(default=None, gt=0, le=600)
    max_concurrency: int | None = Field(default=None, ge=1, le=128)
    failure_threshold: int | None = Field(default=None, ge=1, le=100)
    cooldown_seconds: float | None = Field(default=None, gt=0, le=3600)
    enabled: bool | None = None


class McpServerResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    kind: Literal["mcp_server"]
    name: str
    transport: str
    command_configured: bool
    url: str | None
    header_names: list[str]
    environment_key_names: list[str]
    timeout_seconds: float
    max_concurrency: int
    failure_threshold: int
    cooldown_seconds: float
    enabled: bool
    scope: str
    project_id: str | None
    environment: str
    revision: int
    status: Literal["unknown", "healthy", "degraded", "failing"] = "unknown"
    last_error: str | None = None
    checked_at: str | None = None
    latency_ms: int | None = None
    cooldown_until: str | None = None
    created_at: str
    updated_at: str


class AgentProfileCreate(_ResourceBase):
    role: str = Field(min_length=1, max_length=64)
    system_prompt: str = Field(min_length=1, max_length=100_000)
    model_profile_id: str = Field(min_length=1, max_length=128)
    tool_allowlist: list[str] = Field(default_factory=list, max_length=256)
    budget_tokens: int = Field(default=20_000, ge=1, le=10_000_000)
    timeout_seconds: float = Field(default=600, gt=0, le=3600)
    max_concurrency: int = Field(default=1, ge=1, le=64)
    max_children: int = Field(default=0, ge=0, le=64)
    permission_mode: Literal["read_only", "executable"] = "read_only"
    output_schema: dict[str, object] | None = None


class AgentProfileUpdate(BaseModel):
    model_config = ConfigDict(extra="forbid")

    name: str | None = Field(default=None, min_length=1, max_length=120)
    role: str | None = Field(default=None, min_length=1, max_length=64)
    system_prompt: str | None = Field(default=None, min_length=1, max_length=100_000)
    model_profile_id: str | None = Field(default=None, min_length=1, max_length=128)
    tool_allowlist: list[str] | None = Field(default=None, max_length=256)
    budget_tokens: int | None = Field(default=None, ge=1, le=10_000_000)
    timeout_seconds: float | None = Field(default=None, gt=0, le=3600)
    max_concurrency: int | None = Field(default=None, ge=1, le=64)
    max_children: int | None = Field(default=None, ge=0, le=64)
    permission_mode: Literal["read_only", "executable"] | None = None
    output_schema: dict[str, object] | None = None
    enabled: bool | None = None


class AgentProfileResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    kind: Literal["agent_profile"]
    name: str
    role: str
    system_prompt: str
    model_profile_id: str
    tool_allowlist: list[str]
    budget_tokens: int
    timeout_seconds: float
    max_concurrency: int
    max_children: int
    permission_mode: str
    output_schema: dict[str, object] | None
    enabled: bool
    scope: str
    project_id: str | None
    environment: str
    revision: int
    created_at: str
    updated_at: str


class ConfigurationVersionResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    resource_id: str
    kind: str
    revision: int
    validation: dict[str, object]
    created_at: str


class ConfigurationVersionListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[ConfigurationVersionResponse]


class ConfigurationRollbackRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    revision: int = Field(ge=1)


class ModelListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[str]


class ConfigurationHealthResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    resource_id: str
    status: Literal["unknown", "healthy", "degraded", "failing"]
    last_error: str | None
    latency_ms: int | None
    checked_at: str | None
    check_kind: str | None
    cooldown_until: str | None = None


class ConfigurationValidationResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    valid: bool
    healthy: bool
    tools: list[dict[str, object]]
    errors: list[str]
    details: dict[str, object] = Field(default_factory=dict)

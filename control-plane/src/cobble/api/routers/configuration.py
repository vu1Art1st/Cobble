"""Legacy BFF ModelProfile reads; MCP/AgentProfile writes answer 410.

Core now owns model profiles, MCP servers and native Agent roles. The BFF
ModelProfile writes were removed in the legacy-cleanup pass; the read endpoints
below are kept only for old tasks/reports, diagnostics and the one-shot
``cobble.legacy_model_migrate`` compatibility window, and are marked legacy via
the ``Deprecation``/``Sunset`` headers in the security gateway.
"""

from typing import Annotated, Literal, NoReturn, cast

from fastapi import APIRouter, Depends, Header, Query, Response, status

from cobble.api.dependencies import get_configuration_service
from cobble.api.schemas.configuration import (
    AgentProfileCreate,
    AgentProfileResponse,
    AgentProfileUpdate,
    ConfigurationHealthResponse,
    ConfigurationRollbackRequest,
    ConfigurationValidationResponse,
    ConfigurationVersionListResponse,
    ConfigurationVersionResponse,
    McpServerCreate,
    McpServerResponse,
    McpServerUpdate,
    ModelListResponse,
    ModelProfileResponse,
)
from cobble.components.configuration import (
    ConfigurationRecord,
    ConfigurationService,
)
from cobble.errors import CobbleError, ErrorCategory
from cobble.storage.json_values import JsonObject

router = APIRouter(prefix="/api/v1/workbench", tags=["configuration"])


def _legacy_removed() -> NoReturn:
    """Legacy BFF MCP/AgentProfile writes were removed in phase 5.

    Core owns MCP servers and the four native Agent roles. Legacy rows remain
    readable for old tasks/reports and are migrated with
    ``cobble.legacy_mcp_migrate``. ModelProfile writes are removed in the
    security gateway before routing; this helper keeps the MCP/AgentProfile
    route definitions explicit for clients that probe them.
    """

    raise CobbleError(
        code="legacy.api_removed",
        category=ErrorCategory.invalid_request,
        message="旧 BFF 配置写接口已移除；请使用 core /api/v1/agent API 或一次性迁移命令",
        http_status=410,
        hint="Use /api/v1/agent/mcp/servers, /api/v1/agent/roles or /api/v1/agent/model-profiles.",
    )


@router.get("/model-profiles", response_model=list[ModelProfileResponse])
def list_model_profiles(
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
    environment: str = Query(default="production", pattern="^(production|test)$"),
) -> list[ModelProfileResponse]:
    return [
        _model_response(record, service)
        for record in service.list_for_kind(kind="model_profile", environment=environment)
    ]


@router.get("/model-profiles/{profile_id}", response_model=ModelProfileResponse)
def get_model_profile(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ModelProfileResponse:
    return _model_response(service.get(profile_id), service)


@router.get(
    "/model-profiles/{profile_id}/models",
    response_model=ModelListResponse,
)
def list_model_profile_models(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ModelListResponse:
    return ModelListResponse(items=list(service.list_models(profile_id)))


@router.get(
    "/model-profiles/{profile_id}/versions",
    response_model=ConfigurationVersionListResponse,
)
def list_model_profile_versions(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ConfigurationVersionListResponse:
    return _versions_response(service, profile_id)


@router.get(
    "/model-profiles/{profile_id}/health",
    response_model=ConfigurationHealthResponse,
)
def get_model_profile_health(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ConfigurationHealthResponse:
    health = service.health(profile_id)
    return ConfigurationHealthResponse(
        resource_id=profile_id,
        status=health.status,
        last_error=health.last_error,
        latency_ms=health.latency_ms,
        checked_at=health.checked_at,
        check_kind=health.check_kind,
        cooldown_until=health.cooldown_until,
    )


@router.get("/mcp-servers", response_model=list[McpServerResponse])
def list_mcp_servers(
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
    environment: str = Query(default="production", pattern="^(production|test)$"),
) -> list[McpServerResponse]:
    return [
        _mcp_response(record, service)
        for record in service.list_for_kind(kind="mcp_server", environment=environment)
    ]


@router.post(
    "/mcp-servers",
    response_model=McpServerResponse,
    status_code=status.HTTP_201_CREATED,
)
def create_mcp_server(
    request: McpServerCreate,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> McpServerResponse:
    _legacy_removed()


@router.get("/mcp-servers/{server_id}", response_model=McpServerResponse)
def get_mcp_server(
    server_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> McpServerResponse:
    return _mcp_response(service.get(server_id), service)


@router.patch("/mcp-servers/{server_id}", response_model=McpServerResponse)
def update_mcp_server(
    server_id: str,
    request: McpServerUpdate,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> McpServerResponse:
    _legacy_removed()


@router.post("/mcp-servers/{server_id}/test", response_model=ConfigurationValidationResponse)
def test_mcp_server(
    server_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ConfigurationValidationResponse:
    _legacy_removed()


@router.post("/mcp-servers/{server_id}/discover", response_model=ConfigurationValidationResponse)
def discover_mcp_server(
    server_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ConfigurationValidationResponse:
    _legacy_removed()


@router.get(
    "/mcp-servers/{server_id}/health",
    response_model=ConfigurationHealthResponse,
)
def get_mcp_server_health(
    server_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ConfigurationHealthResponse:
    health = service.health(server_id)
    return ConfigurationHealthResponse(
        resource_id=server_id,
        status=health.status,
        last_error=health.last_error,
        latency_ms=health.latency_ms,
        checked_at=health.checked_at,
        check_kind=health.check_kind,
        cooldown_until=health.cooldown_until,
    )


@router.delete("/mcp-servers/{server_id}", status_code=status.HTTP_204_NO_CONTENT)
def delete_mcp_server(
    server_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> Response:
    _legacy_removed()


@router.post("/mcp-servers/{server_id}/rollback", response_model=McpServerResponse)
def rollback_mcp_server(
    server_id: str,
    request: ConfigurationRollbackRequest,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> McpServerResponse:
    _legacy_removed()


@router.get(
    "/mcp-servers/{server_id}/versions",
    response_model=ConfigurationVersionListResponse,
)
def list_mcp_server_versions(
    server_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ConfigurationVersionListResponse:
    return _versions_response(service, server_id)


@router.get("/agent-profiles", response_model=list[AgentProfileResponse])
def list_agent_profiles(
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
    environment: str = Query(default="production", pattern="^(production|test)$"),
) -> list[AgentProfileResponse]:
    return [
        _agent_response(record)
        for record in service.list_for_kind(kind="agent_profile", environment=environment)
    ]


@router.post(
    "/agent-profiles",
    response_model=AgentProfileResponse,
    status_code=status.HTTP_201_CREATED,
)
def create_agent_profile(
    request: AgentProfileCreate,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> AgentProfileResponse:
    _legacy_removed()


@router.get("/agent-profiles/{profile_id}", response_model=AgentProfileResponse)
def get_agent_profile(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> AgentProfileResponse:
    return _agent_response(service.get(profile_id))


@router.patch("/agent-profiles/{profile_id}", response_model=AgentProfileResponse)
def update_agent_profile(
    profile_id: str,
    request: AgentProfileUpdate,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> AgentProfileResponse:
    _legacy_removed()


@router.post(
    "/agent-profiles/{profile_id}/validate",
    response_model=ConfigurationValidationResponse,
)
def validate_agent_profile(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ConfigurationValidationResponse:
    _legacy_removed()


@router.delete("/agent-profiles/{profile_id}", status_code=status.HTTP_204_NO_CONTENT)
def delete_agent_profile(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> Response:
    _legacy_removed()


@router.post("/agent-profiles/{profile_id}/rollback", response_model=AgentProfileResponse)
def rollback_agent_profile(
    profile_id: str,
    request: ConfigurationRollbackRequest,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> AgentProfileResponse:
    _legacy_removed()


@router.get(
    "/agent-profiles/{profile_id}/versions",
    response_model=ConfigurationVersionListResponse,
)
def list_agent_profile_versions(
    profile_id: str,
    service: Annotated[ConfigurationService, Depends(get_configuration_service)],
) -> ConfigurationVersionListResponse:
    return _versions_response(service, profile_id)


def _model_response(
    record: ConfigurationRecord,
    service: ConfigurationService,
) -> ModelProfileResponse:
    config = record.config
    health = service.health(record.id)
    return ModelProfileResponse(
        id=record.id,
        kind="model_profile",
        name=record.name,
        provider=_text(config, "provider"),
        format=_text(config, "format") if isinstance(config.get("format"), str) else "openai",
        base_url=_text(config, "base_url"),
        model=_text(config, "model"),
        context_window=_integer(config, "context_window", 32768),
        max_tokens=_integer(config, "max_tokens", 4096),
        reasoning_effort=_optional_text(config, "reasoning_effort"),
        thinking_type=_text(config, "thinking_type")
        if isinstance(config.get("thinking_type"), str)
        else "enabled",
        request_timeout_seconds=_number(config, "request_timeout_seconds", 600),
        idle_timeout_seconds=_number(config, "idle_timeout_seconds", 60),
        max_retries=_integer(config, "max_retries", 0),
        rate_limit_per_minute=_optional_integer(config, "rate_limit_per_minute"),
        rate_per_second=_optional_integer(config, "rate_per_second"),
        proxy=_optional_text(config, "proxy"),
        is_default=record.is_default,
        enabled=record.enabled,
        scope=record.scope,
        project_id=record.project_id,
        environment=record.environment,
        revision=record.revision,
        status=cast("Literal['unknown', 'healthy', 'degraded', 'failing']", health.status),
        last_error=health.last_error,
        checked_at=health.checked_at,
        latency_ms=health.latency_ms,
        cooldown_until=health.cooldown_until,
        credential_configured=service.credential_configured(record),
        credential_hint=service.credential_hint(record),
        created_at=record.created_at,
        updated_at=record.updated_at,
    )


def _mcp_response(record: ConfigurationRecord, service: ConfigurationService) -> McpServerResponse:
    config = record.config
    health = service.health(record.id)
    # Names come from the stored references, so no value is decrypted to answer.
    header_names = service.secret_key_names(record, "headers")
    environment_names = service.secret_key_names(record, "environment")
    return McpServerResponse(
        id=record.id,
        kind="mcp_server",
        name=record.name,
        transport=_text(config, "transport"),
        command_configured=bool(config.get("command")),
        url=_optional_text(config, "url"),
        header_names=header_names,
        environment_key_names=environment_names,
        timeout_seconds=_number(config, "timeout_seconds", 30),
        max_concurrency=_integer(config, "max_concurrency", 4),
        failure_threshold=_integer(config, "failure_threshold", 5),
        cooldown_seconds=_number(config, "cooldown_seconds", 30),
        enabled=record.enabled,
        scope=record.scope,
        project_id=record.project_id,
        environment=record.environment,
        revision=record.revision,
        status=cast("Literal['unknown', 'healthy', 'degraded', 'failing']", health.status),
        last_error=health.last_error,
        checked_at=health.checked_at,
        latency_ms=health.latency_ms,
        cooldown_until=health.cooldown_until,
        created_at=record.created_at,
        updated_at=record.updated_at,
    )


def _agent_response(record: ConfigurationRecord) -> AgentProfileResponse:
    config = record.config
    output_schema = config.get("output_schema")
    return AgentProfileResponse(
        id=record.id,
        kind="agent_profile",
        name=record.name,
        role=_text(config, "role"),
        system_prompt=_text(config, "system_prompt"),
        model_profile_id=_text(config, "model_profile_id"),
        tool_allowlist=_string_list(config, "tool_allowlist"),
        budget_tokens=_integer(config, "budget_tokens", 20_000),
        timeout_seconds=_number(config, "timeout_seconds", 600),
        max_concurrency=_integer(config, "max_concurrency", 1),
        max_children=_integer(config, "max_children", 0),
        permission_mode=_text(config, "permission_mode"),
        output_schema=cast("dict[str, object] | None", output_schema)
        if isinstance(output_schema, dict)
        else None,
        enabled=record.enabled,
        scope=record.scope,
        project_id=record.project_id,
        environment=record.environment,
        revision=record.revision,
        created_at=record.created_at,
        updated_at=record.updated_at,
    )


def _versions_response(
    service: ConfigurationService,
    resource_id: str,
) -> ConfigurationVersionListResponse:
    return ConfigurationVersionListResponse(
        items=[
            ConfigurationVersionResponse(
                resource_id=record.resource_id,
                kind=record.kind,
                revision=record.revision,
                validation=record.validation,
                created_at=record.created_at,
            )
            for record in service.versions(resource_id)
        ]
    )


def _text(config: JsonObject, key: str) -> str:
    value = config.get(key)
    return value if isinstance(value, str) else ""


def _optional_text(config: JsonObject, key: str) -> str | None:
    value = config.get(key)
    return value if isinstance(value, str) and value else None


def _integer(config: JsonObject, key: str, default: int) -> int:
    value = config.get(key)
    return value if isinstance(value, int) and not isinstance(value, bool) else default


def _optional_integer(config: JsonObject, key: str) -> int | None:
    value = config.get(key)
    return value if isinstance(value, int) and not isinstance(value, bool) else None


def _number(config: JsonObject, key: str, default: float) -> float:
    value = config.get(key)
    if isinstance(value, (int, float)) and not isinstance(value, bool):
        return float(value)
    return default


def _string_list(config: JsonObject, key: str) -> list[str]:
    value = config.get(key)
    if not isinstance(value, list):
        return []
    return [item for item in value if isinstance(item, str)]

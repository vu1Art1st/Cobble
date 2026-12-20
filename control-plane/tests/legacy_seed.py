"""Test helpers to seed legacy BFF configuration rows directly through the service.

Phase 5 removed the legacy BFF model/MCP/agent-profile *write HTTP APIs*; the
rows remain owned by the BFF compatibility layer for legacy tasks/reports. Tests
that still need such rows seed them through ConfigurationService (the same write
path the migration/upgrade uses) instead of the removed HTTP endpoints.
"""

from __future__ import annotations

from typing import Any

from fastapi.testclient import TestClient


def seed_model_profile(
    client: TestClient,
    *,
    name: str = "Seed model",
    provider: str = "openai-compatible",
    format: str = "openai",
    base_url: str = "https://model.invalid/v1",
    model: str = "mock-model",
    context_window: int = 32768,
    max_tokens: int = 4096,
    reasoning_effort: str | None = None,
    thinking_type: str = "enabled",
    request_timeout_seconds: float = 600,
    idle_timeout_seconds: float = 60,
    max_retries: int = 0,
    rate_limit_per_minute: int | None = None,
    rate_per_second: int | None = None,
    proxy: str | None = None,
    api_key: str | None = None,
    is_default: bool = False,
    enabled: bool = True,
    environment: str = "production",
) -> dict[str, Any]:
    service = client.app.state.configuration_service  # type: ignore[attr-defined]
    config: dict[str, Any] = {
        "provider": provider,
        "format": format,
        "base_url": base_url,
        "model": model,
        "context_window": context_window,
        "max_tokens": max_tokens,
        "reasoning_effort": reasoning_effort,
        "thinking_type": thinking_type,
        "request_timeout_seconds": request_timeout_seconds,
        "idle_timeout_seconds": idle_timeout_seconds,
        "max_retries": max_retries,
        "rate_limit_per_minute": rate_limit_per_minute,
        "rate_per_second": rate_per_second,
        "proxy": proxy,
    }
    secrets: dict[str, Any] = {}
    if api_key is not None:
        secrets["api_key"] = api_key
    record = service.create(
        kind="model_profile",
        name=name,
        config=config,
        secrets=secrets,
        scope="global",
        project_id=None,
        environment=environment,
        enabled=enabled,
        is_default=is_default,
    )
    return {
        "id": record.id,
        "name": record.name,
        "enabled": record.enabled,
        "is_default": record.is_default,
        "revision": record.revision,
        "environment": record.environment,
        **config,
        "credential_configured": bool(secrets),
    }


def seed_agent_profile(
    client: TestClient,
    *,
    name: str = "Seed agent",
    role: str = "reporter",
    system_prompt: str = "Write a grounded report from evidence IDs.",
    model_profile_id: str,
    tool_allowlist: list[str] | None = None,
    budget_tokens: int = 20000,
    timeout_seconds: float = 300,
    max_concurrency: int = 1,
    max_children: int = 0,
    permission_mode: str = "read_only",
    enabled: bool = True,
    environment: str = "production",
) -> dict[str, Any]:
    service = client.app.state.configuration_service  # type: ignore[attr-defined]
    config: dict[str, Any] = {
        "role": role,
        "system_prompt": system_prompt,
        "model_profile_id": model_profile_id,
        "tool_allowlist": list(tool_allowlist or []),
        "budget_tokens": budget_tokens,
        "timeout_seconds": timeout_seconds,
        "max_concurrency": max_concurrency,
        "max_children": max_children,
        "permission_mode": permission_mode,
    }
    record = service.create(
        kind="agent_profile",
        name=name,
        config=config,
        secrets={},
        scope="global",
        project_id=None,
        environment=environment,
        enabled=enabled,
    )
    return {
        "id": record.id,
        "name": record.name,
        "enabled": record.enabled,
        "revision": record.revision,
        **config,
    }


def seed_mcp_server(
    client: TestClient,
    *,
    name: str = "Seed MCP",
    transport: str = "http",
    command: list[str] | None = None,
    url: str | None = "https://mcp.invalid/rpc",
    headers: dict[str, str] | None = None,
    env: dict[str, str] | None = None,
    timeout_seconds: float = 30,
    max_concurrency: int = 4,
    failure_threshold: int = 5,
    cooldown_seconds: float = 30,
    enabled: bool = True,
    environment: str = "production",
) -> dict[str, Any]:
    service = client.app.state.configuration_service  # type: ignore[attr-defined]
    config: dict[str, Any] = {
        "transport": transport,
        "command": command,
        "url": url,
        "timeout_seconds": timeout_seconds,
        "max_concurrency": max_concurrency,
        "failure_threshold": failure_threshold,
        "cooldown_seconds": cooldown_seconds,
    }
    secrets: dict[str, Any] = {}
    if headers:
        secrets["headers"] = headers
    if env:
        secrets["environment"] = env
    record = service.create(
        kind="mcp_server",
        name=name,
        config=config,
        secrets=secrets,
        scope="global",
        project_id=None,
        environment=environment,
        enabled=enabled,
    )
    return {
        "id": record.id,
        "name": record.name,
        "enabled": record.enabled,
        "revision": record.revision,
        **config,
    }

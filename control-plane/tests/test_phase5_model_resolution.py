"""Phase 5 2D: explicit model resolution and format mapping."""

from __future__ import annotations

from dataclasses import replace
from types import SimpleNamespace
from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.components.model_resolution import (
    dsh_provider_environment,
    format_spec,
    resolve_profile,
)
from cobble.components.probes import ModelProfileProbe, _endpoint, _model_format, _model_headers
from cobble.components.reporter import DshReporterRunner, ReporterTurnInput
from cobble.errors import InvalidRequestError
from cobble.settings import SettingsStore


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


class _CapturingRuntime:
    def __init__(self, config: object) -> None:
        self.config = config

    def start(self) -> None:
        return None

    def close(self) -> None:
        return None

    def run(self, prompt: str) -> object:
        del prompt
        return SimpleNamespace(
            final_response="# Report\n\nGrounded.",
            error_code=None,
            error_message=None,
        )


def _create_profiles(client: TestClient) -> tuple[str, str, str, str]:
    profile = client.post(
        "/api/v1/workbench/model-profiles",
        headers=_headers(),
        json={
            "name": "OpenAI model",
            "provider": "openai-compatible",
            "format": "openai",
            "base_url": "https://model.example/v1",
            "model": "model-a",
            "max_tokens": 4096,
            "request_timeout_seconds": 600,
            "api_key": "sk-test-secret-value",
            "environment": "production",
        },
    )
    assert profile.status_code == 201, profile.text
    agent = client.post(
        "/api/v1/workbench/agent-profiles",
        headers=_headers(),
        json={
            "name": "Reporter",
            "role": "reporter",
            "system_prompt": "Write a report.",
            "model_profile_id": profile.json()["id"],
            "tool_allowlist": [],
            "permission_mode": "read_only",
            "environment": "production",
        },
    )
    assert agent.status_code == 201, agent.text
    return str(profile.json()["id"]), str(agent.json()["id"]), "1", "production"


def test_reporter_receives_explicit_resolved_fields_after_profile_update(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        profile_id, agent_id, _, _ = _create_profiles(client)
    configurations = app.state.configuration_service
    agent = configurations.get(agent_id)

    def run_reporter() -> object:
        captured: list[object] = []
        runner = DshReporterRunner(
            settings_store.get_harness(),
            runtime_factory=lambda config: _CapturingRuntime(config),
        )
        model = configurations.with_resolved_secrets(configurations.get(profile_id))
        runner._runtime_config(  # noqa: SLF001 - contract test on the boundary
            ReporterTurnInput(
                model=model,
                agent=agent,
                title="T",
                bounded_input={"challenge": {"title": "C"}},
                budget_tokens=1000,
                timeout_seconds=600,
            )
        )
        # Capture through the real run path too, so the same config reaches DSH.
        captured_runner = DshReporterRunner(
            settings_store.get_harness(),
            runtime_factory=lambda config: captured.append(config) or _CapturingRuntime(config),
        )
        captured_runner.run(
            ReporterTurnInput(
                model=model,
                agent=agent,
                title="T",
                bounded_input={"challenge": {"title": "C"}},
                budget_tokens=1000,
                timeout_seconds=600,
            )
        )
        assert captured
        return captured[0]

    first = run_reporter()
    assert first.provider == "cobble-openai"
    assert first.api_format == "openai"
    assert first.model == "model-a"
    assert first.base_url == "https://model.example/v1"
    assert first.api_key == "sk-test-secret-value"
    assert first.env["COBBLE_MODEL_BASE_URL"] == "https://model.example/v1"
    assert first.env["COBBLE_MODEL_API_KEY"] == "sk-test-secret-value"
    assert first.max_tokens == 1000  # budget binds
    assert first.request_timeout_seconds == 600

    with TestClient(app) as client:
        updated = client.patch(
            f"/api/v1/workbench/model-profiles/{profile_id}",
            headers={**_headers(), "If-Match": '"1"'},
            json={
                "format": "anthropic",
                "base_url": "https://anthropic.example",
                "model": "claude-x",
                "max_tokens": 512,
                "reasoning_effort": "high",
                "thinking_type": "disabled",
                "request_timeout_seconds": 77,
            },
        )
        assert updated.status_code == 200, updated.text
    second = run_reporter()
    assert second.provider == "cobble-anthropic"
    assert second.api_format == "anthropic"
    assert second.model == "claude-x"
    assert second.base_url == "https://anthropic.example"
    assert second.reasoning_effort is None
    assert second.max_tokens == 512
    assert second.request_timeout_seconds == 77

    with TestClient(app) as client:
        response_update = client.patch(
            f"/api/v1/workbench/model-profiles/{profile_id}",
            headers={**_headers(), "If-Match": '"2"'},
            json={"format": "openai-responses", "base_url": "https://responses.example/v1"},
        )
        assert response_update.status_code == 200, response_update.text
    third = run_reporter()
    assert third.provider == "cobble-openai-responses"
    assert third.api_format == "openai-responses"
    assert "sk-test-secret-value" not in repr(third)


def test_resolution_rejects_unknown_format_and_maps_transport(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        profile_id, _, _, _ = _create_profiles(client)
    record = app.state.configuration_service.get(profile_id)
    resolved = resolve_profile(record)
    assert resolved.spec.gateway_path == "/chat/completions"
    assert resolved.spec.dsh_api == "openai-completions"
    assert dsh_provider_environment(resolved)["COBBLE_MODEL"] == "model-a"
    broken = replace(record, config={**record.config, "format": "grpc"})
    with pytest.raises(InvalidRequestError) as exc_info:
        resolve_profile(broken)
    assert exc_info.value.code == "model.format_unsupported"
    assert format_spec("anthropic").gateway_path == "/messages"
    assert format_spec("openai-responses").gateway_path == "/responses"


def test_probe_uses_format_not_provider_name_for_wire_shape() -> None:
    record = SimpleNamespace(
        config={
            "provider": "openai-compatible",
            "format": "anthropic",
            "base_url": "https://gateway.example/v1",
            "model": "claude-x",
        },
        secrets={"api_key": "secret"},
    )
    assert _model_format(record) == "anthropic"  # type: ignore[arg-type]
    assert _model_headers("openai-compatible", "anthropic", "secret") == {
        "anthropic-version": "2023-06-01",
        "x-api-key": "secret",
    }
    assert _endpoint("https://gateway.example/v1", "messages") == (
        "https://gateway.example/v1/messages"
    )
    assert _endpoint("https://gateway.example/v1/chat/completions/", "responses") == (
        "https://gateway.example/v1/responses"
    )
    # The probe follows format, not the provider label.
    captured: dict[str, object] = {}

    class _Probe(ModelProfileProbe):
        def _post_json(
            self, rec: object, url: str, headers: dict[str, str], body: object
        ) -> dict[str, object]:
            captured.update(url=url, headers=headers, body=body)
            return {"content": [{"type": "text", "text": "OK"}]}

    reply = _Probe()._probe_chat(  # noqa: SLF001 - transport contract
        SimpleNamespace(
            config={**record.config, "format": "anthropic"},
            secrets=record.secrets,
        )
    )
    assert reply == "OK"
    assert str(captured["url"]).endswith("/v1/messages")
    assert isinstance(captured["headers"], dict)
    assert captured["headers"]["x-api-key"] == "secret"  # type: ignore[index]

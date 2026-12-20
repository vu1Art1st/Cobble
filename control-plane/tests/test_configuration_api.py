"""Legacy BFF configuration surface: writes removed (410), reads retained.

Core now owns Agent model profiles, MCP servers and native roles. The old BFF
rows are kept read-only for legacy tasks/reports and the one-shot migration
commands move them into core. Old BFF ModelProfile/MCP/AgentProfile writes
answer 410 `legacy.api_removed`; the Phase-5 `/api/v1/models` diagnostic
aliases were removed with the legacy cleanup.
"""

from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from fake_services import model_server
from legacy_seed import seed_agent_profile, seed_mcp_server, seed_model_profile


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def test_legacy_configuration_writes_return_gone_and_reads_still_work(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        model = seed_model_profile(client, name="Legacy model", api_key="super-secret-key")
        agent = seed_agent_profile(client, name="Legacy reporter", model_profile_id=str(model["id"]))
        server = seed_mcp_server(client, name="Legacy MCP")

        # Read compatibility remains available (no secret values in responses).
        assert client.get("/api/v1/workbench/model-profiles").status_code == 200
        fetched = client.get(f"/api/v1/workbench/model-profiles/{model['id']}")
        assert fetched.status_code == 200
        assert "super-secret-key" not in fetched.text
        assert client.get(f"/api/v1/workbench/model-profiles/{model['id']}/versions").status_code == 200
        assert client.get(f"/api/v1/workbench/model-profiles/{model['id']}/health").status_code == 200
        assert client.get("/api/v1/workbench/mcp-servers").status_code == 200
        assert client.get(f"/api/v1/workbench/mcp-servers/{server['id']}").status_code == 200
        assert client.get("/api/v1/workbench/agent-profiles").status_code == 200
        assert client.get(f"/api/v1/workbench/agent-profiles/{agent['id']}").status_code == 200

        writes = [
            ("POST", "/api/v1/workbench/model-profiles", {"name": "x", "provider": "openai-compatible", "base_url": "https://x.invalid/v1", "model": "x"}),
            ("PATCH", f"/api/v1/workbench/model-profiles/{model['id']}", {"max_tokens": 2048}),
            ("DELETE", f"/api/v1/workbench/model-profiles/{model['id']}", None),
            ("POST", f"/api/v1/workbench/model-profiles/{model['id']}/rollback", {"revision": 1}),
            ("POST", f"/api/v1/workbench/model-profiles/{model['id']}/test", None),
            ("POST", "/api/v1/workbench/mcp-servers", {"name": "x", "transport": "http", "url": "https://x.invalid"}),
            ("PATCH", f"/api/v1/workbench/mcp-servers/{server['id']}", {"name": "x"}),
            ("DELETE", f"/api/v1/workbench/mcp-servers/{server['id']}", None),
            ("POST", f"/api/v1/workbench/mcp-servers/{server['id']}/test", None),
            ("POST", f"/api/v1/workbench/mcp-servers/{server['id']}/discover", None),
            ("POST", f"/api/v1/workbench/mcp-servers/{server['id']}/rollback", {"revision": 1}),
            ("POST", "/api/v1/workbench/agent-profiles", {"name": "x", "role": "reporter", "system_prompt": "x", "model_profile_id": model["id"]}),
            ("PATCH", f"/api/v1/workbench/agent-profiles/{agent['id']}", {"name": "x"}),
            ("DELETE", f"/api/v1/workbench/agent-profiles/{agent['id']}", None),
            ("POST", f"/api/v1/workbench/agent-profiles/{agent['id']}/validate", None),
            ("POST", f"/api/v1/workbench/agent-profiles/{agent['id']}/rollback", {"revision": 1}),
            ("POST", "/api/v1/workbench/mcp-tools/mcp.tool/decision", {"decision": "approved"}),
            ("POST", "/api/v1/workbench/mcp-tool-calls", {}),
        ]
        for method, path, body in writes:
            response = client.request(method, path, headers={**_headers(), "If-Match": '"1"'}, json=body)
            assert response.status_code == 410, (method, path, response.status_code, response.text)
            assert response.json()["error"]["code"] == "legacy.api_removed"

        # Rows were not mutated by the refused writes.
        unchanged = client.get(f"/api/v1/workbench/model-profiles/{model['id']}").json()
        assert unchanged["revision"] == 1
        assert unchanged["max_tokens"] == 4096


def test_model_alias_routes_are_removed(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        profile = seed_model_profile(client, name="Alias model")
        profile_id = profile["id"]
        responses = [
            client.get("/api/v1/models/discover", params={"profile_id": profile_id}),
            client.get("/api/v1/models/discover", params={"base_url": "http://127.0.0.1:9", "api_key": "test-key"}),
            client.get(f"/api/v1/models/{profile_id}/models"),
            client.get(f"/api/v1/models/{profile_id}/health"),
            client.post(f"/api/v1/models/{profile_id}/test", headers=_headers()),
        ]

    assert [response.status_code for response in responses] == [404, 404, 404, 404, 404]


def test_real_probe_failures_never_report_valid(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        failed = seed_model_profile(
            client,
            name="Unauthorized model",
            base_url="http://127.0.0.1:9/v1",
            request_timeout_seconds=0.2,
            max_tokens=16,
        )
        result = app.state.configuration_service.validate(str(failed["id"]), check_kind="test")

    assert result.valid is False
    assert result.healthy is False
    assert result.errors
    assert result.errors[0].startswith("model.")


@pytest.mark.parametrize(
    ("status", "error_code"),
    [
        (401, "model.validation_unauthorized"),
        (403, "model.validation_forbidden"),
        (429, "model.validation_rate_limited"),
        (503, "model.validation_upstream_failed"),
    ],
)
def test_model_probe_maps_http_failures_to_stable_codes(
    settings_store: SettingsStore, status: int, error_code: str
) -> None:
    app = create_app(settings_store)
    with model_server(status=status) as base_url, TestClient(app) as client:
        profile = seed_model_profile(
            client,
            name=f"Failure {status}",
            base_url=base_url,
            request_timeout_seconds=1,
            max_tokens=16,
        )
        result = app.state.configuration_service.validate(str(profile["id"]), check_kind="test")

    assert result.valid is False
    assert result.healthy is False
    assert list(result.errors) == [error_code]

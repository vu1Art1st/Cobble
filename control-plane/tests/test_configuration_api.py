"""Phase 5 legacy configuration surface: writes removed (410), reads retained.

Core now owns Agent model profiles, MCP servers and native roles. The old BFF
rows are kept read-only for legacy tasks/reports, and the one-shot migration
commands move them into core. The old provider probing aliases remain available
as legacy diagnostics for already-stored BFF ModelProfiles.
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
            response = client.request(method, path, headers=_headers(), json=body)
            assert response.status_code == 410, (method, path, response.status_code, response.text)
            assert response.json()["error"]["code"] == "legacy.api_removed"

        # Legacy BFF ModelProfiles remain deprecated (compatibility window) for
        # old tasks/reporters; the new Models page uses core profiles instead.
        legacy_write = client.post(
            "/api/v1/workbench/model-profiles",
            headers=_headers(),
            json={
                "name": "Compat model",
                "provider": "openai-compatible",
                "base_url": "https://compat.invalid/v1",
                "model": "compat-model",
            },
        )
        assert legacy_write.status_code == 201, legacy_write.text
        assert legacy_write.headers.get("Deprecation") == "true"
        assert "sunset" in {key.lower() for key in legacy_write.headers}
        assert client.get("/api/v1/workbench/model-profiles").status_code == 200
        # The migration command reads rows; writes remain deprecated and are
        # excluded from the new Agent/Models UI path.
        assert client.patch(
            f"/api/v1/workbench/model-profiles/{legacy_write.json()['id']}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"max_tokens": 2048},
        ).status_code == 200


def test_model_alias_routes_remain_as_legacy_diagnostics(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with model_server() as base_url, TestClient(app) as client:
        profile = seed_model_profile(
            client, name="Alias model", base_url=base_url, model="mock-model"
        )
        profile_id = profile["id"]
        discovered = client.get("/api/v1/models/discover", params={"profile_id": profile_id})
        ad_hoc = client.get(
            "/api/v1/models/discover",
            params={"base_url": base_url, "api_key": "test-key"},
        )
        tested = client.post(f"/api/v1/models/{profile_id}/test", headers=_headers())
        health = client.get(f"/api/v1/models/{profile_id}/health")

    assert discovered.status_code == 200
    assert discovered.json()["items"] == ["mock-model"]
    assert ad_hoc.status_code == 200
    assert ad_hoc.json()["items"] == ["mock-model"]
    assert tested.status_code == 200
    assert tested.json()["valid"] is True
    assert tested.json()["details"]["reply"] == "OK"
    assert health.status_code == 200
    assert health.json()["status"] == "healthy"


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
        result = client.post(f"/api/v1/models/{failed['id']}/test", headers=_headers())

    assert result.status_code == 200
    assert result.json()["valid"] is False
    assert result.json()["healthy"] is False
    assert result.json()["errors"]
    assert result.json()["errors"][0].startswith("model.")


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
        result = client.post(f"/api/v1/models/{profile['id']}/test", headers=_headers())

    assert result.status_code == 200
    assert result.json()["valid"] is False
    assert result.json()["healthy"] is False
    assert result.json()["errors"] == [error_code]

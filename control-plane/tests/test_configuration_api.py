from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.storage.database import SqliteDatabase
from fake_services import mcp_http_server, model_server


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def test_model_profile_real_probe_credentials_versions_and_audit(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with model_server() as base_url, TestClient(app) as client:
        created = client.post(
            "/api/v1/workbench/model-profiles",
            headers=_headers(),
            json={
                "name": "Primary model",
                "provider": "openai-compatible",
                "base_url": base_url,
                "model": "mock-model",
                "context_window": 32768,
                "max_tokens": 4096,
                "api_key": "super-secret-key",
            },
        )
        profile_id = created.json()["id"]
        fetched = client.get(f"/api/v1/workbench/model-profiles/{profile_id}")
        updated = client.patch(
            f"/api/v1/workbench/model-profiles/{profile_id}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"max_tokens": 2048},
        )
        conflict = client.patch(
            f"/api/v1/workbench/model-profiles/{profile_id}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"max_tokens": 1024},
        )
        versions = client.get(f"/api/v1/workbench/model-profiles/{profile_id}/versions")
        tested = client.post(
            f"/api/v1/workbench/model-profiles/{profile_id}/test", headers=_headers()
        )
        checked = client.get(f"/api/v1/workbench/model-profiles/{profile_id}")
        health = client.get(f"/api/v1/workbench/model-profiles/{profile_id}/health")
        models = client.get(f"/api/v1/workbench/model-profiles/{profile_id}/models")
        event_types = {
            event.event_type
            for event in app.state.workbench_event_log.list_after(scope_kind="global", after_seq=0)
        }
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            audit_rows = connection.execute(
                "SELECT payload_json FROM configuration_audit_events ORDER BY seq"
            ).fetchall()
            health_rows = connection.execute(
                "SELECT status, error_codes_json FROM configuration_health_checks"
            ).fetchall()

    assert created.status_code == 201
    assert "api_key" not in created.json()
    assert "super-secret-key" not in created.text
    assert created.json()["credential_configured"] is True
    assert created.json()["credential_hint"] == "-key"
    assert fetched.status_code == 200
    assert "super-secret-key" not in fetched.text
    assert updated.status_code == 200
    assert updated.json()["revision"] == 2
    assert updated.json()["max_tokens"] == 2048
    assert conflict.status_code == 409
    assert conflict.json()["error"]["code"] == "resource.revision_conflict"
    assert versions.status_code == 200
    assert [item["revision"] for item in versions.json()["items"]] == [2, 1]
    assert tested.status_code == 200
    assert tested.json()["valid"] is True
    assert tested.json()["healthy"] is True
    # Phase 5 P0: the probe reports latency, the provider reply and effective params.
    assert tested.json()["details"]["reply"] == "OK"
    assert tested.json()["details"]["effective"]["model"] == "mock-model"
    assert isinstance(tested.json()["details"]["latency_ms"], int)
    assert checked.json()["status"] == "healthy"
    assert checked.json()["last_error"] is None
    assert health.json()["status"] == "healthy"
    assert health.json()["latency_ms"] is not None
    assert models.status_code == 200
    assert models.json()["items"] == ["mock-model"]
    assert audit_rows
    assert health_rows
    assert {
        "config.activated",
        "config.validation_started",
        "config.validation_succeeded",
    } <= event_types
    assert all("super-secret-key" not in str(row["payload_json"]) for row in audit_rows)


def test_model_alias_routes_expose_discovery_health_and_probe(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with model_server() as base_url, TestClient(app) as client:
        profile = client.post(
            "/api/v1/workbench/model-profiles",
            headers=_headers(),
            json={
                "name": "Alias model",
                "provider": "openai-compatible",
                "base_url": base_url,
                "model": "mock-model",
            },
        ).json()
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


def test_model_profile_default_is_unique_and_deletion_requires_a_new_default(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    payload = {
        "name": "Model",
        "provider": "openai-compatible",
        "format": "openai",
        "base_url": "http://127.0.0.1:9/v1",
        "model": "mock-model",
        "thinking_type": "disabled",
        "request_timeout_seconds": 30,
        "rate_limit_per_minute": 60,
        "rate_per_second": 2,
        "proxy": "http://127.0.0.1:8080",
        "is_default": True,
    }
    with TestClient(app) as client:
        first = client.post(
            "/api/v1/workbench/model-profiles",
            headers=_headers(),
            json={**payload, "name": "First"},
        )
        second = client.post(
            "/api/v1/workbench/model-profiles",
            headers=_headers(),
            json={**payload, "name": "Second"},
        )
        first_after = client.get(f"/api/v1/workbench/model-profiles/{first.json()['id']}")
        refused_delete = client.delete(
            f"/api/v1/workbench/model-profiles/{second.json()['id']}",
            headers={**_headers(), "If-Match": '"1"'},
        )
        refused_clear = client.patch(
            f"/api/v1/workbench/model-profiles/{second.json()['id']}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"is_default": False},
        )

    assert first.status_code == 201
    assert first.json()["is_default"] is True
    assert first.json()["format"] == "openai"
    assert first.json()["thinking_type"] == "disabled"
    assert first.json()["request_timeout_seconds"] == 30
    assert first.json()["rate_per_second"] == 2
    assert first.json()["proxy"] == "http://127.0.0.1:8080"
    assert second.status_code == 201
    assert second.json()["is_default"] is True
    assert first_after.json()["is_default"] is False
    assert refused_delete.status_code == 409
    assert refused_delete.json()["error"]["code"] == "configuration.in_use"
    assert refused_clear.status_code == 409
    assert refused_clear.json()["error"]["code"] == "model.default_required"


def test_mcp_discovery_uses_http_rpc_and_keeps_tools_non_executable(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        model = client.post(
            "/api/v1/workbench/model-profiles",
            headers=_headers(),
            json={
                "name": "Agent model",
                "provider": "openai-compatible",
                "base_url": "https://model.invalid/v1",
                "model": "mock-model",
                "max_tokens": 4096,
            },
        ).json()
        agent = client.post(
            "/api/v1/workbench/agent-profiles",
            headers=_headers(),
            json={
                "name": "Reporter",
                "role": "reporter",
                "system_prompt": "Write a grounded report from evidence IDs.",
                "model_profile_id": model["id"],
                "tool_allowlist": [],
                "budget_tokens": 20000,
                "timeout_seconds": 300,
                "max_concurrency": 1,
                "max_children": 0,
                "permission_mode": "read_only",
            },
        )
        with mcp_http_server() as url:
            mcp = client.post(
                "/api/v1/workbench/mcp-servers",
                headers=_headers(),
                json={
                    "name": "Local tools",
                    "transport": "http",
                    "url": url,
                    "headers": {"Authorization": "Bearer mcp-secret"},
                    "env": {"MCP_TOKEN": "environment-secret"},
                    "timeout_seconds": 2,
                },
            )
            mcp_id = mcp.json()["id"]
            tested = client.post(f"/api/v1/workbench/mcp-servers/{mcp_id}/test", headers=_headers())
            discovery = client.post(
                f"/api/v1/workbench/mcp-servers/{mcp_id}/discover", headers=_headers()
            )
        validation = client.post(
            f"/api/v1/workbench/agent-profiles/{agent.json()['id']}/validate",
            headers=_headers(),
        )
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            tools = connection.execute(
                "SELECT tool_name, allowlist_status, execution_allowed FROM mcp_tool_definitions"
            ).fetchall()

    assert mcp.status_code == 201
    assert "headers" not in mcp.json()
    assert "env" not in mcp.json()
    assert "mcp-secret" not in mcp.text
    assert "environment-secret" not in mcp.text
    assert tested.status_code == 200
    assert tested.json()["healthy"] is True
    assert discovery.status_code == 200
    assert discovery.json()["tools"][0]["name"] == "echo"
    assert discovery.json()["tools"][0]["allowlist_status"] == "pending"
    assert [tuple(row) for row in tools] == [("echo", "pending", 0)]
    assert agent.status_code == 201
    assert validation.status_code == 200
    assert validation.json()["valid"] is True


def test_real_probe_failures_never_report_valid(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        failed = client.post(
            "/api/v1/workbench/model-profiles",
            headers=_headers(),
            json={
                "name": "Unauthorized model",
                "provider": "openai-compatible",
                "base_url": "http://127.0.0.1:9/v1",
                "model": "mock-model",
                "request_timeout_seconds": 0.2,
                "max_tokens": 16,
            },
        ).json()
        result = client.post(
            f"/api/v1/workbench/model-profiles/{failed['id']}/test", headers=_headers()
        )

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
        profile = client.post(
            "/api/v1/workbench/model-profiles",
            headers=_headers(),
            json={
                "name": f"Failure {status}",
                "provider": "openai-compatible",
                "base_url": base_url,
                "model": "mock-model",
                "request_timeout_seconds": 1,
                "max_tokens": 16,
            },
        ).json()
        result = client.post(
            f"/api/v1/workbench/model-profiles/{profile['id']}/test", headers=_headers()
        )

    assert result.status_code == 200
    assert result.json()["valid"] is False
    assert result.json()["healthy"] is False
    assert result.json()["errors"] == [error_code]

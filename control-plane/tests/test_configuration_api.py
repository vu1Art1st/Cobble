from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.storage.database import SqliteDatabase


def test_model_profile_credentials_versions_and_audit_redaction(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        created = client.post(
            "/api/v1/workbench/model-profiles",
            json={
                "name": "Primary model",
                "provider": "openai-compatible",
                "base_url": "https://model.invalid/v1",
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
            headers={"If-Match": '"1"'},
            json={"max_tokens": 2048},
        )
        conflict = client.patch(
            f"/api/v1/workbench/model-profiles/{profile_id}",
            headers={"If-Match": '"1"'},
            json={"max_tokens": 1024},
        )
        versions = client.get(f"/api/v1/workbench/model-profiles/{profile_id}/versions")
        test_connection = client.post(f"/api/v1/workbench/model-profiles/{profile_id}/test")
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            audit_rows = connection.execute(
                "SELECT payload_json FROM configuration_audit_events ORDER BY seq"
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
    assert test_connection.status_code == 200
    assert test_connection.json()["valid"] is True
    assert audit_rows
    assert all("super-secret-key" not in str(row["payload_json"]) for row in audit_rows)


def test_mcp_and_agent_profiles_validate_without_exposing_secrets(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        model = client.post(
            "/api/v1/workbench/model-profiles",
            json={
                "name": "Agent model",
                "provider": "openai-compatible",
                "base_url": "https://model.invalid/v1",
                "model": "mock-model",
                "max_tokens": 4096,
            },
        ).json()
        mcp = client.post(
            "/api/v1/workbench/mcp-servers",
            json={
                "name": "Local tools",
                "transport": "http",
                "url": "http://127.0.0.1:9000/mcp",
                "headers": {"Authorization": "Bearer mcp-secret"},
                "env": {"MCP_TOKEN": "environment-secret"},
            },
        )
        mcp_id = mcp.json()["id"]
        mcp_test = client.post(f"/api/v1/workbench/mcp-servers/{mcp_id}/test")
        discovery = client.post(f"/api/v1/workbench/mcp-servers/{mcp_id}/discover")
        agent = client.post(
            "/api/v1/workbench/agent-profiles",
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
        agent_id = agent.json()["id"]
        validation = client.post(f"/api/v1/workbench/agent-profiles/{agent_id}/validate")

    assert mcp.status_code == 201
    assert "headers" not in mcp.json()
    assert "env" not in mcp.json()
    assert "mcp-secret" not in mcp.text
    assert "environment-secret" not in mcp.text
    assert mcp_test.status_code == 200
    assert mcp_test.json()["healthy"] is True
    assert discovery.status_code == 200
    assert discovery.json()["tools"] == []
    assert agent.status_code == 201
    assert agent.json()["permission_mode"] == "read_only"
    assert validation.status_code == 200
    assert validation.json()["valid"] is True

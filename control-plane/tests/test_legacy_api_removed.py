"""Legacy BFF configuration/session/turn/DSH HTTP support is removed.

The security gateway answers 410 for legacy configuration writes; the old
sessions/turns/agent-turn/harness diagnostics/model-alias routers no longer
exist. Only the legacy reads needed by old tasks, reports and the one-shot
migration commands remain reachable and are marked deprecated.
"""

from __future__ import annotations

from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from legacy_seed import seed_agent_profile, seed_mcp_server, seed_model_profile


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def _paths(app: object) -> set[str]:
    spec = app.openapi()  # type: ignore[attr-defined]
    return set(spec["paths"])


def test_removed_routers_are_not_registered(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    paths = _paths(app)

    assert "/api/v1/sessions/{session_id}" not in paths
    assert "/api/v1/sessions/{session_id}/turns" not in paths
    assert "/api/v1/tasks/{task_id}/turns" not in paths
    assert "/api/v1/turns/{turn_id}" not in paths
    assert "/api/v1/turns/{turn_id}/messages" not in paths
    assert "/api/v1/turns/{turn_id}/cancel" not in paths
    assert "/api/v1/tasks/{task_id}/checkpoints" not in paths
    assert "/api/v1/tasks/{task_id}/recover" not in paths
    assert "/api/v1/tasks/{task_id}/wrap-up" not in paths
    assert not [path for path in paths if path.startswith("/api/v1/harness")]
    assert not [path for path in paths if path.startswith("/api/v1/models")]


@pytest.mark.parametrize(
    ("method", "path"),
    [
        ("GET", "/api/v1/sessions/session_1"),
        ("PATCH", "/api/v1/sessions/session_1"),
        ("GET", "/api/v1/sessions/session_1/turns"),
        ("GET", "/api/v1/tasks/task_1/turns"),
        ("POST", "/api/v1/tasks/task_1/turns"),
        ("GET", "/api/v1/turns/turn_1"),
        ("GET", "/api/v1/turns/turn_1/messages"),
        ("POST", "/api/v1/turns/turn_1/cancel"),
        ("POST", "/api/v1/tasks/task_1/checkpoints"),
        ("GET", "/api/v1/tasks/task_1/checkpoints"),
        ("POST", "/api/v1/tasks/task_1/recover"),
        ("POST", "/api/v1/tasks/task_1/wrap-up"),
        ("GET", "/api/v1/harness/status"),
        ("POST", "/api/v1/harness/start"),
        ("POST", "/api/v1/harness/restart"),
        ("POST", "/api/v1/harness/cancel"),
        ("POST", "/api/v1/harness/turns"),
        ("GET", "/api/v1/harness/diagnostics"),
        ("POST", "/api/v1/harness/sessions/session_1/resume"),
        ("POST", "/api/v1/harness/sessions/session_1/mirror"),
        ("GET", "/api/v1/harness/sessions/session_1"),
        ("GET", "/api/v1/harness/sessions/session_1/events"),
        ("GET", "/api/v1/harness/sessions/session_1/verify"),
        ("GET", "/api/v1/models/discover"),
        ("GET", "/api/v1/models/mdp_1/models"),
        ("GET", "/api/v1/models/mdp_1/health"),
        ("POST", "/api/v1/models/mdp_1/test"),
    ],
)
def test_removed_legacy_routes_answer_not_found(
    settings_store: SettingsStore, method: str, path: str
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        response = client.request(method, path, headers=_headers(), json={})

    assert response.status_code == 404, (method, path, response.status_code, response.text)


@pytest.mark.parametrize(
    ("method", "path"),
    [
        ("POST", "/api/v1/workbench/model-profiles"),
        ("PATCH", "/api/v1/workbench/model-profiles/mdp_1"),
        ("DELETE", "/api/v1/workbench/model-profiles/mdp_1"),
        ("POST", "/api/v1/workbench/model-profiles/mdp_1/rollback"),
        ("POST", "/api/v1/workbench/model-profiles/mdp_1/test"),
    ],
)
def test_legacy_model_profile_writes_answer_gone(
    settings_store: SettingsStore, method: str, path: str
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        response = client.request(
            method,
            path,
            headers={**_headers(), "If-Match": '"1"'},
            json={"name": "x", "model": "x", "max_tokens": 1, "revision": 1},
        )

    assert response.status_code == 410, (method, path, response.status_code, response.text)
    body = response.json()
    assert body["error"]["code"] == "legacy.api_removed"
    assert "/api/v1/agent/" in body["error"]["hint"]


def test_legacy_read_surface_remains_for_old_tasks_and_migration(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        model = seed_model_profile(client, name="Legacy model", api_key="super-secret-key")
        agent = seed_agent_profile(client, name="Legacy reporter", model_profile_id=str(model["id"]))
        server = seed_mcp_server(client, name="Legacy MCP")

        reads = [
            "/api/v1/workbench/model-profiles",
            f"/api/v1/workbench/model-profiles/{model['id']}",
            f"/api/v1/workbench/model-profiles/{model['id']}/versions",
            f"/api/v1/workbench/model-profiles/{model['id']}/health",
            "/api/v1/workbench/mcp-servers",
            f"/api/v1/workbench/mcp-servers/{server['id']}",
            f"/api/v1/workbench/mcp-servers/{server['id']}/versions",
            f"/api/v1/workbench/mcp-servers/{server['id']}/health",
            "/api/v1/workbench/agent-profiles",
            f"/api/v1/workbench/agent-profiles/{agent['id']}",
            f"/api/v1/workbench/agent-profiles/{agent['id']}/versions",
        ]
        for path in reads:
            response = client.get(path)
            assert response.status_code == 200, (path, response.status_code, response.text)
            assert response.headers.get("Deprecation") == "true", path
            assert "Sunset" in response.headers, path
            assert "super-secret-key" not in response.text

        # The native workbench session projection stays available; only the old
        # /api/v1/sessions detail/turn surface is gone.
        assert client.get("/api/v1/workbench/sessions").status_code == 200

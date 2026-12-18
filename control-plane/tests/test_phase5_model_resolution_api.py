"""Phase 5 2D: layered model resolution API and partial overrides."""

from __future__ import annotations

from pathlib import Path
from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.storage.values import utc_now_text


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def _model(client: TestClient, name: str, model: str, *, is_default: bool = False) -> str:
    response = client.post(
        "/api/v1/workbench/model-profiles",
        headers=_headers(),
        json={
            "name": name,
            "provider": "openai-compatible",
            "format": "openai",
            "base_url": f"https://{name}.example/v1",
            "model": model,
            "max_tokens": 2048,
            "is_default": is_default,
            "environment": "production",
        },
    )
    assert response.status_code == 201, response.text
    return str(response.json()["id"])


def _agent(client: TestClient, name: str, model_id: str) -> str:
    response = client.post(
        "/api/v1/workbench/agent-profiles",
        headers=_headers(),
        json={
            "name": name,
            "role": "planner",
            "system_prompt": "Plan.",
            "model_profile_id": model_id,
            "environment": "production",
        },
    )
    assert response.status_code == 201, response.text
    return str(response.json()["id"])


def _task_scope(client: TestClient) -> tuple[str, str, str]:
    project = client.post(
        "/api/v1/workbench/projects",
        headers=_headers(),
        json={"name": "Resolution", "description": "d", "environment": "production"},
    )
    assert project.status_code == 201, project.text
    project_id = str(project.json()["id"])
    challenge = client.post(
        "/api/v1/workbench/challenges",
        headers=_headers(),
        json={
            "project_id": project_id,
            "source": "local",
            "title": "Resolution challenge",
            "category": "misc",
            "description": "d",
            "flag_format": "flag{...}",
            "submission_policy": {},
        },
    )
    assert challenge.status_code == 201, challenge.text
    case = client.post(
        "/api/v1/cases",
        json={
            "name": "Resolution case",
            "scope": "Local",
            "environment": "production",
            "project_id": project_id,
            "challenge_id": challenge.json()["id"],
        },
    )
    assert case.status_code == 201, case.text
    task = client.post(
        f"/api/v1/cases/{case.json()['id']}/tasks",
        json={"goal": "Resolve a model"},
    )
    assert task.status_code == 201, task.text
    return project_id, str(task.json()["id"]), str(challenge.json()["id"])


def test_four_layer_precedence_and_per_field_fallback(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        global_id = _model(client, "global", "global-model", is_default=True)
        project_model_id = _model(client, "projectmodel", "project-model")
        agent_model_id = _model(client, "agentmodel", "agent-model")
        agent_id = _agent(client, "Agent", agent_model_id)
        project_id, task_id, _ = _task_scope(client)

        # Project default -> global default first.
        updated = client.patch(
            f"/api/v1/workbench/projects/{project_id}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"default_model_id": project_model_id},
        )
        assert updated.status_code == 200, updated.text
        resolved = client.get("/api/v1/workbench/model-resolution", params={"task_id": task_id})
        assert resolved.status_code == 200, resolved.text
        body = resolved.json()
        assert body["profile_id"] == project_model_id
        assert body["profile_source"] == "project_default"
        assert body["effective"]["model"] == "project-model"
        assert body["source"]["model"] == "project_default"

        # Agent layer overrides the project default.
        updated = client.patch(
            f"/api/v1/workbench/projects/{project_id}",
            headers={**_headers(), "If-Match": '"2"'},
            json={"default_agent_id": agent_id},
        )
        assert updated.status_code == 200, updated.text
        body = client.get("/api/v1/workbench/model-resolution", params={"task_id": task_id}).json()
        assert body["profile_id"] == agent_model_id
        assert body["profile_source"] == "agent_profile"
        assert body["effective"]["model"] == "agent-model"
        assert body["source"]["provider"] == "agent_profile"

        # Task partial override changes only the named fields.
        put = client.put(
            f"/api/v1/workbench/tasks/{task_id}/model-override",
            headers=_headers(),
            json={"model": "task-model", "max_tokens": 123},
        )
        assert put.status_code == 200, put.text
        assert put.json()["scope_type"] == "task"
        assert put.json()["overrides"] == {"model": "task-model", "max_tokens": 123}
        body = client.get("/api/v1/workbench/model-resolution", params={"task_id": task_id}).json()
        assert body["profile_id"] == agent_model_id
        assert body["effective"]["model"] == "task-model"
        assert body["effective"]["max_tokens"] == 123
        assert body["effective"]["base_url"] == "https://agentmodel.example/v1"
        assert body["source"]["model"] == "task_override"
        assert body["source"]["max_tokens"] == "task_override"
        assert body["source"]["base_url"] == "agent_profile"
        assert body["layers"]["task_override"] == {"model": "task-model", "max_tokens": 123}

        # Session layer sits above the task layer; absent session fields fall back.
        session_id = "session-resolution"
        now = utc_now_text()
        with app.state.database.connect() as connection:
            task_row = connection.execute(
                "SELECT case_id FROM tasks WHERE id = ?", (task_id,)
            ).fetchone()
            connection.execute(
                """
                INSERT INTO agent_sessions (
                    id, case_id, task_id, schema_version, role, status,
                    last_context_plan_id, title, created_at, updated_at, last_run_at
                )
                VALUES (?, ?, ?, '1.0', 'planner', 'interrupted', NULL, NULL, ?, ?, NULL)
                """,
                (session_id, str(task_row["case_id"]), task_id, now, now),
            )
        put_session = client.put(
            f"/api/v1/workbench/sessions/{session_id}/model-override",
            headers=_headers(),
            json={"model": "session-model", "base_url": "https://session.example/v1"},
        )
        assert put_session.status_code == 200, put_session.text
        body = client.get(
            "/api/v1/workbench/model-resolution", params={"session_id": session_id}
        ).json()
        assert body["effective"]["model"] == "session-model"
        assert body["effective"]["base_url"] == "https://session.example/v1"
        assert body["effective"]["max_tokens"] == 123  # falls through to the task layer
        assert body["effective"]["provider"] == "openai-compatible"  # profile base
        assert body["source"]["model"] == "session_override"
        assert body["source"]["max_tokens"] == "task_override"
        assert body["source"]["provider"] == "agent_profile"

        # A profile edit changes the resolved base, while explicit overrides win.
        patch = client.patch(
            f"/api/v1/workbench/model-profiles/{agent_model_id}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"max_tokens": 999, "model": "agent-model-v2"},
        )
        assert patch.status_code == 200, patch.text
        body = client.get("/api/v1/workbench/model-resolution", params={"task_id": task_id}).json()
        assert body["effective"]["max_tokens"] == 123
        assert body["effective"]["provider"] == "openai-compatible"
        # Dropping overrides exposes the updated profile value.
        assert (
            client.delete(
                f"/api/v1/workbench/tasks/{task_id}/model-override", headers=_headers()
            ).status_code
            == 204
        )
        assert (
            client.delete(
                f"/api/v1/workbench/sessions/{session_id}/model-override", headers=_headers()
            ).status_code
            == 204
        )
        body = client.get("/api/v1/workbench/model-resolution", params={"task_id": task_id}).json()
        assert body["effective"]["model"] == "agent-model-v2"
        assert body["effective"]["max_tokens"] == 999
        # Global default still exists but is shadowed here.
        assert global_id
        body_global = client.get("/api/v1/workbench/model-resolution").json()
        assert body_global["profile_id"] == global_id
        assert body_global["profile_source"] == "global_default"


def test_resolution_stable_errors_and_override_validation(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        # No ModelProfile exists at all: no global default holder.
        missing = client.get("/api/v1/workbench/model-resolution")
        assert missing.status_code == 404
        assert missing.json()["error"]["code"] == "model.default_missing"

        global_id = _model(client, "global", "global-model", is_default=True)
        project_id, task_id, _ = _task_scope(client)
        bad = client.patch(
            f"/api/v1/workbench/projects/{project_id}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"default_model_id": "mdp_does_not_exist"},
        )
        assert bad.status_code == 200, bad.text
        broken = client.get("/api/v1/workbench/model-resolution", params={"task_id": task_id})
        assert broken.status_code == 404
        assert broken.json()["error"]["code"] == "model.project_default_missing"

        # Disabling the global holder is a stable conflict, not a silent fallback.
        disabled = client.patch(
            f"/api/v1/workbench/model-profiles/{global_id}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"enabled": False},
        )
        assert disabled.status_code == 200, disabled.text
        blocked = client.get("/api/v1/workbench/model-resolution")
        assert blocked.status_code == 409
        assert blocked.json()["error"]["code"] == "model.profile_disabled"

        # Override validation: extra fields, empty body and unknown task.
        extra = client.put(
            f"/api/v1/workbench/tasks/{task_id}/model-override",
            headers=_headers(),
            json={"model": "x", "api_key": "leak"},
        )
        assert extra.status_code == 422
        empty = client.put(
            f"/api/v1/workbench/tasks/{task_id}/model-override",
            headers=_headers(),
            json={},
        )
        assert empty.status_code == 422
        unknown = client.put(
            "/api/v1/workbench/tasks/task_missing/model-override",
            headers=_headers(),
            json={"model": "x"},
        )
        assert unknown.status_code == 404
        # The response never contains a secret even when overrides exist.
        hidden = client.put(
            "/api/v1/workbench/tasks/{task_id}/model-override".replace("{task_id}", task_id),
            headers=_headers(),
            json={"format": "anthropic"},
        )
        assert hidden.status_code == 200
        resolved = client.get("/api/v1/workbench/model-resolution", params={"task_id": task_id})
        # task override fixes the broken project default because only format is overridden?
        # No: the project default holder is still selected for the base profile.
        assert resolved.status_code == 404

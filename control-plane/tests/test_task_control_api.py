"""Phase 3C: operator control over a task's lifecycle."""

from __future__ import annotations

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.storage.database import SqliteDatabase


def _create_task(client: TestClient, goal: str = "Control the task") -> dict[str, object]:
    case = client.post(
        "/api/v1/cases", json={"name": f"Control {goal}", "scope": "Local CTF sample"}
    ).json()
    created = client.post(f"/api/v1/cases/{case['id']}/tasks", json={"goal": goal})
    assert created.status_code == 201, created.text
    return dict(created.json())


def _control(client: TestClient, task_id: str, action: str) -> object:
    return client.post(f"/api/v1/tasks/{task_id}/{action}")


def test_new_task_reports_what_may_be_done_to_it(settings_store: SettingsStore) -> None:
    """Capability flags describe the state, not the caller."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        task = _create_task(client)

    assert task["status"] == "created"
    assert task["can_cancel"] is True
    # A task that never started cannot be paused, resumed or retried.
    assert task["can_pause"] is False
    assert task["can_resume"] is False
    assert task["can_retry"] is False


def test_pause_resume_round_trip(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        task = _create_task(client)
        task_id = str(task["id"])
        # Move it into planning so pausing is legal.
        app.state.task_execution_journal.prepare_turn(task_id)

        running = client.get(f"/api/v1/tasks/{task_id}").json()
        assert running["status"] == "planning"
        assert running["can_pause"] is True

        paused = _control(client, task_id, "pause")
        assert paused.status_code == 200, paused.text
        assert paused.json()["status"] == "paused"
        assert paused.json()["can_resume"] is True
        assert paused.json()["can_pause"] is False

        resumed = _control(client, task_id, "resume")
        assert resumed.status_code == 200, resumed.text
        assert resumed.json()["status"] == "planning"

        again = _control(client, task_id, "resume")
        assert again.status_code == 400
        assert again.json()["error"]["code"] == "task.not_paused"


def test_pause_is_idempotent_but_not_always_legal(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        task = _create_task(client)
        task_id = str(task["id"])
        app.state.task_execution_journal.prepare_turn(task_id)

        first = _control(client, task_id, "pause")
        second = _control(client, task_id, "pause")

        # Repeating a control action must not fail or duplicate state changes.
        assert first.status_code == 200
        assert second.status_code == 200
        assert second.json() == first.json()

        events = client.get(f"/api/v1/tasks/{task_id}/timeline", params={"limit": 200}).json()[
            "events"
        ]
        paused = [event for event in events if event["kind"] == "task.paused"]
        assert len(paused) == 1, "a repeated pause must not append a second event"

    # A task that never started cannot be paused at all.
    with TestClient(app) as client:
        fresh = _create_task(client, "Cannot pause yet")
        refused = _control(client, str(fresh["id"]), "pause")
    assert refused.status_code == 400
    assert refused.json()["error"]["code"] == "task.not_pausable"


def test_cancel_is_terminal_and_idempotent(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        task = _create_task(client)
        task_id = str(task["id"])

        cancelled = _control(client, task_id, "cancel")
        assert cancelled.status_code == 200, cancelled.text
        assert cancelled.json()["status"] == "cancelled"
        assert cancelled.json() == {
            **cancelled.json(),
            "can_pause": False,
            "can_resume": False,
            "can_cancel": False,
            "can_retry": True,
        }

        repeated = _control(client, task_id, "cancel")
        assert repeated.status_code == 200
        assert repeated.json()["status"] == "cancelled"

        # A cancelled task cannot be paused, only retried.
        assert _control(client, task_id, "pause").status_code == 400


def test_retry_returns_a_cancelled_task_to_planning(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        task = _create_task(client)
        task_id = str(task["id"])
        _control(client, task_id, "cancel")

        retried = _control(client, task_id, "retry")
        assert retried.status_code == 200, retried.text
        assert retried.json()["status"] == "planning"
        assert retried.json()["can_pause"] is True
        assert retried.json()["can_retry"] is False

        # Retrying something that is not failed/cancelled/interrupted is refused.
        refused = _control(client, task_id, "retry")
        assert refused.status_code == 400
        assert refused.json()["error"]["code"] == "task.not_retryable"


def test_control_actions_are_audited_and_pass_unknown_tasks_through(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        task = _create_task(client)
        task_id = str(task["id"])
        _control(client, task_id, "cancel")

        missing = _control(client, "task_missing", "cancel")
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            audits = connection.execute(
                "SELECT kind FROM audit_events WHERE kind LIKE 'task.%' ORDER BY seq"
            ).fetchall()

    assert missing.status_code == 404
    assert missing.json()["error"]["code"] == "task.not_found"
    kinds = [str(row["kind"]) for row in audits]
    assert "task.cancelled" in kinds
    assert "task.state_changed" in kinds

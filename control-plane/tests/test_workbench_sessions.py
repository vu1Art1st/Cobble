"""Session detail and rename edges that do not need a harness run."""

from __future__ import annotations

import sqlite3
from collections.abc import Iterator
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.migrations import MigrationRunner
from cobble.storage.tasks import TaskRepository
from cobble.storage.values import utc_now_text

_MIGRATIONS_PATH = Path(__file__).resolve().parents[1] / "migrations"


@pytest.fixture
def empty_session(settings_store: SettingsStore) -> Iterator[tuple[TestClient, str, str]]:
    """A case with a Session that has no turns yet."""

    app = create_app(settings_store)
    database: SqliteDatabase = app.state.database
    MigrationRunner(database, _MIGRATIONS_PATH).apply_pending()
    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "Empty session", "scope": "Local CTF only"},
        ).json()
        task = client.post(
            f"/api/v1/cases/{case['id']}/tasks",
            json={"goal": "Analyze the local sample"},
        ).json()
        session_id = "session-no-turns"
        now = utc_now_text()
        with database.connect() as connection:
            connection.execute(
                """
                INSERT INTO agent_sessions (
                    id, case_id, task_id, schema_version, role, status,
                    last_context_plan_id, title, created_at, updated_at, last_run_at
                )
                VALUES (?, ?, ?, '1.0', 'planner', 'interrupted', NULL, NULL, ?, ?, NULL)
                """,
                (session_id, case["id"], task["id"], now, now),
            )
        yield client, str(case["id"]), session_id


def test_session_without_turns_reports_zeroes_not_nulls(
    empty_session: tuple[TestClient, str, str],
) -> None:
    client, case_id, session_id = empty_session

    response = client.get(f"/api/v1/sessions/{session_id}")

    assert response.status_code == 200
    detail = response.json()
    assert detail["case_id"] == case_id
    assert detail["status"] == "interrupted"
    assert detail["turn_count"] == 0
    assert detail["last_turn_id"] is None
    assert detail["last_turn_status"] is None
    assert detail["last_finish_reason"] is None
    assert detail["error"] == {}
    assert detail["usage"]["call_count"] == 0
    assert detail["usage"]["total_tokens"] == 0
    assert detail["usage"]["model_profile_id"] is None
    assert detail["title"] is None


def test_title_bounds_are_enforced_before_the_write(
    empty_session: tuple[TestClient, str, str],
) -> None:
    client, _, session_id = empty_session

    empty = client.patch(f"/api/v1/sessions/{session_id}", json={"title": ""})
    too_long = client.patch(f"/api/v1/sessions/{session_id}", json={"title": "x" * 201})
    unknown_field = client.patch(
        f"/api/v1/sessions/{session_id}",
        json={"title": "ok", "status": "completed"},
    )

    assert empty.status_code == 422
    assert too_long.status_code == 422
    # Status is the runtime's to declare, so the field is not accepted at all.
    assert unknown_field.status_code == 422
    assert client.get(f"/api/v1/sessions/{session_id}").json()["title"] is None


def test_rename_trims_and_keeps_the_runtime_status(
    empty_session: tuple[TestClient, str, str],
) -> None:
    client, _, session_id = empty_session

    renamed = client.patch(f"/api/v1/sessions/{session_id}", json={"title": "  Verifier  "})
    repeated = client.patch(f"/api/v1/sessions/{session_id}", json={"title": "Verifier"})

    assert renamed.status_code == 200
    assert renamed.json()["title"] == "Verifier"
    assert renamed.json()["status"] == "interrupted"
    assert repeated.status_code == 200
    assert repeated.json()["title"] == "Verifier"
    # Renaming is not a state change, so the Session is not resurrected.
    assert repeated.json()["last_turn_id"] is None


def test_unknown_session_answers_not_found(empty_session: tuple[TestClient, str, str]) -> None:
    client, _, _ = empty_session

    response = client.get("/api/v1/sessions/session_missing")

    assert response.status_code == 404
    assert response.json()["error"]["code"] == "agent.session_not_found"


def test_the_database_rejects_an_out_of_bounds_title(
    settings_store: SettingsStore,
) -> None:
    """The API validates first; the schema is the backstop that cannot be skipped."""

    database = SqliteDatabase.from_settings(settings_store.get_storage())
    MigrationRunner(database, _MIGRATIONS_PATH).apply_pending()
    case = CaseRepository(database).create(name="Bounded title", scope="Local CTF only")
    task = TaskRepository(database).create(case_id=case.id, goal="Analyze the local sample")
    now = utc_now_text()
    with database.connect() as connection:
        connection.execute(
            """
            INSERT INTO agent_sessions (
                id, case_id, task_id, schema_version, role, status,
                last_context_plan_id, created_at, updated_at, last_run_at
            )
            VALUES ('session_x', ?, ?, '1.0', 'planner', 'completed', NULL, ?, ?, NULL)
            """,
            (case.id, task.id, now, now),
        )

    with pytest.raises(sqlite3.IntegrityError), database.connect() as connection:
        connection.execute(
            "UPDATE agent_sessions SET title = ? WHERE id = 'session_x'",
            ("y" * 201,),
        )

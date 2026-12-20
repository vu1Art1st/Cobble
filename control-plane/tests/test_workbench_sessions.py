"""Session title bounds live in the schema even after the BFF session API removal.

The old `GET/PATCH /api/v1/sessions/{id}` surface was removed in the legacy
cleanup; the native `/api/v1/workbench/sessions` projection is read-only. The
database constraint on operator-editable titles remains the backstop for any
writer, including the migration/backfill path.
"""

from __future__ import annotations

import sqlite3
from pathlib import Path

import pytest

from cobble.settings import SettingsStore
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.migrations import MigrationRunner
from cobble.storage.tasks import TaskRepository
from cobble.storage.values import utc_now_text

_MIGRATIONS_PATH = Path(__file__).resolve().parents[1] / "migrations"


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

"""Cursor for projecting Cobble core's domain event stream into the BFF log."""

import sqlite3

from cobble.errors import StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.values import utc_now_text


class CoreEventCursorRepository:
    """Track how much of core's event stream each environment has projected."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def get(self, environment: str) -> int:
        """Return the highest core sequence already projected."""

        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT last_core_seq FROM workbench_core_event_cursors WHERE environment = ?",
                (environment,),
            ).fetchone()
        return 0 if row is None else int(row["last_core_seq"])

    def advance(self, environment: str, last_core_seq: int) -> int:
        """Move the cursor forward, never backwards, and return the new value."""

        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO workbench_core_event_cursors (
                        environment, schema_version, last_core_seq, updated_at
                    )
                    VALUES (?, '1.0', ?, ?)
                    ON CONFLICT (environment) DO UPDATE SET
                        last_core_seq = MAX(
                            workbench_core_event_cursors.last_core_seq,
                            excluded.last_core_seq
                        ),
                        updated_at = excluded.updated_at
                    """,
                    (environment, last_core_seq, utc_now_text()),
                )
                row = connection.execute(
                    "SELECT last_core_seq FROM workbench_core_event_cursors WHERE environment = ?",
                    (environment,),
                ).fetchone()
        except sqlite3.Error as exc:
            raise StorageError("Core event cursor could not be stored") from exc
        return 0 if row is None else int(row["last_core_seq"])

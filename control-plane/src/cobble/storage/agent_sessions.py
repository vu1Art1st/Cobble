"""Immutable case/task/role bindings for managed DSH Sessions."""

import sqlite3
from dataclasses import dataclass

from cobble.errors import ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.values import require_text, utc_now_text


@dataclass(frozen=True, slots=True)
class AgentSessionRecord:
    """One CairnRE-visible DSH Session binding."""

    id: str
    case_id: str
    task_id: str
    schema_version: str
    role: str
    status: str
    last_context_plan_id: str | None
    title: str | None
    created_at: str
    updated_at: str
    last_run_at: str | None


class AgentSessionRepository:
    """Create, validate, and transition prompt-bound DSH Sessions."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def create_running(
        self,
        *,
        session_id: str,
        case_id: str,
        task_id: str,
        role: str,
        context_plan_id: str,
    ) -> AgentSessionRecord:
        """Reserve a Session identity with its first Context Plan."""

        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                _validate_task_and_plan(
                    connection,
                    case_id=case_id,
                    task_id=task_id,
                    context_plan_id=context_plan_id,
                )
                connection.execute(
                    """
                    INSERT INTO agent_sessions (
                        id,
                        case_id,
                        task_id,
                        schema_version,
                        role,
                        status,
                        last_context_plan_id,
                        created_at,
                        updated_at,
                        last_run_at
                    )
                    VALUES (?, ?, ?, '1.0', ?, 'running', ?, ?, ?, ?)
                    """,
                    (
                        session_id,
                        case_id,
                        task_id,
                        role,
                        context_plan_id,
                        now,
                        now,
                        now,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Agent Session could not be created") from exc
        return self.get(session_id)

    def get(self, session_id: str) -> AgentSessionRecord:
        """Read one Session binding."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"{_SELECT_SESSION} WHERE id = ?",
                (session_id,),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="agent.session_not_found",
                message="Agent Session was not found",
            )
        return _row_to_session(row)

    def rename(self, *, session_id: str, title: str) -> AgentSessionRecord:
        """Set the operator-visible title. Identity and status are untouched."""

        normalized = require_text(title, field="session_title", max_length=200)
        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    "UPDATE agent_sessions SET title = ?, updated_at = ? WHERE id = ?",
                    (normalized, utc_now_text(), session_id),
                )
                if cursor.rowcount != 1:
                    raise ResourceNotFoundError(
                        code="agent.session_not_found",
                        message="Agent Session was not found",
                    )
        except sqlite3.Error as exc:
            raise StorageError("Agent Session title could not be stored") from exc
        return self.get(session_id)

    def begin(
        self,
        *,
        session_id: str,
        context_plan_id: str,
    ) -> AgentSessionRecord:
        """Bind the next run to a new Context Plan and mark it running."""

        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                session = _read_session(connection, session_id)
                _validate_task_and_plan(
                    connection,
                    case_id=session.case_id,
                    task_id=session.task_id,
                    context_plan_id=context_plan_id,
                )
                connection.execute(
                    """
                    UPDATE agent_sessions
                    SET status = 'running',
                        last_context_plan_id = ?,
                        updated_at = ?,
                        last_run_at = ?
                    WHERE id = ?
                    """,
                    (context_plan_id, now, now, session_id),
                )
        except sqlite3.Error as exc:
            raise StorageError("Agent Session could not be started") from exc
        return self.get(session_id)

    def finish(self, *, session_id: str, status: str) -> AgentSessionRecord:
        """Persist a terminal Session turn status."""

        if status not in {"completed", "failed", "interrupted"}:
            raise StorageError("Agent Session terminal status is invalid")
        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    UPDATE agent_sessions
                    SET status = ?, updated_at = ?
                    WHERE id = ?
                    """,
                    (status, utc_now_text(), session_id),
                )
                if cursor.rowcount != 1:
                    raise ResourceNotFoundError(
                        code="agent.session_not_found",
                        message="Agent Session was not found",
                    )
        except sqlite3.Error as exc:
            raise StorageError("Agent Session status could not be updated") from exc
        return self.get(session_id)

    def interrupt_running(self) -> int:
        """Mark prompt-bound Sessions left running by a previous process."""

        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    UPDATE agent_sessions
                    SET status = 'interrupted', updated_at = ?
                    WHERE status = 'running'
                    """,
                    (utc_now_text(),),
                )
        except sqlite3.Error as exc:
            raise StorageError("Interrupted Agent Sessions could not be marked") from exc
        return cursor.rowcount

    def latest_for_task(
        self,
        *,
        case_id: str,
        task_id: str,
    ) -> AgentSessionRecord | None:
        """Return the most recently updated Session for one task."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"""
                {_SELECT_SESSION}
                WHERE case_id = ? AND task_id = ?
                ORDER BY updated_at DESC, id
                LIMIT 1
                """,
                (case_id, task_id),
            ).fetchone()
        return None if row is None else _row_to_session(row)


def _read_session(
    connection: sqlite3.Connection,
    session_id: str,
) -> AgentSessionRecord:
    row = connection.execute(
        f"{_SELECT_SESSION} WHERE id = ?",
        (session_id,),
    ).fetchone()
    if row is None:
        raise ResourceNotFoundError(
            code="agent.session_not_found",
            message="Agent Session was not found",
        )
    return _row_to_session(row)


def _validate_task_and_plan(
    connection: sqlite3.Connection,
    *,
    case_id: str,
    task_id: str,
    context_plan_id: str,
) -> None:
    task = connection.execute(
        "SELECT case_id FROM tasks WHERE id = ?",
        (task_id,),
    ).fetchone()
    if task is None or str(task["case_id"]) != case_id:
        raise ResourceNotFoundError(
            code="task.not_found",
            message="Task was not found in this case",
        )
    plan = connection.execute(
        """
        SELECT case_id, task_id
        FROM context_plans
        WHERE id = ?
        """,
        (context_plan_id,),
    ).fetchone()
    if plan is None or str(plan["case_id"]) != case_id or str(plan["task_id"]) != task_id:
        raise ResourceNotFoundError(
            code="context.plan_not_found",
            message="Context Plan was not found for this task",
        )


_SELECT_SESSION = """
SELECT
    id,
    case_id,
    task_id,
    schema_version,
    role,
    status,
    last_context_plan_id,
    title,
    created_at,
    updated_at,
    last_run_at
FROM agent_sessions
"""


def _row_to_session(row: sqlite3.Row) -> AgentSessionRecord:
    plan_id = row["last_context_plan_id"]
    title = row["title"]
    last_run_at = row["last_run_at"]
    return AgentSessionRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        task_id=str(row["task_id"]),
        schema_version=str(row["schema_version"]),
        role=str(row["role"]),
        status=str(row["status"]),
        last_context_plan_id=None if plan_id is None else str(plan_id),
        title=None if title is None else str(title),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
        last_run_at=None if last_run_at is None else str(last_run_at),
    )

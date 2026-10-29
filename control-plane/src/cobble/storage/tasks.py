"""Task records with case-scoped SQL access."""

import sqlite3
from dataclasses import dataclass
from uuid import uuid4

from cobble.errors import InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.values import require_text, utc_now_text


@dataclass(frozen=True, slots=True)
class TaskRecord:
    """Persisted analysis task."""

    id: str
    case_id: str
    schema_version: str
    goal: str
    status: str
    budget_json: str
    created_at: str
    updated_at: str


@dataclass(frozen=True, slots=True)
class TaskInterruptionRecord:
    """One active task converted to interrupted at process startup."""

    task_id: str
    case_id: str
    previous_state: str


class TaskRepository:
    """Create and read tasks inside an existing case."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database
        self._cases = CaseRepository(database)

    def create(self, *, case_id: str, goal: str) -> TaskRecord:
        """Create a task in its case without inventing execution state."""

        self._cases.get(case_id)
        normalized_goal = require_text(goal, field="task_goal", max_length=4000)
        now = utc_now_text()
        record = TaskRecord(
            id=f"task_{uuid4().hex}",
            case_id=case_id,
            schema_version="1.0",
            goal=normalized_goal,
            status="created",
            budget_json="{}",
            created_at=now,
            updated_at=now,
        )
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO tasks (
                        id,
                        case_id,
                        schema_version,
                        goal,
                        status,
                        budget_json,
                        created_at,
                        updated_at
                    )
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        record.id,
                        record.case_id,
                        record.schema_version,
                        record.goal,
                        record.status,
                        record.budget_json,
                        record.created_at,
                        record.updated_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Task could not be stored") from exc
        return record

    def get(self, task_id: str) -> TaskRecord:
        """Read one task by ID."""

        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT
                    id,
                    case_id,
                    schema_version,
                    goal,
                    status,
                    budget_json,
                    created_at,
                    updated_at
                FROM tasks
                WHERE id = ?
                """,
                (task_id,),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="task.not_found",
                message="Task was not found",
            )
        return _row_to_task(row)

    def list_for_case(self, *, case_id: str, limit: int = 100) -> tuple[TaskRecord, ...]:
        """Return newest tasks inside one case."""

        self._cases.get(case_id)
        bounded_limit = max(1, min(limit, 200))
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT id, case_id, schema_version, goal, status, budget_json,
                       created_at, updated_at
                FROM tasks
                WHERE case_id = ?
                ORDER BY created_at DESC, id
                LIMIT ?
                """,
                (case_id, bounded_limit),
            ).fetchall()
        return tuple(_row_to_task(row) for row in rows)

    def count_active_for_case(self, *, case_id: str) -> int:
        """Count tasks consuming a child-agent slot."""

        self._cases.get(case_id)
        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT COUNT(*)
                FROM tasks
                WHERE case_id = ?
                  AND status IN (
                      'created', 'planning', 'dispatching', 'executing',
                      'checkpointing', 'reporting'
                  )
                """,
                (case_id,),
            ).fetchone()
        return 0 if row is None else int(row[0])

    def transition(
        self,
        *,
        task_id: str,
        from_state: str,
        to_state: str,
    ) -> TaskRecord:
        """Atomically move one task between known lifecycle states."""

        updated_at = utc_now_text()
        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    UPDATE tasks
                    SET status = ?, updated_at = ?
                    WHERE id = ? AND status = ?
                    """,
                    (to_state, updated_at, task_id, from_state),
                )
                if cursor.rowcount != 1:
                    row = connection.execute(
                        "SELECT status FROM tasks WHERE id = ?",
                        (task_id,),
                    ).fetchone()
                    if row is None:
                        raise ResourceNotFoundError(
                            code="task.not_found",
                            message="Task was not found",
                        )
                    raise InvalidRequestError(
                        code="task.state_conflict",
                        message="Task state changed before the requested transition",
                    )
        except sqlite3.Error as exc:
            raise StorageError("Task state could not be updated") from exc
        return self.get(task_id)

    def interrupt_active_tasks(self) -> tuple[TaskInterruptionRecord, ...]:
        """Mark tasks abandoned by a previous process as interrupted."""

        active_states = (
            "planning",
            "dispatching",
            "executing",
            "checkpointing",
            "reporting",
        )
        placeholders = ", ".join("?" for _ in active_states)
        try:
            with self._database.transaction() as connection:
                rows = connection.execute(
                    f"""
                    SELECT id, case_id, status
                    FROM tasks
                    WHERE status IN ({placeholders})
                    ORDER BY id
                    """,
                    active_states,
                ).fetchall()
                connection.execute(
                    f"""
                    UPDATE tasks
                    SET status = 'interrupted', updated_at = ?
                    WHERE status IN ({placeholders})
                    """,
                    (utc_now_text(), *active_states),
                )
        except sqlite3.Error as exc:
            raise StorageError("Interrupted tasks could not be marked") from exc
        return tuple(
            TaskInterruptionRecord(
                task_id=str(row["id"]),
                case_id=str(row["case_id"]),
                previous_state=str(row["status"]),
            )
            for row in rows
        )


def _row_to_task(row: sqlite3.Row) -> TaskRecord:
    return TaskRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        schema_version=str(row["schema_version"]),
        goal=str(row["goal"]),
        status=str(row["status"]),
        budget_json=str(row["budget_json"]),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
    )

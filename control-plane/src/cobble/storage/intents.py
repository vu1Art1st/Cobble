"""Persistent planner intents and execution status."""

import sqlite3
from dataclasses import dataclass
from uuid import uuid4

from cobble.errors import ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import utc_now_text


@dataclass(frozen=True, slots=True)
class TaskIntentInput:
    """One validated planner intent awaiting persistence."""

    sequence: int
    lane: str
    worker_role: str
    tool: str
    action: str
    reason: str
    arguments: JsonObject


@dataclass(frozen=True, slots=True)
class TaskIntentRecord:
    """One persisted intent and execution outcome."""

    id: str
    case_id: str
    task_id: str
    schema_version: str
    sequence: int
    lane: str
    worker_role: str
    tool: str
    action: str
    reason: str
    arguments: JsonObject
    arguments_sha256: str
    status: str
    tool_run_id: str | None
    worker_session_id: str | None
    worker_summary: str | None
    error: JsonObject | None
    created_at: str
    started_at: str | None
    finished_at: str | None


class TaskIntentRepository:
    """Persist planned intents and their bounded execution state."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def create_many(
        self,
        *,
        case_id: str,
        task_id: str,
        intents: tuple[TaskIntentInput, ...],
    ) -> tuple[TaskIntentRecord, ...]:
        """Persist an ordered intent batch atomically before execution."""

        if not intents:
            raise StorageError("Task intent batch is empty")
        now = utc_now_text()
        records: list[TaskIntentRecord] = []
        try:
            with self._database.transaction() as connection:
                _ensure_task_case(connection, case_id=case_id, task_id=task_id)
                for item in intents:
                    arguments_json, arguments_sha256 = encode_json_object(item.arguments)
                    intent_id = f"intent_{uuid4().hex}"
                    connection.execute(
                        """
                        INSERT INTO task_intents (
                            id,
                            case_id,
                            task_id,
                            schema_version,
                            sequence,
                            lane,
                            worker_role,
                            tool,
                            action,
                            reason,
                            arguments_json,
                            arguments_sha256,
                            status,
                            created_at
                        )
                        VALUES (?, ?, ?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?)
                        """,
                        (
                            intent_id,
                            case_id,
                            task_id,
                            item.sequence,
                            item.lane,
                            item.worker_role,
                            item.tool,
                            item.action,
                            item.reason,
                            arguments_json,
                            arguments_sha256,
                            now,
                        ),
                    )
                    records.append(
                        TaskIntentRecord(
                            id=intent_id,
                            case_id=case_id,
                            task_id=task_id,
                            schema_version="1.0",
                            sequence=item.sequence,
                            lane=item.lane,
                            worker_role=item.worker_role,
                            tool=item.tool,
                            action=item.action,
                            reason=item.reason,
                            arguments=item.arguments,
                            arguments_sha256=arguments_sha256,
                            status="pending",
                            tool_run_id=None,
                            worker_session_id=None,
                            worker_summary=None,
                            error=None,
                            created_at=now,
                            started_at=None,
                            finished_at=None,
                        )
                    )
        except sqlite3.Error as exc:
            raise StorageError("Task intents could not be stored") from exc
        return tuple(records)

    def get(self, intent_id: str) -> TaskIntentRecord:
        """Read one intent."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"{_SELECT_INTENT} WHERE id = ?",
                (intent_id,),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="agent.intent_not_found",
                message="Task intent was not found",
            )
        return _row_to_intent(row)

    def list_for_task(
        self,
        *,
        case_id: str,
        task_id: str,
        limit: int = 100,
    ) -> tuple[TaskIntentRecord, ...]:
        """List intents for one task in planner order."""

        bounded_limit = max(1, min(limit, 500))
        with self._database.connect() as connection:
            _ensure_task_case(connection, case_id=case_id, task_id=task_id)
            rows = connection.execute(
                f"""
                {_SELECT_INTENT}
                WHERE case_id = ? AND task_id = ?
                ORDER BY sequence
                LIMIT ?
                """,
                (case_id, task_id, bounded_limit),
            ).fetchall()
        return tuple(_row_to_intent(row) for row in rows)

    def list_from_sequence(
        self,
        *,
        case_id: str,
        task_id: str,
        sequence: int,
    ) -> tuple[TaskIntentRecord, ...]:
        """List one intent and all later intents in execution order."""

        with self._database.connect() as connection:
            _ensure_task_case(connection, case_id=case_id, task_id=task_id)
            rows = connection.execute(
                f"""
                {_SELECT_INTENT}
                WHERE case_id = ? AND task_id = ? AND sequence >= ?
                ORDER BY sequence
                """,
                (case_id, task_id, sequence),
            ).fetchall()
        return tuple(_row_to_intent(row) for row in rows)

    def find_by_tool_run_id(self, run_id: str) -> TaskIntentRecord | None:
        """Find the intent bound to one ToolBroker run."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"{_SELECT_INTENT} WHERE tool_run_id = ?",
                (run_id,),
            ).fetchone()
        return None if row is None else _row_to_intent(row)

    def mark_running(self, intent_id: str) -> TaskIntentRecord:
        """Mark one intent as executing."""

        return self._update_status(
            intent_id,
            status="running",
            started_at=utc_now_text(),
        )

    def mark_resuming(self, intent_id: str) -> TaskIntentRecord:
        """Mark an approval-waiting intent as executing after a decision."""

        return self._update_status(
            intent_id,
            status="running",
            started_at=utc_now_text(),
            expected_status="awaiting_approval",
        )

    def mark_awaiting_approval(
        self,
        *,
        intent_id: str,
        tool_run_id: str,
        error: JsonObject,
    ) -> TaskIntentRecord:
        """Mark an intent blocked on ToolBroker approval."""

        return self._finish(
            intent_id,
            status="awaiting_approval",
            tool_run_id=tool_run_id,
            error=error,
        )

    def mark_completed(
        self,
        *,
        intent_id: str,
        tool_run_id: str,
        worker_session_id: str | None,
        worker_summary: str | None,
    ) -> TaskIntentRecord:
        """Mark an intent and optional worker summary as complete."""

        return self._finish(
            intent_id,
            status="completed",
            tool_run_id=tool_run_id,
            worker_session_id=worker_session_id,
            worker_summary=worker_summary,
        )

    def mark_failed(
        self,
        *,
        intent_id: str,
        tool_run_id: str | None,
        error: JsonObject,
    ) -> TaskIntentRecord:
        """Persist a failed intent."""

        return self._finish(
            intent_id,
            status="failed",
            tool_run_id=tool_run_id,
            error=error,
        )

    def _update_status(
        self,
        intent_id: str,
        *,
        status: str,
        started_at: str | None = None,
        expected_status: str = "pending",
    ) -> TaskIntentRecord:
        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    UPDATE task_intents
                    SET status = ?,
                        started_at = COALESCE(started_at, ?)
                    WHERE id = ? AND status = ?
                    """,
                    (status, started_at, intent_id, expected_status),
                )
                if cursor.rowcount != 1:
                    _raise_intent_state(connection, intent_id)
        except sqlite3.Error as exc:
            raise StorageError("Task intent status could not be updated") from exc
        return self.get(intent_id)

    def _finish(
        self,
        intent_id: str,
        *,
        status: str,
        tool_run_id: str | None,
        worker_session_id: str | None = None,
        worker_summary: str | None = None,
        error: JsonObject | None = None,
    ) -> TaskIntentRecord:
        error_json = None if error is None else encode_json_object(error)[0]
        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    UPDATE task_intents
                    SET status = ?,
                        tool_run_id = ?,
                        worker_session_id = ?,
                        worker_summary = ?,
                        error_json = ?,
                        finished_at = ?
                    WHERE id = ? AND status = 'running'
                    """,
                    (
                        status,
                        tool_run_id,
                        worker_session_id,
                        worker_summary,
                        error_json,
                        utc_now_text(),
                        intent_id,
                    ),
                )
                if cursor.rowcount != 1:
                    _raise_intent_state(connection, intent_id)
        except sqlite3.Error as exc:
            raise StorageError("Task intent outcome could not be stored") from exc
        return self.get(intent_id)


def _ensure_task_case(
    connection: sqlite3.Connection,
    *,
    case_id: str,
    task_id: str,
) -> None:
    row = connection.execute(
        "SELECT case_id FROM tasks WHERE id = ?",
        (task_id,),
    ).fetchone()
    if row is None or str(row["case_id"]) != case_id:
        raise ResourceNotFoundError(
            code="task.not_found",
            message="Task was not found in this case",
        )


def _raise_intent_state(connection: sqlite3.Connection, intent_id: str) -> None:
    row = connection.execute(
        "SELECT status FROM task_intents WHERE id = ?",
        (intent_id,),
    ).fetchone()
    if row is None:
        raise ResourceNotFoundError(
            code="agent.intent_not_found",
            message="Task intent was not found",
        )
    raise StorageError("Task intent is not in the expected state")


_SELECT_INTENT = """
SELECT
    id,
    case_id,
    task_id,
    schema_version,
    sequence,
    lane,
    worker_role,
    tool,
    action,
    reason,
    arguments_json,
    arguments_sha256,
    status,
    tool_run_id,
    worker_session_id,
    worker_summary,
    error_json,
    created_at,
    started_at,
    finished_at
FROM task_intents
"""


def _row_to_intent(row: sqlite3.Row) -> TaskIntentRecord:
    try:
        arguments = decode_json_object(str(row["arguments_json"]))
        error = None if row["error_json"] is None else decode_json_object(str(row["error_json"]))
    except (TypeError, ValueError) as exc:
        raise StorageError("Stored task intent JSON is invalid") from exc
    tool_run_id = row["tool_run_id"]
    worker_session_id = row["worker_session_id"]
    worker_summary = row["worker_summary"]
    started_at = row["started_at"]
    finished_at = row["finished_at"]
    return TaskIntentRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        task_id=str(row["task_id"]),
        schema_version=str(row["schema_version"]),
        sequence=int(row["sequence"]),
        lane=str(row["lane"]),
        worker_role=str(row["worker_role"]),
        tool=str(row["tool"]),
        action=str(row["action"]),
        reason=str(row["reason"]),
        arguments=arguments,
        arguments_sha256=str(row["arguments_sha256"]),
        status=str(row["status"]),
        tool_run_id=None if tool_run_id is None else str(tool_run_id),
        worker_session_id=None if worker_session_id is None else str(worker_session_id),
        worker_summary=None if worker_summary is None else str(worker_summary),
        error=error,
        created_at=str(row["created_at"]),
        started_at=None if started_at is None else str(started_at),
        finished_at=None if finished_at is None else str(finished_at),
    )

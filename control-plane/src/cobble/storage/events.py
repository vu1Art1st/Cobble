"""Append-only task event persistence."""

import sqlite3
from dataclasses import dataclass
from uuid import uuid4

from cobble.errors import InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import require_text, utc_now_text

TASK_EVENT_KINDS = frozenset(
    {
        "task.started",
        "task.completed",
        "task.failed",
        "task.state_changed",
        "task.interrupted",
        "task.paused",
        "task.resumed",
        "task.cancelled",
        "task.retry_requested",
        "llm.call.started",
        "llm.delta",
        "llm.call.finished",
        "tool_run.started",
        "tool_run.finished",
        "approval.required",
        "checkpoint.created",
        "context.compacted",
        "budget.warning",
    }
)


@dataclass(frozen=True, slots=True)
class TaskEventRecord:
    """One model-visible or client-visible task event."""

    id: str
    case_id: str
    task_id: str
    schema_version: str
    seq: int
    kind: str
    actor: str
    payload: JsonObject
    payload_sha256: str
    created_at: str


class TaskEventRepository:
    """Append and read ordered task events."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def append(
        self,
        *,
        task_id: str,
        kind: str,
        actor: str,
        payload: JsonObject,
    ) -> TaskEventRecord:
        """Append one event with a canonical payload hash."""

        if kind not in TASK_EVENT_KINDS:
            raise InvalidRequestError(
                code="event.kind_invalid",
                message="Task event kind is not registered",
            )
        normalized_actor = require_text(actor, field="event_actor", max_length=64)
        payload_copy = dict(payload)
        try:
            payload_json, payload_sha256 = encode_json_object(payload_copy)
        except (TypeError, ValueError) as exc:
            raise InvalidRequestError(
                code="event.payload_invalid",
                message="Task event payload must be JSON serializable",
            ) from exc
        try:
            with self._database.transaction() as connection:
                case_id = self._task_case_id(connection, task_id)
                seq = self._next_seq(connection, task_id)
                record = TaskEventRecord(
                    id=f"event_{uuid4().hex}",
                    case_id=case_id,
                    task_id=task_id,
                    schema_version="1.0",
                    seq=seq,
                    kind=kind,
                    actor=normalized_actor,
                    payload=payload_copy,
                    payload_sha256=payload_sha256,
                    created_at=utc_now_text(),
                )
                connection.execute(
                    """
                    INSERT INTO session_events (
                        id,
                        case_id,
                        task_id,
                        schema_version,
                        seq,
                        kind,
                        actor,
                        payload_json,
                        payload_sha256,
                        created_at
                    )
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        record.id,
                        record.case_id,
                        record.task_id,
                        record.schema_version,
                        record.seq,
                        record.kind,
                        record.actor,
                        payload_json,
                        record.payload_sha256,
                        record.created_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Task event could not be appended") from exc
        return record

    def list_after(
        self,
        *,
        task_id: str,
        after_seq: int = 0,
        limit: int = 200,
    ) -> tuple[TaskEventRecord, ...]:
        """Read events strictly after a sequence number."""

        if after_seq < 0:
            raise InvalidRequestError(
                code="event.sequence_invalid",
                message="Last event sequence must be zero or greater",
            )
        bounded_limit = max(1, min(limit, 500))
        with self._database.connect() as connection:
            self._task_case_id(connection, task_id)
            rows = connection.execute(
                """
                SELECT
                    id,
                    case_id,
                    task_id,
                    schema_version,
                    seq,
                    kind,
                    actor,
                    payload_json,
                    payload_sha256,
                    created_at
                FROM session_events
                WHERE task_id = ? AND seq > ?
                ORDER BY seq
                LIMIT ?
                """,
                (task_id, after_seq, bounded_limit),
            ).fetchall()
        return tuple(_row_to_event(row) for row in rows)

    def latest_seq(self, task_id: str) -> int:
        """Return the task event high-water mark."""

        with self._database.connect() as connection:
            self._task_case_id(connection, task_id)
            row = connection.execute(
                "SELECT COALESCE(MAX(seq), 0) AS last_seq FROM session_events WHERE task_id = ?",
                (task_id,),
            ).fetchone()
        return 0 if row is None else int(row["last_seq"])

    def _task_case_id(self, connection: sqlite3.Connection, task_id: str) -> str:
        row = connection.execute(
            "SELECT case_id FROM tasks WHERE id = ?",
            (task_id,),
        ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="task.not_found",
                message="Task was not found",
            )
        return str(row["case_id"])

    def _next_seq(self, connection: sqlite3.Connection, task_id: str) -> int:
        row = connection.execute(
            "SELECT COALESCE(MAX(seq), 0) + 1 AS next_seq FROM session_events WHERE task_id = ?",
            (task_id,),
        ).fetchone()
        if row is None:
            raise StorageError("Task event sequence could not be allocated")
        return int(row["next_seq"])


def _row_to_event(row: sqlite3.Row) -> TaskEventRecord:
    try:
        loaded = decode_json_object(str(row["payload_json"]))
    except (TypeError, ValueError) as exc:
        raise StorageError("Stored task event payload is invalid") from exc
    return TaskEventRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        task_id=str(row["task_id"]),
        schema_version=str(row["schema_version"]),
        seq=int(row["seq"]),
        kind=str(row["kind"]),
        actor=str(row["actor"]),
        payload=loaded,
        payload_sha256=str(row["payload_sha256"]),
        created_at=str(row["created_at"]),
    )

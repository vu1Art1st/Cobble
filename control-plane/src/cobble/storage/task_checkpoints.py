"""Append-only task recovery checkpoints."""

import sqlite3
from dataclasses import dataclass

from cobble.errors import ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import utc_now_text


@dataclass(frozen=True, slots=True)
class TaskCheckpointInput:
    """One checkpoint awaiting append."""

    case_id: str
    task_id: str
    reason: str
    task_state: str
    last_event_seq: int
    agent_session_id: str | None
    context_plan_id: str | None
    payload: JsonObject


@dataclass(frozen=True, slots=True)
class TaskCheckpointRecord:
    """One immutable task recovery checkpoint."""

    id: str
    case_id: str
    task_id: str
    schema_version: str
    generation: int
    reason: str
    task_state: str
    last_event_seq: int
    agent_session_id: str | None
    context_plan_id: str | None
    payload: JsonObject
    payload_sha256: str
    created_at: str


class TaskCheckpointRepository:
    """Append and read task-local checkpoints."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def append(self, item: TaskCheckpointInput) -> TaskCheckpointRecord:
        """Append one checkpoint with a task-local generation."""

        payload_json, payload_sha256 = encode_json_object(item.payload)
        created_at = utc_now_text()
        try:
            with self._database.transaction() as connection:
                _validate_task_references(connection, item)
                generation_row = connection.execute(
                    """
                    SELECT COALESCE(MAX(generation), 0) + 1 AS generation
                    FROM task_checkpoints
                    WHERE task_id = ?
                    """,
                    (item.task_id,),
                ).fetchone()
                if generation_row is None:
                    raise StorageError("Task checkpoint generation could not be allocated")
                generation = int(generation_row["generation"])
                checkpoint_id = f"checkpoint_{item.task_id}_{generation:04d}"
                connection.execute(
                    """
                    INSERT INTO task_checkpoints (
                        id,
                        case_id,
                        task_id,
                        schema_version,
                        generation,
                        reason,
                        task_state,
                        last_event_seq,
                        agent_session_id,
                        context_plan_id,
                        payload_json,
                        payload_sha256,
                        created_at
                    )
                    VALUES (?, ?, ?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        checkpoint_id,
                        item.case_id,
                        item.task_id,
                        generation,
                        item.reason,
                        item.task_state,
                        item.last_event_seq,
                        item.agent_session_id,
                        item.context_plan_id,
                        payload_json,
                        payload_sha256,
                        created_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Task checkpoint could not be stored") from exc
        return TaskCheckpointRecord(
            id=checkpoint_id,
            case_id=item.case_id,
            task_id=item.task_id,
            schema_version="1.0",
            generation=generation,
            reason=item.reason,
            task_state=item.task_state,
            last_event_seq=item.last_event_seq,
            agent_session_id=item.agent_session_id,
            context_plan_id=item.context_plan_id,
            payload=item.payload,
            payload_sha256=payload_sha256,
            created_at=created_at,
        )

    def list_for_task(
        self,
        *,
        case_id: str,
        task_id: str,
        limit: int = 50,
    ) -> tuple[TaskCheckpointRecord, ...]:
        """List recent checkpoints for one task."""

        bounded_limit = max(1, min(limit, 200))
        with self._database.connect() as connection:
            _ensure_task_case(connection, case_id=case_id, task_id=task_id)
            rows = connection.execute(
                f"{_SELECT_CHECKPOINT} WHERE task_id = ? ORDER BY generation DESC LIMIT ?",
                (task_id, bounded_limit),
            ).fetchall()
        return tuple(_row_to_checkpoint(row) for row in rows)

    def latest(
        self,
        *,
        case_id: str,
        task_id: str,
    ) -> TaskCheckpointRecord | None:
        """Return the most recent checkpoint, if any."""

        with self._database.connect() as connection:
            _ensure_task_case(connection, case_id=case_id, task_id=task_id)
            row = connection.execute(
                f"{_SELECT_CHECKPOINT} WHERE task_id = ? ORDER BY generation DESC LIMIT 1",
                (task_id,),
            ).fetchone()
        return None if row is None else _row_to_checkpoint(row)


def _validate_task_references(
    connection: sqlite3.Connection,
    item: TaskCheckpointInput,
) -> None:
    _ensure_task_case(connection, case_id=item.case_id, task_id=item.task_id)
    if item.agent_session_id is not None:
        row = connection.execute(
            "SELECT task_id FROM agent_sessions WHERE id = ?",
            (item.agent_session_id,),
        ).fetchone()
        if row is None or str(row["task_id"]) != item.task_id:
            raise ResourceNotFoundError(
                code="agent.session_not_found",
                message="Agent Session was not found for this task",
            )
    if item.context_plan_id is not None:
        row = connection.execute(
            "SELECT task_id FROM context_plans WHERE id = ?",
            (item.context_plan_id,),
        ).fetchone()
        if row is None or str(row["task_id"]) != item.task_id:
            raise ResourceNotFoundError(
                code="context.plan_not_found",
                message="Context Plan was not found for this task",
            )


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


_SELECT_CHECKPOINT = """
SELECT
    id,
    case_id,
    task_id,
    schema_version,
    generation,
    reason,
    task_state,
    last_event_seq,
    agent_session_id,
    context_plan_id,
    payload_json,
    payload_sha256,
    created_at
FROM task_checkpoints
"""


def _row_to_checkpoint(row: sqlite3.Row) -> TaskCheckpointRecord:
    try:
        payload = decode_json_object(str(row["payload_json"]))
    except (TypeError, ValueError) as exc:
        raise StorageError("Stored task checkpoint payload is invalid") from exc
    session_id = row["agent_session_id"]
    plan_id = row["context_plan_id"]
    return TaskCheckpointRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        task_id=str(row["task_id"]),
        schema_version=str(row["schema_version"]),
        generation=int(row["generation"]),
        reason=str(row["reason"]),
        task_state=str(row["task_state"]),
        last_event_seq=int(row["last_event_seq"]),
        agent_session_id=None if session_id is None else str(session_id),
        context_plan_id=None if plan_id is None else str(plan_id),
        payload=payload,
        payload_sha256=str(row["payload_sha256"]),
        created_at=str(row["created_at"]),
    )

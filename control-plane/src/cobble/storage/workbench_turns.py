"""Persisted workbench Turn records and their bounded message excerpts."""

import sqlite3
from dataclasses import dataclass
from uuid import uuid4

from cobble.errors import ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import (
    JsonObject,
    decode_json_array,
    decode_json_object,
    encode_json_array,
    encode_json_object,
)
from cobble.storage.values import require_text, utc_now_text

# Message excerpts are bounded on the way in so history cannot grow into a full
# transcript dump; the DSH session log remains the authoritative content source.
MAX_MESSAGE_CHARS = 8000


@dataclass(frozen=True, slots=True)
class TurnRecord:
    """One Agent turn, projected for the product surface."""

    id: str
    schema_version: str
    case_id: str
    task_id: str
    session_id: str
    turn_no: int
    role: str
    input_summary: str
    status: str
    finish_reason: str | None
    usage: JsonObject
    llm_call_id: str | None
    tool_run_ids: tuple[str, ...]
    error: JsonObject
    created_at: str
    updated_at: str
    finished_at: str | None
    cancel_requested_at: str | None


@dataclass(frozen=True, slots=True)
class TurnAggregate:
    """Session-level turn counts and the latest turn's outcome."""

    turn_count: int
    last_turn_id: str | None
    last_turn_status: str | None
    last_finish_reason: str | None
    last_error: JsonObject


@dataclass(frozen=True, slots=True)
class TurnMessageRecord:
    """One bounded message excerpt inside a turn."""

    id: str
    turn_id: str
    seq: int
    role: str
    content: str
    truncated: bool
    created_at: str


class WorkbenchTurnRepository:
    """Open a turn, settle it, and read history back."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def open(
        self,
        *,
        case_id: str,
        task_id: str,
        session_id: str,
        role: str,
        input_summary: str,
    ) -> TurnRecord:
        """Insert a running turn with the next number inside its session."""

        now = utc_now_text()
        turn_id = f"turn_{uuid4().hex}"
        summary = _excerpt(input_summary)
        try:
            with self._database.transaction() as connection:
                row = connection.execute(
                    "SELECT COALESCE(MAX(turn_no), 0) + 1 AS next_no"
                    " FROM workbench_turns WHERE session_id = ?",
                    (session_id,),
                ).fetchone()
                turn_no = int(row["next_no"]) if row is not None else 1
                connection.execute(
                    """
                    INSERT INTO workbench_turns (
                        id, schema_version, case_id, task_id, session_id, turn_no,
                        role, input_summary, status, usage_json, tool_run_ids_json,
                        error_json, created_at, updated_at
                    )
                    VALUES (?, '1.0', ?, ?, ?, ?, ?, ?, 'running', '{}', '[]', '{}', ?, ?)
                    """,
                    (
                        turn_id,
                        case_id,
                        task_id,
                        session_id,
                        turn_no,
                        role,
                        summary,
                        now,
                        now,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Turn could not be opened") from exc
        return self.get(turn_id)

    def request_cancel(self, turn_id: str) -> tuple[TurnRecord, bool]:
        """Mark an open turn as cancellation-requested.

        Returns the turn and whether this call was the one that requested it. An
        already terminal turn is returned unchanged: there is nothing left to
        cancel, and the caller must not signal a runtime that has moved on.
        """

        now = utc_now_text()
        with self._database.transaction() as connection:
            row = connection.execute(
                "SELECT status, cancel_requested_at FROM workbench_turns WHERE id = ?",
                (turn_id,),
            ).fetchone()
            if row is None:
                raise ResourceNotFoundError(
                    code="turn.not_found",
                    message="Turn was not found",
                )
            if str(row["status"]) in _TERMINAL_TURN_STATES:
                return self.get(turn_id), False
            already = row["cancel_requested_at"] is not None
            if not already:
                connection.execute(
                    "UPDATE workbench_turns SET cancel_requested_at = ?, updated_at = ?"
                    " WHERE id = ? AND cancel_requested_at IS NULL",
                    (now, now, turn_id),
                )
        return self.get(turn_id), not already

    def finish(
        self,
        *,
        turn_id: str,
        status: str,
        finish_reason: str | None = None,
        usage: JsonObject | None = None,
        llm_call_id: str | None = None,
        tool_run_ids: tuple[str, ...] = (),
        error: JsonObject | None = None,
    ) -> TurnRecord:
        """Settle an open turn. A settled turn is never rewritten."""

        usage_json, _ = encode_json_object(usage or {})
        tool_run_ids_json, _ = encode_json_array([str(item) for item in tool_run_ids])
        error_json, _ = encode_json_object(error or {})
        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    UPDATE workbench_turns
                    SET status = ?,
                        finish_reason = ?,
                        usage_json = ?,
                        llm_call_id = ?,
                        tool_run_ids_json = ?,
                        error_json = ?,
                        updated_at = ?,
                        finished_at = ?
                    WHERE id = ? AND status IN ('queued', 'running', 'waiting_approval')
                    """,
                    (
                        status,
                        None if finish_reason is None else finish_reason[:256],
                        usage_json,
                        llm_call_id,
                        tool_run_ids_json,
                        error_json,
                        now,
                        now,
                        turn_id,
                    ),
                )
                if cursor.rowcount != 1:
                    row = connection.execute(
                        "SELECT status FROM workbench_turns WHERE id = ?",
                        (turn_id,),
                    ).fetchone()
                    if row is None:
                        raise ResourceNotFoundError(
                            code="turn.not_found",
                            message="Turn was not found",
                        )
                    # Already settled: keep the first terminal state.
                    return self.get(turn_id)
        except sqlite3.Error as exc:
            raise StorageError("Turn could not be settled") from exc
        return self.get(turn_id)

    def get(self, turn_id: str) -> TurnRecord:
        """Read one turn by ID."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"SELECT {_TURN_COLUMNS} FROM workbench_turns WHERE id = ?",
                (turn_id,),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="turn.not_found",
                message="Turn was not found",
            )
        return _row_to_turn(row)

    def list_for_task(
        self,
        *,
        task_id: str,
        limit: int = 50,
    ) -> tuple[TurnRecord, ...]:
        """Return a task's turns, newest first."""

        bounded = max(1, min(limit, 200))
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT {_TURN_COLUMNS} FROM workbench_turns
                WHERE task_id = ?
                ORDER BY created_at DESC, id DESC
                LIMIT ?
                """,
                (task_id, bounded),
            ).fetchall()
        return tuple(_row_to_turn(row) for row in rows)

    def list_for_session(
        self,
        *,
        session_id: str,
        limit: int = 100,
    ) -> tuple[TurnRecord, ...]:
        """Return a session's turns in order."""

        bounded = max(1, min(limit, 200))
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT {_TURN_COLUMNS} FROM workbench_turns
                WHERE session_id = ?
                ORDER BY turn_no ASC
                LIMIT ?
                """,
                (session_id, bounded),
            ).fetchall()
        return tuple(_row_to_turn(row) for row in rows)

    def aggregate_for_session(self, *, session_id: str) -> TurnAggregate:
        """Summarize a session's turns without loading them all."""

        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT COUNT(*) AS turn_count
                FROM workbench_turns
                WHERE session_id = ?
                """,
                (session_id,),
            ).fetchone()
            turn_count = 0 if row is None else int(row["turn_count"])
            latest = connection.execute(
                """
                SELECT id, status, finish_reason, error_json
                FROM workbench_turns
                WHERE session_id = ?
                ORDER BY turn_no DESC
                LIMIT 1
                """,
                (session_id,),
            ).fetchone()
        if latest is None:
            return TurnAggregate(
                turn_count=turn_count,
                last_turn_id=None,
                last_turn_status=None,
                last_finish_reason=None,
                last_error={},
            )
        finish_reason = latest["finish_reason"]
        return TurnAggregate(
            turn_count=turn_count,
            last_turn_id=str(latest["id"]),
            last_turn_status=str(latest["status"]),
            last_finish_reason=None if finish_reason is None else str(finish_reason),
            last_error=decode_json_object(str(latest["error_json"])),
        )

    def append_message(self, *, turn_id: str, role: str, content: str) -> TurnMessageRecord:
        """Append one bounded message excerpt to a turn."""

        excerpt, truncated = _excerpt_flag(content)
        now = utc_now_text()
        message_id = f"tmsg_{uuid4().hex}"
        try:
            with self._database.transaction() as connection:
                exists = connection.execute(
                    "SELECT 1 FROM workbench_turns WHERE id = ?",
                    (turn_id,),
                ).fetchone()
                if exists is None:
                    raise ResourceNotFoundError(
                        code="turn.not_found",
                        message="Turn was not found",
                    )
                row = connection.execute(
                    "SELECT COALESCE(MAX(seq), -1) + 1 AS next_seq"
                    " FROM workbench_turn_messages WHERE turn_id = ?",
                    (turn_id,),
                ).fetchone()
                seq = int(row["next_seq"]) if row is not None else 0
                connection.execute(
                    """
                    INSERT INTO workbench_turn_messages (
                        id, schema_version, turn_id, seq, role, content, truncated, created_at
                    )
                    VALUES (?, '1.0', ?, ?, ?, ?, ?, ?)
                    """,
                    (message_id, turn_id, seq, role, excerpt, 1 if truncated else 0, now),
                )
        except sqlite3.Error as exc:
            raise StorageError("Turn message could not be stored") from exc
        return TurnMessageRecord(
            id=message_id,
            turn_id=turn_id,
            seq=seq,
            role=role,
            content=excerpt,
            truncated=truncated,
            created_at=now,
        )

    def list_messages(self, *, turn_id: str, limit: int = 200) -> tuple[TurnMessageRecord, ...]:
        """Return a turn's messages in order."""

        self.get(turn_id)
        bounded = max(1, min(limit, 500))
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT id, turn_id, seq, role, content, truncated, created_at
                FROM workbench_turn_messages
                WHERE turn_id = ?
                ORDER BY seq ASC
                LIMIT ?
                """,
                (turn_id, bounded),
            ).fetchall()
        return tuple(
            TurnMessageRecord(
                id=str(row["id"]),
                turn_id=str(row["turn_id"]),
                seq=int(row["seq"]),
                role=str(row["role"]),
                content=str(row["content"]),
                truncated=bool(row["truncated"]),
                created_at=str(row["created_at"]),
            )
            for row in rows
        )


_TURN_COLUMNS = """
    id, schema_version, case_id, task_id, session_id, turn_no, role, input_summary,
    status, finish_reason, usage_json, llm_call_id, tool_run_ids_json, error_json,
    created_at, updated_at, finished_at, cancel_requested_at
"""

# A turn in one of these states has an outcome; nothing may reopen it.
_TERMINAL_TURN_STATES = frozenset({"completed", "failed", "cancelled", "interrupted"})


def _row_to_turn(row: sqlite3.Row) -> TurnRecord:
    tool_run_ids = [str(item) for item in decode_json_array(str(row["tool_run_ids_json"]))]
    finish_reason = row["finish_reason"]
    finished_at = row["finished_at"]
    cancel_requested_at = row["cancel_requested_at"]
    return TurnRecord(
        id=str(row["id"]),
        schema_version=str(row["schema_version"]),
        case_id=str(row["case_id"]),
        task_id=str(row["task_id"]),
        session_id=str(row["session_id"]),
        turn_no=int(row["turn_no"]),
        role=str(row["role"]),
        input_summary=str(row["input_summary"]),
        status=str(row["status"]),
        finish_reason=None if finish_reason is None else str(finish_reason),
        usage=decode_json_object(str(row["usage_json"])),
        llm_call_id=None if row["llm_call_id"] is None else str(row["llm_call_id"]),
        tool_run_ids=tuple(tool_run_ids),
        error=decode_json_object(str(row["error_json"])),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
        finished_at=None if finished_at is None else str(finished_at),
        cancel_requested_at=(None if cancel_requested_at is None else str(cancel_requested_at)),
    )


def _excerpt(value: str) -> str:
    return _excerpt_flag(value)[0]


def _excerpt_flag(value: str) -> tuple[str, bool]:
    normalized = value.strip()
    if len(normalized) <= MAX_MESSAGE_CHARS:
        return normalized, False
    return normalized[:MAX_MESSAGE_CHARS], True


def require_turn_text(value: str, *, field: str, max_length: int) -> str:
    """Validate a turn field with the shared text rules."""

    return require_text(value, field=field, max_length=max_length)

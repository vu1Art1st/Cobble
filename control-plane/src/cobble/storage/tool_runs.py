"""Persisted tool run lifecycle and idempotency."""

import sqlite3
from dataclasses import dataclass
from uuid import uuid4

from cobble.errors import InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import utc_now_text


@dataclass(frozen=True, slots=True)
class ToolRunRecord:
    """Persisted tool call and its bounded outcome."""

    id: str
    case_id: str
    task_id: str | None
    schema_version: str
    tool: str
    action: str
    risk: str
    status: str
    requester: str
    role: str
    idempotency_key: str
    request: JsonObject
    request_sha256: str
    result: JsonObject | None
    error: JsonObject | None
    created_at: str
    started_at: str | None
    finished_at: str | None
    elapsed_ms: int | None


class ToolRunRepository:
    """Create and transition idempotent tool runs."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def find_by_idempotency(self, *, case_id: str, idempotency_key: str) -> ToolRunRecord | None:
        """Find an existing case-scoped idempotent call."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"{_SELECT_RUN} WHERE case_id = ? AND idempotency_key = ?",
                (case_id, idempotency_key),
            ).fetchone()
        return None if row is None else _row_to_run(row)

    def create(
        self,
        *,
        case_id: str,
        task_id: str | None,
        tool: str,
        action: str,
        risk: str,
        status: str,
        requester: str,
        role: str,
        idempotency_key: str,
        request: JsonObject,
    ) -> tuple[ToolRunRecord, bool]:
        """Create a run or return the existing idempotent run."""

        request_json, request_sha256 = encode_json_object(request)
        record_id = f"tr_{uuid4().hex}"
        created_at = utc_now_text()
        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    INSERT INTO tool_runs (
                        id,
                        case_id,
                        task_id,
                        schema_version,
                        tool,
                        action,
                        risk,
                        status,
                        requester,
                        role,
                        idempotency_key,
                        request_json,
                        request_sha256,
                        created_at
                    )
                    VALUES (?, ?, ?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    ON CONFLICT (case_id, idempotency_key) DO NOTHING
                    """,
                    (
                        record_id,
                        case_id,
                        task_id,
                        tool,
                        action,
                        risk,
                        status,
                        requester,
                        role,
                        idempotency_key,
                        request_json,
                        request_sha256,
                        created_at,
                    ),
                )
                created = cursor.rowcount == 1
                row = connection.execute(
                    f"{_SELECT_RUN} WHERE case_id = ? AND idempotency_key = ?",
                    (case_id, idempotency_key),
                ).fetchone()
        except sqlite3.Error as exc:
            raise StorageError("Tool run could not be created") from exc
        if row is None:
            raise StorageError("Tool run metadata was not persisted")
        return _row_to_run(row), created

    def get(self, run_id: str) -> ToolRunRecord:
        """Read one tool run."""

        with self._database.connect() as connection:
            row = connection.execute(f"{_SELECT_RUN} WHERE id = ?", (run_id,)).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="tool.run_not_found",
                message="Tool run was not found",
            )
        return _row_to_run(row)

    def list_for_case(
        self,
        *,
        case_id: str,
        limit: int = 50,
    ) -> tuple[ToolRunRecord, ...]:
        """List recent tool runs inside one case."""

        bounded_limit = max(1, min(limit, 200))
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                {_SELECT_RUN}
                WHERE case_id = ?
                ORDER BY created_at DESC, id
                LIMIT ?
                """,
                (case_id, bounded_limit),
            ).fetchall()
        return tuple(_row_to_run(row) for row in rows)

    def list_for_task(
        self,
        *,
        case_id: str,
        task_id: str,
        limit: int = 50,
        offset: int = 0,
    ) -> tuple[ToolRunRecord, ...]:
        """List recent Tool Runs for one task with case isolation."""

        bounded_limit = max(1, min(limit, 200))
        bounded_offset = max(0, offset)
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                {_SELECT_RUN}
                WHERE case_id = ? AND task_id = ?
                ORDER BY created_at DESC, id
                LIMIT ? OFFSET ?
                """,
                (case_id, task_id, bounded_limit, bounded_offset),
            ).fetchall()
        return tuple(_row_to_run(row) for row in rows)

    def mark_running(self, run_id: str) -> ToolRunRecord:
        """Transition a run to running and set its start time."""

        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    UPDATE tool_runs
                    SET status = 'running',
                        started_at = COALESCE(started_at, ?)
                    WHERE id = ?
                    """,
                    (utc_now_text(), run_id),
                )
        except sqlite3.Error as exc:
            raise StorageError("Tool run could not be started") from exc
        return self.get(run_id)

    def start_with_approval(
        self,
        *,
        run_id: str,
        approval_id: str,
    ) -> ToolRunRecord:
        """Atomically consume approval and transition its run to running."""

        started_at = utc_now_text()
        try:
            with self._database.transaction() as connection:
                approval_cursor = connection.execute(
                    """
                    UPDATE approvals
                    SET consumed_at = ?
                    WHERE id = ?
                      AND run_id = ?
                      AND status = 'approved'
                      AND consumed_at IS NULL
                    """,
                    (started_at, approval_id, run_id),
                )
                if approval_cursor.rowcount != 1:
                    raise InvalidRequestError(
                        code="approval.consumed",
                        message="Approval is not available for execution",
                    )
                run_cursor = connection.execute(
                    """
                    UPDATE tool_runs
                    SET status = 'running',
                        started_at = COALESCE(started_at, ?)
                    WHERE id = ? AND status = 'awaiting_approval'
                    """,
                    (started_at, run_id),
                )
                if run_cursor.rowcount != 1:
                    raise InvalidRequestError(
                        code="tool.run_not_awaiting_approval",
                        message="Tool run is not awaiting approval",
                    )
        except sqlite3.Error as exc:
            raise StorageError("Approved tool run could not be started") from exc
        return self.get(run_id)

    def finish(
        self,
        *,
        run_id: str,
        status: str,
        result: JsonObject | None,
        error: JsonObject | None,
        elapsed_ms: int,
    ) -> ToolRunRecord:
        """Persist a terminal run state."""

        result_json = None if result is None else encode_json_object(result)[0]
        error_json = None if error is None else encode_json_object(error)[0]
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    UPDATE tool_runs
                    SET status = ?,
                        result_json = ?,
                        error_json = ?,
                        finished_at = ?,
                        elapsed_ms = ?
                    WHERE id = ?
                    """,
                    (
                        status,
                        result_json,
                        error_json,
                        utc_now_text(),
                        elapsed_ms,
                        run_id,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Tool run result could not be stored") from exc
        return self.get(run_id)

    def link_artifact(
        self,
        *,
        run_id: str,
        artifact_id: str,
        ordinal: int,
    ) -> None:
        """Link an Artifact to a tool run."""

        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO tool_artifacts (
                        run_id,
                        artifact_id,
                        schema_version,
                        ordinal,
                        created_at
                    )
                    VALUES (?, ?, '1.0', ?, ?)
                    """,
                    (run_id, artifact_id, ordinal, utc_now_text()),
                )
        except sqlite3.Error as exc:
            raise StorageError("Tool artifact link could not be stored") from exc

    def interrupt_running(self) -> int:
        """Mark dangling running calls as interrupted after restart."""

        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    UPDATE tool_runs
                    SET status = 'interrupted', finished_at = ?
                    WHERE status = 'running'
                    """,
                    (utc_now_text(),),
                )
        except sqlite3.Error as exc:
            raise StorageError("Interrupted tool runs could not be marked") from exc
        return cursor.rowcount


_SELECT_RUN = """
SELECT
    id,
    case_id,
    task_id,
    schema_version,
    tool,
    action,
    risk,
    status,
    requester,
    role,
    idempotency_key,
    request_json,
    request_sha256,
    result_json,
    error_json,
    created_at,
    started_at,
    finished_at,
    elapsed_ms
FROM tool_runs
"""


def _row_to_run(row: sqlite3.Row) -> ToolRunRecord:
    try:
        request = decode_json_object(str(row["request_json"]))
        result = None if row["result_json"] is None else decode_json_object(str(row["result_json"]))
        error = None if row["error_json"] is None else decode_json_object(str(row["error_json"]))
    except (TypeError, ValueError) as exc:
        raise StorageError("Stored tool run JSON is invalid") from exc
    task_id = row["task_id"]
    started_at = row["started_at"]
    finished_at = row["finished_at"]
    elapsed_ms = row["elapsed_ms"]
    return ToolRunRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        task_id=None if task_id is None else str(task_id),
        schema_version=str(row["schema_version"]),
        tool=str(row["tool"]),
        action=str(row["action"]),
        risk=str(row["risk"]),
        status=str(row["status"]),
        requester=str(row["requester"]),
        role=str(row["role"]),
        idempotency_key=str(row["idempotency_key"]),
        request=request,
        request_sha256=str(row["request_sha256"]),
        result=result,
        error=error,
        created_at=str(row["created_at"]),
        started_at=None if started_at is None else str(started_at),
        finished_at=None if finished_at is None else str(finished_at),
        elapsed_ms=None if elapsed_ms is None else int(elapsed_ms),
    )

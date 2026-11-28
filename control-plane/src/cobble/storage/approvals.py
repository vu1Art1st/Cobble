"""Persisted single-use tool approvals."""

import sqlite3
from dataclasses import dataclass
from uuid import uuid4

from cobble.errors import ConflictError, InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import encode_json_object
from cobble.storage.values import require_text, utc_now_text


@dataclass(frozen=True, slots=True)
class ApprovalRecord:
    """One tool action approval decision."""

    id: str
    case_id: str
    run_id: str
    schema_version: str
    tool: str
    action: str
    risk: str
    requester: str
    role: str
    arguments_summary: str
    arguments_sha256: str
    status: str
    reason: str
    decided_by: str | None
    created_at: str
    decided_at: str | None
    consumed_at: str | None


class ApprovalRepository:
    """Create, decide, and consume case-bound approvals."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def create_pending(
        self,
        *,
        run_id: str,
        case_id: str,
        tool: str,
        action: str,
        risk: str,
        requester: str,
        role: str,
        arguments_summary: str,
        arguments_sha256: str,
    ) -> ApprovalRecord:
        """Create one pending approval for a run."""

        normalized_summary = require_text(
            arguments_summary,
            field="approval_arguments_summary",
            max_length=1000,
        )
        try:
            with self._database.transaction() as connection:
                existing = connection.execute(
                    "SELECT id FROM approvals WHERE run_id = ? AND status = 'pending'",
                    (run_id,),
                ).fetchone()
                if existing is None:
                    connection.execute(
                        """
                        INSERT INTO approvals (
                            id,
                            case_id,
                            run_id,
                            schema_version,
                            tool,
                            action,
                            risk,
                            requester,
                            role,
                            arguments_summary,
                            arguments_sha256,
                            status,
                            reason,
                            created_at
                        )
                        VALUES (?, ?, ?, '1.0', ?, ?, ?, ?, ?, ?, ?, 'pending', '', ?)
                        """,
                        (
                            f"approval_{uuid4().hex}",
                            case_id,
                            run_id,
                            tool,
                            action,
                            risk,
                            requester,
                            role,
                            normalized_summary,
                            arguments_sha256,
                            utc_now_text(),
                        ),
                    )
                    existing = connection.execute(
                        "SELECT id FROM approvals WHERE run_id = ? AND status = 'pending'",
                        (run_id,),
                    ).fetchone()
                row = connection.execute(
                    f"{_SELECT_APPROVAL} WHERE id = ?",
                    (str(existing["id"]),),
                ).fetchone()
        except sqlite3.Error as exc:
            raise StorageError("Approval could not be created") from exc
        if row is None:
            raise StorageError("Approval metadata was not persisted")
        return _row_to_approval(row)

    def get(self, approval_id: str) -> ApprovalRecord:
        """Read one approval."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"{_SELECT_APPROVAL} WHERE id = ?",
                (approval_id,),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="approval.not_found",
                message="Approval was not found",
            )
        return _row_to_approval(row)

    def decide(
        self,
        *,
        approval_id: str,
        decision: str,
        actor: str,
        reason: str,
        arguments_sha256: str,
    ) -> ApprovalRecord:
        """Approve or reject a pending request.

        The caller must echo the digest of the arguments it reviewed. Deciding by
        approval id alone is refused, so a decision can never be applied to a
        request whose arguments changed after they were shown.
        """

        if decision not in {"approved", "rejected"}:
            raise InvalidRequestError(
                code="approval.decision_invalid",
                message="Approval decision must be approved or rejected",
            )
        normalized_actor = require_text(actor, field="approval_actor", max_length=128)
        normalized_reason = reason.strip()[:4000]
        try:
            with self._database.transaction() as connection:
                approval_row = connection.execute(
                    "SELECT run_id, arguments_sha256 FROM approvals WHERE id = ?",
                    (approval_id,),
                ).fetchone()
                if approval_row is None:
                    raise ResourceNotFoundError(
                        code="approval.not_found",
                        message="Approval was not found",
                    )
                if str(approval_row["arguments_sha256"]) != arguments_sha256:
                    raise ConflictError(
                        code="approval.arguments_mismatch",
                        message=(
                            "arguments_sha256 does not match the pending approval; "
                            "re-read the approval and decide on the arguments shown"
                        ),
                    )
                cursor = connection.execute(
                    """
                    UPDATE approvals
                    SET status = ?,
                        reason = ?,
                        decided_by = ?,
                        decided_at = ?
                    WHERE id = ? AND status = 'pending'
                    """,
                    (
                        decision,
                        normalized_reason,
                        normalized_actor,
                        utc_now_text(),
                        approval_id,
                    ),
                )
                if cursor.rowcount != 1:
                    raise InvalidRequestError(
                        code="approval.not_pending",
                        message="Approval is no longer pending",
                    )
                if decision == "rejected":
                    rejected_error = encode_json_object(
                        {
                            "code": "approval.rejected",
                            "category": "approval",
                            "message": "Tool action was rejected by a local reviewer",
                            "retryable": False,
                        }
                    )[0]
                    connection.execute(
                        """
                        UPDATE tool_runs
                        SET status = 'failed',
                            error_json = ?,
                            finished_at = ?,
                            elapsed_ms = 0
                        WHERE id = ? AND status = 'awaiting_approval'
                        """,
                        (rejected_error, utc_now_text(), str(approval_row["run_id"])),
                    )
        except sqlite3.Error as exc:
            raise StorageError("Approval decision could not be stored") from exc
        return self.get(approval_id)

    def find_approved_for_run(self, run_id: str) -> ApprovalRecord | None:
        """Find an unconsumed approval bound to one tool run."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"""
                {_SELECT_APPROVAL}
                WHERE run_id = ?
                  AND status = 'approved'
                  AND consumed_at IS NULL
                ORDER BY decided_at DESC
                LIMIT 1
                """,
                (run_id,),
            ).fetchone()
        return None if row is None else _row_to_approval(row)

    def find_pending_for_run(self, run_id: str) -> ApprovalRecord | None:
        """Find the pending approval for one tool run."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"{_SELECT_APPROVAL} WHERE run_id = ? AND status = 'pending'",
                (run_id,),
            ).fetchone()
        return None if row is None else _row_to_approval(row)

    def latest_for_run(self, run_id: str) -> ApprovalRecord | None:
        """Find the newest approval record for one run."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"""
                {_SELECT_APPROVAL}
                WHERE run_id = ?
                ORDER BY created_at DESC
                LIMIT 1
                """,
                (run_id,),
            ).fetchone()
        return None if row is None else _row_to_approval(row)

    def consume(self, approval_id: str) -> ApprovalRecord:
        """Consume an approved record exactly once."""

        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    UPDATE approvals
                    SET consumed_at = ?
                    WHERE id = ?
                      AND status = 'approved'
                      AND consumed_at IS NULL
                    """,
                    (utc_now_text(), approval_id),
                )
                if cursor.rowcount != 1:
                    raise InvalidRequestError(
                        code="approval.consumed",
                        message="Approval is not available for execution",
                    )
        except sqlite3.Error as exc:
            raise StorageError("Approval could not be consumed") from exc
        return self.get(approval_id)

    def list(self, *, case_id: str, status: str | None = None) -> tuple[ApprovalRecord, ...]:
        """List approvals inside one case."""

        parameters: list[object] = [case_id]
        query = f"{_SELECT_APPROVAL} WHERE case_id = ?"
        if status is not None:
            query += " AND status = ?"
            parameters.append(status)
        query += " ORDER BY created_at DESC, id"
        with self._database.connect() as connection:
            rows = connection.execute(query, tuple(parameters)).fetchall()
        return tuple(_row_to_approval(row) for row in rows)


_SELECT_APPROVAL = """
SELECT
    id,
    case_id,
    run_id,
    schema_version,
    tool,
    action,
    risk,
    requester,
    role,
    arguments_summary,
    arguments_sha256,
    status,
    reason,
    decided_by,
    created_at,
    decided_at,
    consumed_at
FROM approvals
"""


def _row_to_approval(row: sqlite3.Row) -> ApprovalRecord:
    decided_by = row["decided_by"]
    decided_at = row["decided_at"]
    consumed_at = row["consumed_at"]
    return ApprovalRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        run_id=str(row["run_id"]),
        schema_version=str(row["schema_version"]),
        tool=str(row["tool"]),
        action=str(row["action"]),
        risk=str(row["risk"]),
        requester=str(row["requester"]),
        role=str(row["role"]),
        arguments_summary=str(row["arguments_summary"]),
        arguments_sha256=str(row["arguments_sha256"]),
        status=str(row["status"]),
        reason=str(row["reason"]),
        decided_by=None if decided_by is None else str(decided_by),
        created_at=str(row["created_at"]),
        decided_at=None if decided_at is None else str(decided_at),
        consumed_at=None if consumed_at is None else str(consumed_at),
    )

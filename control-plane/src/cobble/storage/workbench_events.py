"""Append-only Workbench event persistence."""

import sqlite3
from dataclasses import dataclass
from uuid import uuid4

from cobble.errors import InvalidRequestError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import require_text, utc_now_text

_SCOPE_KINDS = frozenset({"global", "project", "case", "session", "task"})
_EVENT_TYPES = frozenset(
    {
        "project.created",
        "project.updated",
        "project.archived",
        "challenge.created",
        "challenge.updated",
        "challenge.archived",
        "challenge.imported",
        "case.created",
        "session.renamed",
        "turn.cancel_requested",
        "approval.decided",
        "task.paused",
        "task.resumed",
        "task.cancelled",
        "task.retry_requested",
        "config.secret_ref_set",
        "config.secret_ref_removed",
        "settings.updated",
        "config.validation_started",
        "config.validation_succeeded",
        "config.validation_failed",
        "config.activated",
        "config.rolled_back",
        "config.deleted",
        "report.started",
        "report.completed",
        "report.failed",
        "mcp_tool.approved",
        "mcp_tool.rejected",
        "candidate.created",
        "candidate.grounded",
        "candidate.rejected",
        "submission.recorded",
        "report.lease_taken_over",
        "report.lease_reclaimed",
        "report.lease_lost",
    }
)


@dataclass(frozen=True, slots=True)
class WorkbenchEventRecord:
    id: str
    stream_epoch: str
    seq: int
    scope_kind: str
    project_id: str | None
    challenge_id: str | None
    case_id: str | None
    session_id: str | None
    task_id: str | None
    subject_type: str
    subject_id: str
    correlation_id: str
    event_type: str
    payload: JsonObject
    payload_sha256: str
    created_at: str


class WorkbenchEventRepository:
    """Allocate one monotonic sequence and persist append-only events."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def append(
        self,
        *,
        scope_kind: str,
        subject_type: str,
        subject_id: str,
        correlation_id: str,
        event_type: str,
        payload: JsonObject,
        event_id: str | None = None,
        created_at: str | None = None,
        project_id: str | None = None,
        challenge_id: str | None = None,
        case_id: str | None = None,
        session_id: str | None = None,
        task_id: str | None = None,
    ) -> WorkbenchEventRecord:
        """Append one safe event. Secrets and raw tool output are caller errors.

        Passing `event_id` makes the append idempotent in that id: replaying an
        event that is already stored returns the stored record without consuming
        a sequence. This is how core-origin events are projected.
        """

        if scope_kind not in _SCOPE_KINDS:
            raise InvalidRequestError(
                code="event.scope_invalid",
                message="Workbench event scope is invalid",
            )
        if event_type not in _EVENT_TYPES:
            raise InvalidRequestError(
                code="event.type_invalid",
                message="Workbench event type is not registered",
            )
        normalized_subject_type = require_text(
            subject_type,
            field="event_subject_type",
            max_length=64,
        )
        normalized_subject_id = require_text(
            subject_id,
            field="event_subject_id",
            max_length=256,
        )
        normalized_correlation = require_text(
            correlation_id,
            field="event_correlation_id",
            max_length=256,
        )
        payload_copy = dict(payload)
        payload_json, payload_sha256 = encode_json_object(payload_copy)
        if len(payload_json.encode("utf-8")) > 64 * 1024:
            raise InvalidRequestError(
                code="event.payload_too_large",
                message="Workbench event payload exceeds 64 KiB",
            )
        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                if event_id is not None:
                    stored = connection.execute(
                        """
                        SELECT id, stream_epoch, seq, scope_kind, project_id, challenge_id,
                               case_id, session_id, task_id, subject_type, subject_id,
                               correlation_id, event_type, payload_json, payload_sha256,
                               created_at
                        FROM workbench_events WHERE id = ?
                        """,
                        (event_id,),
                    ).fetchone()
                    if stored is not None:
                        return _row_to_event(stored)
                state = connection.execute(
                    """
                    UPDATE workbench_stream_state
                    SET last_seq = last_seq + 1, updated_at = ?
                    WHERE id = 1
                    RETURNING stream_epoch, last_seq
                    """,
                    (now,),
                ).fetchone()
                if state is None:
                    raise StorageError("Workbench event stream state is missing")
                record = WorkbenchEventRecord(
                    id=event_id or f"evt_{uuid4().hex}",
                    stream_epoch=str(state["stream_epoch"]),
                    seq=int(state["last_seq"]),
                    scope_kind=scope_kind,
                    project_id=project_id,
                    challenge_id=challenge_id,
                    case_id=case_id,
                    session_id=session_id,
                    task_id=task_id,
                    subject_type=normalized_subject_type,
                    subject_id=normalized_subject_id,
                    correlation_id=normalized_correlation,
                    event_type=event_type,
                    payload=payload_copy,
                    payload_sha256=payload_sha256,
                    created_at=created_at or now,
                )
                connection.execute(
                    """
                    INSERT INTO workbench_events (
                        id, schema_version, stream_epoch, seq, scope_kind,
                        project_id, challenge_id, case_id, session_id, task_id,
                        subject_type, subject_id, correlation_id, event_type,
                        payload_json, payload_sha256, created_at
                    )
                    VALUES (?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        record.id,
                        record.stream_epoch,
                        record.seq,
                        record.scope_kind,
                        record.project_id,
                        record.challenge_id,
                        record.case_id,
                        record.session_id,
                        record.task_id,
                        record.subject_type,
                        record.subject_id,
                        record.correlation_id,
                        record.event_type,
                        payload_json,
                        record.payload_sha256,
                        record.created_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Workbench event could not be appended") from exc
        return record

    def list_after(
        self,
        *,
        scope_kind: str,
        after_seq: int,
        limit: int = 500,
        project_id: str | None = None,
        challenge_id: str | None = None,
        case_id: str | None = None,
        session_id: str | None = None,
        task_id: str | None = None,
    ) -> tuple[WorkbenchEventRecord, ...]:
        """Read one exact scope after a sequence high-water mark."""

        if scope_kind not in _SCOPE_KINDS:
            raise InvalidRequestError(
                code="event.scope_invalid",
                message="Workbench event scope is invalid",
            )
        if after_seq < 0:
            raise InvalidRequestError(
                code="event.sequence_invalid",
                message="Last-Event-ID sequence must be non-negative",
            )
        filters = ["scope_kind = ?", "seq > ?"]
        parameters: list[object] = [scope_kind, after_seq]
        for column, value in (
            ("project_id", project_id),
            ("challenge_id", challenge_id),
            ("case_id", case_id),
            ("session_id", session_id),
            ("task_id", task_id),
        ):
            if value is not None:
                filters.append(f"{column} = ?")
                parameters.append(value)
        parameters.append(max(1, min(limit, 2000)))
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT id, stream_epoch, seq, scope_kind, project_id, challenge_id,
                       case_id, session_id, task_id, subject_type, subject_id,
                       correlation_id, event_type, payload_json, payload_sha256, created_at
                FROM workbench_events
                WHERE {" AND ".join(filters)}
                ORDER BY seq
                LIMIT ?
                """,
                tuple(parameters),
            ).fetchall()
        return tuple(_row_to_event(row) for row in rows)

    def current_epoch(self) -> str:
        """Return the durable stream epoch used by Last-Event-ID."""

        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT stream_epoch FROM workbench_stream_state WHERE id = 1"
            ).fetchone()
        if row is None:
            raise StorageError("Workbench event stream state is missing")
        return str(row["stream_epoch"])


def _row_to_event(row: sqlite3.Row) -> WorkbenchEventRecord:
    return WorkbenchEventRecord(
        id=str(row["id"]),
        stream_epoch=str(row["stream_epoch"]),
        seq=int(row["seq"]),
        scope_kind=str(row["scope_kind"]),
        project_id=_optional_text(row["project_id"]),
        challenge_id=_optional_text(row["challenge_id"]),
        case_id=_optional_text(row["case_id"]),
        session_id=_optional_text(row["session_id"]),
        task_id=_optional_text(row["task_id"]),
        subject_type=str(row["subject_type"]),
        subject_id=str(row["subject_id"]),
        correlation_id=str(row["correlation_id"]),
        event_type=str(row["event_type"]),
        payload=decode_json_object(str(row["payload_json"])),
        payload_sha256=str(row["payload_sha256"]),
        created_at=str(row["created_at"]),
    )


def _optional_text(value: object) -> str | None:
    return None if value is None else str(value)

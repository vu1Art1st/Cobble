"""Incremental DSH Session mirror persistence."""

import sqlite3
from dataclasses import dataclass
from hashlib import sha256
from typing import cast
from uuid import uuid4

from cobble.errors import InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import utc_now_text

GENESIS_SESSION_HASH = sha256(b"").hexdigest()


@dataclass(frozen=True, slots=True)
class DshSessionRecord:
    """Mirrored DSH Session metadata and cursor."""

    id: str
    schema_version: str
    format_version: int
    source_log_relative_path: str
    source_size_bytes: int
    source_sha256: str
    status: str
    created_at: str
    updated_at: str
    last_seq: int
    last_event_hash: str


@dataclass(frozen=True, slots=True)
class DshMirrorEventInput:
    """One redacted Session event awaiting persistence."""

    seq: int
    event_type: str
    event_time_ms: int
    payload_sha256: str
    meta: JsonObject


@dataclass(frozen=True, slots=True)
class DshMirrorEventRecord:
    """One mirrored, redacted Session event."""

    id: str
    session_id: str
    schema_version: str
    seq: int
    event_type: str
    event_time_ms: int
    payload_sha256: str
    meta: JsonObject
    prev_hash: str | None
    event_hash: str
    mirrored_at: str


@dataclass(frozen=True, slots=True)
class DshMirrorResult:
    """Outcome of one incremental mirror pass."""

    session_id: str
    source_log_relative_path: str
    new_event_count: int
    last_seq: int
    last_event_hash: str
    status: str


@dataclass(frozen=True, slots=True)
class DshSessionVerification:
    """Result of checking one mirrored Session event chain."""

    ok: bool
    event_count: int
    last_seq: int
    last_event_hash: str
    first_bad_seq: int | None = None
    reason: str | None = None


class DshSessionRepository:
    """Persist redacted Session events and their per-session hash chain."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def mirror(
        self,
        *,
        session_id: str,
        format_version: int,
        source_log_relative_path: str,
        source_size_bytes: int,
        source_sha256: str,
        status: str,
        events: tuple[DshMirrorEventInput, ...],
    ) -> DshMirrorResult:
        """Append new events and update the Session cursor atomically."""

        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                previous = self._read_session_row(connection, session_id)
                if previous is not None:
                    self._validate_previous_source(
                        previous,
                        source_log_relative_path=source_log_relative_path,
                        source_size_bytes=source_size_bytes,
                    )
                    last_seq = int(previous["last_seq"])
                    last_event_hash = str(previous["last_event_hash"])
                    created_at = str(previous["created_at"])
                else:
                    last_seq = -1
                    last_event_hash = GENESIS_SESSION_HASH
                    created_at = now
                    connection.execute(
                        """
                        INSERT INTO dsh_sessions (
                            id,
                            schema_version,
                            format_version,
                            source_log_relative_path,
                            source_size_bytes,
                            source_sha256,
                            status,
                            created_at,
                            updated_at
                        )
                        VALUES (?, '1.0', ?, ?, ?, ?, ?, ?, ?)
                        """,
                        (
                            session_id,
                            format_version,
                            source_log_relative_path,
                            source_size_bytes,
                            source_sha256,
                            status,
                            created_at,
                            now,
                        ),
                    )
                new_event_count = 0
                for event in sorted(events, key=lambda item: item.seq):
                    if event.seq <= last_seq:
                        self._assert_existing_event_unchanged(
                            connection,
                            session_id=session_id,
                            event=event,
                        )
                        continue
                    if event.seq != last_seq + 1:
                        raise InvalidRequestError(
                            code="harness.session_sequence_gap",
                            message="DSH Session event sequence is not contiguous",
                        )
                    event_hash = self._append_event(
                        connection,
                        session_id=session_id,
                        event=event,
                        previous_hash=None if last_seq < 0 else last_event_hash,
                        mirrored_at=now,
                    )
                    last_seq = event.seq
                    last_event_hash = event_hash
                    new_event_count += 1
                self._write_cursor(
                    connection,
                    session_id=session_id,
                    last_seq=last_seq,
                    last_event_hash=last_event_hash,
                )
                connection.execute(
                    """
                    UPDATE dsh_sessions
                    SET format_version = ?,
                        source_log_relative_path = ?,
                        source_size_bytes = ?,
                        source_sha256 = ?,
                        status = ?,
                        updated_at = ?
                    WHERE id = ?
                    """,
                    (
                        format_version,
                        source_log_relative_path,
                        source_size_bytes,
                        source_sha256,
                        status,
                        now,
                        session_id,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("DSH Session mirror could not be updated") from exc
        return DshMirrorResult(
            session_id=session_id,
            source_log_relative_path=source_log_relative_path,
            new_event_count=new_event_count,
            last_seq=last_seq,
            last_event_hash=last_event_hash,
            status=status,
        )

    def get(self, session_id: str) -> DshSessionRecord:
        """Read one mirrored Session."""

        with self._database.connect() as connection:
            row = self._read_session_row(connection, session_id)
        if row is None:
            raise ResourceNotFoundError(
                code="harness.session_not_mirrored",
                message="DSH Session has not been mirrored",
            )
        return _row_to_session(row)

    def list_events(
        self,
        *,
        session_id: str,
        after_seq: int = -1,
        limit: int = 200,
    ) -> tuple[DshMirrorEventRecord, ...]:
        """List redacted events after a sequence number."""

        bounded_limit = max(1, min(limit, 500))
        with self._database.connect() as connection:
            self.get(session_id)
            rows = connection.execute(
                """
                SELECT
                    id,
                    session_id,
                    schema_version,
                    seq,
                    event_type,
                    event_time_ms,
                    payload_sha256,
                    meta_json,
                    prev_hash,
                    event_hash,
                    mirrored_at
                FROM dsh_session_events
                WHERE session_id = ? AND seq > ?
                ORDER BY seq
                LIMIT ?
                """,
                (session_id, after_seq, bounded_limit),
            ).fetchall()
        return tuple(_row_to_event(row) for row in rows)

    def verify(self, session_id: str) -> DshSessionVerification:
        """Verify sequence and hash-chain integrity for one mirrored Session."""

        session = self.get(session_id)
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT
                    id,
                    session_id,
                    schema_version,
                    seq,
                    event_type,
                    event_time_ms,
                    payload_sha256,
                    meta_json,
                    prev_hash,
                    event_hash,
                    mirrored_at
                FROM dsh_session_events
                WHERE session_id = ?
                ORDER BY seq
                """,
                (session_id,),
            ).fetchall()
        previous_hash: str | None = None
        for expected_seq, row in enumerate(rows):
            event = _row_to_event(row)
            if event.seq != expected_seq:
                return _failed_verification(rows, expected_seq, "sequence_gap")
            if event.prev_hash != previous_hash:
                return _failed_verification(rows, event.seq, "previous_hash_mismatch")
            expected_hash = _event_hash(
                session_id=session_id,
                event=DshMirrorEventInput(
                    seq=event.seq,
                    event_type=event.event_type,
                    event_time_ms=event.event_time_ms,
                    payload_sha256=event.payload_sha256,
                    meta=event.meta,
                ),
                previous_hash=event.prev_hash,
            )
            if expected_hash != event.event_hash:
                return _failed_verification(rows, event.seq, "event_hash_mismatch")
            previous_hash = event.event_hash
        if session.last_seq != len(rows) - 1 or session.last_event_hash != (
            previous_hash or GENESIS_SESSION_HASH
        ):
            return _failed_verification(
                rows,
                max(0, len(rows) - 1),
                "cursor_mismatch",
            )
        return DshSessionVerification(
            ok=True,
            event_count=len(rows),
            last_seq=session.last_seq,
            last_event_hash=session.last_event_hash,
        )

    def _read_session_row(
        self,
        connection: sqlite3.Connection,
        session_id: str,
    ) -> sqlite3.Row | None:
        row = connection.execute(
            """
            SELECT
                s.id,
                s.schema_version,
                s.format_version,
                s.source_log_relative_path,
                s.source_size_bytes,
                s.source_sha256,
                s.status,
                s.created_at,
                s.updated_at,
                c.last_seq,
                c.last_event_hash
            FROM dsh_sessions AS s
            JOIN dsh_session_cursors AS c ON c.session_id = s.id
            WHERE s.id = ?
            """,
            (session_id,),
        ).fetchone()
        return cast("sqlite3.Row | None", row)

    def _validate_previous_source(
        self,
        row: sqlite3.Row,
        *,
        source_log_relative_path: str,
        source_size_bytes: int,
    ) -> None:
        if str(row["source_log_relative_path"]) != source_log_relative_path:
            raise InvalidRequestError(
                code="harness.session_source_changed",
                message="Mirrored DSH Session source path changed",
            )
        if source_size_bytes < int(row["source_size_bytes"]):
            raise InvalidRequestError(
                code="harness.session_source_truncated",
                message="DSH Session source file was truncated",
            )

    def _append_event(
        self,
        connection: sqlite3.Connection,
        *,
        session_id: str,
        event: DshMirrorEventInput,
        previous_hash: str | None,
        mirrored_at: str,
    ) -> str:
        meta_json, _ = encode_json_object(event.meta)
        event_hash = _event_hash(
            session_id=session_id,
            event=event,
            previous_hash=previous_hash,
        )
        connection.execute(
            """
            INSERT INTO dsh_session_events (
                id,
                session_id,
                schema_version,
                seq,
                event_type,
                event_time_ms,
                payload_sha256,
                meta_json,
                prev_hash,
                event_hash,
                mirrored_at
            )
            VALUES (?, ?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                f"dshe_{uuid4().hex}",
                session_id,
                event.seq,
                event.event_type,
                event.event_time_ms,
                event.payload_sha256,
                meta_json,
                previous_hash,
                event_hash,
                mirrored_at,
            ),
        )
        return event_hash

    def _assert_existing_event_unchanged(
        self,
        connection: sqlite3.Connection,
        *,
        session_id: str,
        event: DshMirrorEventInput,
    ) -> None:
        row = connection.execute(
            """
            SELECT event_type, event_time_ms, payload_sha256
            FROM dsh_session_events
            WHERE session_id = ? AND seq = ?
            """,
            (session_id, event.seq),
        ).fetchone()
        if row is None:
            raise InvalidRequestError(
                code="harness.session_cursor_invalid",
                message="DSH Session cursor points past missing mirrored events",
            )
        if (
            str(row["event_type"]) != event.event_type
            or int(row["event_time_ms"]) != event.event_time_ms
            or str(row["payload_sha256"]) != event.payload_sha256
        ):
            raise InvalidRequestError(
                code="harness.session_event_rewritten",
                message="DSH Session event content changed after mirroring",
            )

    def _write_cursor(
        self,
        connection: sqlite3.Connection,
        session_id: str,
        last_seq: int,
        last_event_hash: str,
    ) -> None:
        connection.execute(
            """
            INSERT INTO dsh_session_cursors (
                session_id,
                schema_version,
                last_seq,
                last_event_hash,
                updated_at
            )
            VALUES (?, '1.0', ?, ?, ?)
            ON CONFLICT (session_id) DO UPDATE SET
                last_seq = excluded.last_seq,
                last_event_hash = excluded.last_event_hash,
                updated_at = excluded.updated_at
            """,
            (session_id, last_seq, last_event_hash, utc_now_text()),
        )


def _event_hash(
    *,
    session_id: str,
    event: DshMirrorEventInput,
    previous_hash: str | None,
) -> str:
    material: JsonObject = {
        "event_time_ms": event.event_time_ms,
        "event_type": event.event_type,
        "meta": event.meta,
        "payload_sha256": event.payload_sha256,
        "seq": event.seq,
        "session_id": session_id,
    }
    encoded, _ = encode_json_object(material)
    return sha256(f"{previous_hash or ''}{encoded}".encode()).hexdigest()


def _row_to_session(row: sqlite3.Row) -> DshSessionRecord:
    return DshSessionRecord(
        id=str(row["id"]),
        schema_version=str(row["schema_version"]),
        format_version=int(row["format_version"]),
        source_log_relative_path=str(row["source_log_relative_path"]),
        source_size_bytes=int(row["source_size_bytes"]),
        source_sha256=str(row["source_sha256"]),
        status=str(row["status"]),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
        last_seq=int(row["last_seq"]),
        last_event_hash=str(row["last_event_hash"]),
    )


def _row_to_event(row: sqlite3.Row) -> DshMirrorEventRecord:
    try:
        meta = decode_json_object(str(row["meta_json"]))
    except (TypeError, ValueError) as exc:
        raise StorageError("Stored DSH event metadata is invalid") from exc
    previous_hash = row["prev_hash"]
    return DshMirrorEventRecord(
        id=str(row["id"]),
        session_id=str(row["session_id"]),
        schema_version=str(row["schema_version"]),
        seq=int(row["seq"]),
        event_type=str(row["event_type"]),
        event_time_ms=int(row["event_time_ms"]),
        payload_sha256=str(row["payload_sha256"]),
        meta=meta,
        prev_hash=None if previous_hash is None else str(previous_hash),
        event_hash=str(row["event_hash"]),
        mirrored_at=str(row["mirrored_at"]),
    )


def _failed_verification(
    rows: list[sqlite3.Row],
    first_bad_seq: int,
    reason: str,
) -> DshSessionVerification:
    last_seq = len(rows) - 1
    last_hash = GENESIS_SESSION_HASH
    if rows:
        last_hash = str(rows[-1]["event_hash"])
    return DshSessionVerification(
        ok=False,
        event_count=len(rows),
        last_seq=last_seq,
        last_event_hash=last_hash,
        first_bad_seq=first_bad_seq,
        reason=reason,
    )

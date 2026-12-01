"""Append-only case audit chain."""

import sqlite3
from dataclasses import dataclass
from hashlib import sha256
from uuid import uuid4

from cobble.errors import ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import require_text, utc_now_text


@dataclass(frozen=True, slots=True)
class AuditEventRecord:
    """One immutable case audit event."""

    id: str
    case_id: str
    schema_version: str
    seq: int
    kind: str
    actor: str
    payload: JsonObject
    payload_sha256: str
    prev_hash: str | None
    event_hash: str
    created_at: str


@dataclass(frozen=True, slots=True)
class AuditVerification:
    """Result of verifying one case audit chain."""

    ok: bool
    event_count: int
    last_seq: int
    last_hash: str | None
    first_bad_seq: int | None = None
    reason: str | None = None


class AuditRepository:
    """Append and verify a case-scoped hash chain."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def append(
        self,
        *,
        case_id: str,
        kind: str,
        actor: str,
        payload: JsonObject,
    ) -> AuditEventRecord:
        """Append one canonical event linked to the current case head."""

        event_id = f"audit_{uuid4().hex}"
        normalized_kind = require_text(kind, field="audit_kind", max_length=128)
        normalized_actor = require_text(actor, field="audit_actor", max_length=128)
        payload_copy = dict(payload)
        payload_json, payload_sha256 = encode_json_object(payload_copy)
        created_at = utc_now_text()
        try:
            with self._database.transaction() as connection:
                case_row = connection.execute(
                    "SELECT id FROM cases WHERE id = ?",
                    (case_id,),
                ).fetchone()
                if case_row is None:
                    raise ResourceNotFoundError(
                        code="case.not_found",
                        message="Case was not found",
                    )
                head = connection.execute(
                    """
                    SELECT seq, event_hash
                    FROM audit_events
                    WHERE case_id = ?
                    ORDER BY seq DESC
                    LIMIT 1
                    """,
                    (case_id,),
                ).fetchone()
                seq = 1 if head is None else int(head["seq"]) + 1
                prev_hash = None if head is None else str(head["event_hash"])
                event_hash = _event_hash(
                    event_id=event_id,
                    case_id=case_id,
                    schema_version="1.0",
                    seq=seq,
                    kind=normalized_kind,
                    actor=normalized_actor,
                    payload=payload_copy,
                    payload_sha256=payload_sha256,
                    prev_hash=prev_hash,
                    created_at=created_at,
                )
                connection.execute(
                    """
                    INSERT INTO audit_events (
                        id,
                        case_id,
                        schema_version,
                        seq,
                        kind,
                        actor,
                        payload_json,
                        payload_sha256,
                        prev_hash,
                        event_hash,
                        created_at
                    )
                    VALUES (?, ?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        event_id,
                        case_id,
                        seq,
                        normalized_kind,
                        normalized_actor,
                        payload_json,
                        payload_sha256,
                        prev_hash,
                        event_hash,
                        created_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Audit event could not be appended") from exc
        return AuditEventRecord(
            id=event_id,
            case_id=case_id,
            schema_version="1.0",
            seq=seq,
            kind=normalized_kind,
            actor=normalized_actor,
            payload=payload_copy,
            payload_sha256=payload_sha256,
            prev_hash=prev_hash,
            event_hash=event_hash,
            created_at=created_at,
        )

    def list_events(self, case_id: str) -> tuple[AuditEventRecord, ...]:
        """List a case audit chain in sequence order."""

        with self._database.connect() as connection:
            rows = connection.execute(
                f"{_SELECT_AUDIT} WHERE case_id = ? ORDER BY seq",
                (case_id,),
            ).fetchall()
        return tuple(_row_to_audit(row) for row in rows)

    def verify(self, case_id: str) -> AuditVerification:
        """Verify sequence, payload, previous-hash, and event-hash integrity."""

        events = self.list_events(case_id)
        previous_hash: str | None = None
        for expected_seq, event in enumerate(events, start=1):
            if event.seq != expected_seq:
                return _failed_verification(events, expected_seq, "sequence_gap")
            if event.prev_hash != previous_hash:
                return _failed_verification(events, event.seq, "previous_hash_mismatch")
            try:
                payload_json, payload_sha256 = encode_json_object(event.payload)
            except (TypeError, ValueError):
                return _failed_verification(events, event.seq, "payload_invalid")
            del payload_json
            if payload_sha256 != event.payload_sha256:
                return _failed_verification(events, event.seq, "payload_hash_mismatch")
            expected_hash = _event_hash(
                event_id=event.id,
                case_id=event.case_id,
                schema_version=event.schema_version,
                seq=event.seq,
                kind=event.kind,
                actor=event.actor,
                payload=event.payload,
                payload_sha256=event.payload_sha256,
                prev_hash=event.prev_hash,
                created_at=event.created_at,
            )
            if expected_hash != event.event_hash:
                return _failed_verification(events, event.seq, "event_hash_mismatch")
            previous_hash = event.event_hash
        return AuditVerification(
            ok=True,
            event_count=len(events),
            last_seq=events[-1].seq if events else 0,
            last_hash=events[-1].event_hash if events else None,
        )


def _event_hash(
    *,
    event_id: str,
    case_id: str,
    schema_version: str,
    seq: int,
    kind: str,
    actor: str,
    payload: JsonObject,
    payload_sha256: str,
    prev_hash: str | None,
    created_at: str,
) -> str:
    material: JsonObject = {
        "actor": actor,
        "case_id": case_id,
        "created_at": created_at,
        "id": event_id,
        "kind": kind,
        "payload": payload,
        "payload_sha256": payload_sha256,
        "schema_version": schema_version,
        "seq": seq,
    }
    encoded, _ = encode_json_object(material)
    return sha256(f"{prev_hash or ''}{encoded}".encode()).hexdigest()


def _failed_verification(
    events: tuple[AuditEventRecord, ...],
    first_bad_seq: int,
    reason: str,
) -> AuditVerification:
    return AuditVerification(
        ok=False,
        event_count=len(events),
        last_seq=events[-1].seq if events else 0,
        last_hash=events[-1].event_hash if events else None,
        first_bad_seq=first_bad_seq,
        reason=reason,
    )


_SELECT_AUDIT = """
SELECT
    id,
    case_id,
    schema_version,
    seq,
    kind,
    actor,
    payload_json,
    payload_sha256,
    prev_hash,
    event_hash,
    created_at
FROM audit_events
"""


def _row_to_audit(row: sqlite3.Row) -> AuditEventRecord:
    try:
        payload = decode_json_object(str(row["payload_json"]))
    except (TypeError, ValueError) as exc:
        raise StorageError("Stored audit payload is invalid") from exc
    previous_hash = row["prev_hash"]
    return AuditEventRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        schema_version=str(row["schema_version"]),
        seq=int(row["seq"]),
        kind=str(row["kind"]),
        actor=str(row["actor"]),
        payload=payload,
        payload_sha256=str(row["payload_sha256"]),
        prev_hash=None if previous_hash is None else str(previous_hash),
        event_hash=str(row["event_hash"]),
        created_at=str(row["created_at"]),
    )


@dataclass(frozen=True, slots=True)
class GlobalAuditEventRecord:
    """One immutable audit event that belongs to no case."""

    id: str
    schema_version: str
    seq: int
    kind: str
    actor: str
    payload: JsonObject
    payload_sha256: str
    prev_hash: str | None
    event_hash: str
    created_at: str


class GlobalAuditRepository:
    """Append and verify the chain for acts that have no case.

    Approving an MCP tool schema is a global configuration decision: there is no
    case to file it under, and the case chain (`audit_events`) cannot hold it
    because its `case_id` is NOT NULL. This chain is the same construction over a
    constant scope, so a global decision is auditable on its own terms.
    """

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def append(self, *, kind: str, actor: str, payload: JsonObject) -> GlobalAuditEventRecord:
        """Append one event linked to the current global head."""

        event_id = f"gaudit_{uuid4().hex}"
        normalized_kind = require_text(kind, field="audit_kind", max_length=128)
        normalized_actor = require_text(actor, field="audit_actor", max_length=128)
        payload_copy = dict(payload)
        payload_json, payload_sha256 = encode_json_object(payload_copy)
        created_at = utc_now_text()
        try:
            with self._database.transaction() as connection:
                head = connection.execute(
                    "SELECT seq, event_hash FROM audit_global_events ORDER BY seq DESC LIMIT 1"
                ).fetchone()
                seq = 1 if head is None else int(head["seq"]) + 1
                prev_hash = None if head is None else str(head["event_hash"])
                event_hash = _global_event_hash(
                    event_id=event_id,
                    schema_version="1.0",
                    seq=seq,
                    kind=normalized_kind,
                    actor=normalized_actor,
                    payload=payload_copy,
                    payload_sha256=payload_sha256,
                    prev_hash=prev_hash,
                    created_at=created_at,
                )
                connection.execute(
                    "INSERT INTO audit_global_events ("
                    "id, schema_version, seq, kind, actor, payload_json, payload_sha256,"
                    " prev_hash, event_hash, created_at) "
                    "VALUES (?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?)",
                    (
                        event_id,
                        seq,
                        normalized_kind,
                        normalized_actor,
                        payload_json,
                        payload_sha256,
                        prev_hash,
                        event_hash,
                        created_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Global audit event could not be appended") from exc
        return GlobalAuditEventRecord(
            id=event_id,
            schema_version="1.0",
            seq=seq,
            kind=normalized_kind,
            actor=normalized_actor,
            payload=payload_copy,
            payload_sha256=payload_sha256,
            prev_hash=prev_hash,
            event_hash=event_hash,
            created_at=created_at,
        )

    def list_events(self) -> tuple[GlobalAuditEventRecord, ...]:
        """List the global chain in sequence order."""

        with self._database.connect() as connection:
            rows = connection.execute(f"{_SELECT_GLOBAL_AUDIT} ORDER BY seq").fetchall()
        return tuple(_row_to_global_audit(row) for row in rows)

    def verify(self) -> AuditVerification:
        """Verify sequence, payload, previous-hash, and event-hash integrity."""

        events = self.list_events()
        previous_hash: str | None = None
        for expected_seq, event in enumerate(events, start=1):
            if event.seq != expected_seq:
                return _failed_global_verification(events, expected_seq, "sequence_gap")
            if event.prev_hash != previous_hash:
                return _failed_global_verification(
                    events, event.seq, "previous_hash_mismatch"
                )
            try:
                _, payload_sha256 = encode_json_object(event.payload)
            except (TypeError, ValueError):
                return _failed_global_verification(events, event.seq, "payload_invalid")
            if payload_sha256 != event.payload_sha256:
                return _failed_global_verification(events, event.seq, "payload_hash_mismatch")
            expected_hash = _global_event_hash(
                event_id=event.id,
                schema_version=event.schema_version,
                seq=event.seq,
                kind=event.kind,
                actor=event.actor,
                payload=event.payload,
                payload_sha256=event.payload_sha256,
                prev_hash=event.prev_hash,
                created_at=event.created_at,
            )
            if expected_hash != event.event_hash:
                return _failed_global_verification(events, event.seq, "event_hash_mismatch")
            previous_hash = event.event_hash
        return AuditVerification(
            ok=True,
            event_count=len(events),
            last_seq=events[-1].seq if events else 0,
            last_hash=events[-1].event_hash if events else None,
        )


def _global_event_hash(
    *,
    event_id: str,
    schema_version: str,
    seq: int,
    kind: str,
    actor: str,
    payload: JsonObject,
    payload_sha256: str,
    prev_hash: str | None,
    created_at: str,
) -> str:
    material: JsonObject = {
        "actor": actor,
        "created_at": created_at,
        "id": event_id,
        "kind": kind,
        "payload": payload,
        "payload_sha256": payload_sha256,
        "schema_version": schema_version,
        "scope": "global",
        "seq": seq,
    }
    encoded, _ = encode_json_object(material)
    return sha256(f"{prev_hash or ''}{encoded}".encode()).hexdigest()


def _failed_global_verification(
    events: tuple[GlobalAuditEventRecord, ...],
    first_bad_seq: int,
    reason: str,
) -> AuditVerification:
    return AuditVerification(
        ok=False,
        event_count=len(events),
        last_seq=events[-1].seq if events else 0,
        last_hash=events[-1].event_hash if events else None,
        first_bad_seq=first_bad_seq,
        reason=reason,
    )


_SELECT_GLOBAL_AUDIT = """
SELECT
    id,
    schema_version,
    seq,
    kind,
    actor,
    payload_json,
    payload_sha256,
    prev_hash,
    event_hash,
    created_at
FROM audit_global_events
"""


def _row_to_global_audit(row: sqlite3.Row) -> GlobalAuditEventRecord:
    try:
        payload = decode_json_object(str(row["payload_json"]))
    except (TypeError, ValueError) as exc:
        raise StorageError("Stored global audit payload is invalid") from exc
    previous_hash = row["prev_hash"]
    return GlobalAuditEventRecord(
        id=str(row["id"]),
        schema_version=str(row["schema_version"]),
        seq=int(row["seq"]),
        kind=str(row["kind"]),
        actor=str(row["actor"]),
        payload=payload,
        payload_sha256=str(row["payload_sha256"]),
        prev_hash=None if previous_hash is None else str(previous_hash),
        event_hash=str(row["event_hash"]),
        created_at=str(row["created_at"]),
    )

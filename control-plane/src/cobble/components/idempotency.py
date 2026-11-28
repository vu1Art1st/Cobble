"""Durable Idempotency-Key reservation, completion, and replay."""

import json
import sqlite3
from collections.abc import Callable
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta
from hashlib import sha256
from typing import cast
from uuid import uuid4

from cobble.errors import ConflictError, InvalidRequestError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.values import utc_now_text

_RETENTION = timedelta(hours=25)
_MAX_RESPONSE_BYTES = 8 * 1024 * 1024


@dataclass(frozen=True, slots=True)
class IdempotencyRecord:
    id: str
    principal: str
    method: str
    route: str
    key: str
    request_sha256: str
    state: str
    response_status: int | None
    response_headers: dict[str, str]
    response_body: bytes | None
    created_at: str
    completed_at: str | None
    expires_at: str


@dataclass(frozen=True, slots=True)
class IdempotencyClaim:
    outcome: str
    record: IdempotencyRecord | None


class IdempotencyService:
    """Claim one key per principal+method+route before business mutation."""

    def __init__(
        self,
        database: SqliteDatabase,
        retention: Callable[[], timedelta] | None = None,
    ) -> None:
        self._database = database
        # Resolved per reservation so a settings change applies to the next write
        # instead of requiring a restart.
        self._retention = retention or (lambda: _RETENTION)

    def begin(
        self,
        *,
        principal: str,
        method: str,
        route: str,
        key: str,
        request_body: bytes,
    ) -> IdempotencyClaim:
        normalized_key = _key(key)
        normalized_principal = _bounded(principal, "idempotency.principal_invalid", 128)
        normalized_method = method.upper()
        if normalized_method not in {"POST", "PUT", "PATCH", "DELETE"}:
            raise InvalidRequestError(
                code="idempotency.method_invalid",
                message="Idempotency-Key is not supported for this method",
            )
        normalized_route = _bounded(route, "idempotency.route_invalid", 2048)
        request_sha256 = sha256(request_body).hexdigest()
        now = utc_now_text()
        expires_at = (datetime.now(UTC) + self._retention()).isoformat()
        try:
            with self._database.transaction() as connection:
                row = _find_row(
                    connection,
                    principal=normalized_principal,
                    method=normalized_method,
                    route=normalized_route,
                    key=normalized_key,
                )
                if row is None:
                    record_id = f"idem_{uuid4().hex}"
                    connection.execute(
                        """
                        INSERT INTO idempotency_records (
                            id, schema_version, principal, method, route,
                            idempotency_key, request_sha256, state, created_at, expires_at
                        )
                        VALUES (?, '1.0', ?, ?, ?, ?, ?, 'processing', ?, ?)
                        """,
                        (
                            record_id,
                            normalized_principal,
                            normalized_method,
                            normalized_route,
                            normalized_key,
                            request_sha256,
                            now,
                            expires_at,
                        ),
                    )
                    claimed_row = _find_row(
                        connection,
                        principal=normalized_principal,
                        method=normalized_method,
                        route=normalized_route,
                        key=normalized_key,
                    )
                    if claimed_row is None:
                        raise StorageError("Idempotency reservation was not persisted")
                    return IdempotencyClaim("claimed", _row_to_record(claimed_row))
                record = _row_to_record(row)
                if record.request_sha256 != request_sha256:
                    raise ConflictError(
                        code="idempotency.key_conflict",
                        message="Idempotency-Key was reused with a different request body",
                    )
                if record.state == "completed":
                    return IdempotencyClaim("replay", record)
                return IdempotencyClaim("in_progress", record)
        except sqlite3.Error as exc:
            raise StorageError("Idempotency reservation could not be stored") from exc

    def get(
        self,
        *,
        principal: str,
        method: str,
        route: str,
        key: str,
    ) -> IdempotencyRecord | None:
        with self._database.connect() as connection:
            row = _find_row(
                connection,
                principal=principal,
                method=method.upper(),
                route=route,
                key=key,
            )
        return None if row is None else _row_to_record(row)

    def complete(
        self,
        *,
        record_id: str,
        status_code: int,
        headers: dict[str, str],
        body: bytes,
    ) -> None:
        if len(body) > _MAX_RESPONSE_BYTES:
            raise StorageError("Idempotency response snapshot exceeds the safe limit")
        headers_json = json.dumps(
            headers, ensure_ascii=False, sort_keys=True, separators=(",", ":")
        )
        try:
            with self._database.transaction() as connection:
                updated = connection.execute(
                    """
                    UPDATE idempotency_records
                    SET state = 'completed', response_status = ?, response_headers_json = ?,
                        response_body = ?, completed_at = ?
                    WHERE id = ? AND state = 'processing'
                    """,
                    (status_code, headers_json, body, utc_now_text(), record_id),
                )
                if updated.rowcount != 1:
                    raise StorageError("Idempotency response could not be committed")
        except sqlite3.Error as exc:
            raise StorageError("Idempotency response could not be stored") from exc

    def release(self, *, record_id: str) -> None:
        """Remove an unfinished reservation after an unhandled request failure."""

        try:
            with self._database.transaction() as connection:
                connection.execute(
                    "DELETE FROM idempotency_records WHERE id = ? AND state = 'processing'",
                    (record_id,),
                )
        except sqlite3.Error as exc:
            raise StorageError("Idempotency reservation could not be released") from exc

    def purge_expired(self) -> None:
        """Delete only records whose retention window has elapsed."""

        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    "DELETE FROM idempotency_records WHERE expires_at < ?",
                    (now,),
                )
        except sqlite3.Error as exc:
            raise StorageError("Expired idempotency records could not be removed") from exc


def _find_row(
    connection: sqlite3.Connection,
    *,
    principal: str,
    method: str,
    route: str,
    key: str,
) -> sqlite3.Row | None:
    return cast(
        "sqlite3.Row | None",
        connection.execute(
            """
        SELECT id, principal, method, route, idempotency_key, request_sha256,
               state, response_status, response_headers_json, response_body,
               created_at, completed_at, expires_at
        FROM idempotency_records
        WHERE principal = ? AND method = ? AND route = ? AND idempotency_key = ?
        """,
            (principal, method, route, key),
        ).fetchone(),
    )


def _row_to_record(row: sqlite3.Row) -> IdempotencyRecord:
    headers_value = row["response_headers_json"]
    headers = json.loads(str(headers_value)) if headers_value is not None else {}
    return IdempotencyRecord(
        id=str(row["id"]),
        principal=str(row["principal"]),
        method=str(row["method"]),
        route=str(row["route"]),
        key=str(row["idempotency_key"]),
        request_sha256=str(row["request_sha256"]),
        state=str(row["state"]),
        response_status=(None if row["response_status"] is None else int(row["response_status"])),
        response_headers={str(key): str(value) for key, value in headers.items()},
        response_body=None if row["response_body"] is None else bytes(row["response_body"]),
        created_at=str(row["created_at"]),
        completed_at=None if row["completed_at"] is None else str(row["completed_at"]),
        expires_at=str(row["expires_at"]),
    )


def _key(value: str) -> str:
    normalized = value.strip()
    if not normalized or len(normalized) > 256:
        raise InvalidRequestError(
            code="idempotency.key_invalid",
            message="Idempotency-Key must contain 1 to 256 characters",
        )
    return normalized


def _bounded(value: str, code: str, limit: int) -> str:
    normalized = value.strip()
    if not normalized or len(normalized) > limit:
        raise InvalidRequestError(code=code, message="Request identity value is invalid")
    return normalized

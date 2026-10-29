"""Expiring single-writer lane leases."""

import sqlite3
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta

from cobble.errors import LeaseConflictError, ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase


@dataclass(frozen=True, slots=True)
class LeaseRecord:
    """Ownership of one writer lane."""

    lane_key: str
    owner_run_id: str
    case_id: str
    schema_version: str
    acquired_at: str
    expires_at: str


class LeaseRepository:
    """Acquire and release expiring writer lane ownership."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def acquire(
        self,
        *,
        lane_key: str,
        owner_run_id: str,
        case_id: str,
        ttl_ms: int,
    ) -> LeaseRecord:
        """Acquire a live lease or reject a conflicting owner."""

        now = datetime.now(UTC)
        acquired_at = now.isoformat()
        expires_at = (now + timedelta(milliseconds=max(1000, ttl_ms))).isoformat()
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    "DELETE FROM leases WHERE expires_at <= ?",
                    (acquired_at,),
                )
                existing = connection.execute(
                    "SELECT owner_run_id FROM leases WHERE lane_key = ?",
                    (lane_key,),
                ).fetchone()
                if existing is not None and str(existing["owner_run_id"]) != owner_run_id:
                    raise LeaseConflictError("Writer lane is held by another tool run")
                if existing is None:
                    connection.execute(
                        """
                        INSERT INTO leases (
                            lane_key,
                            owner_run_id,
                            case_id,
                            schema_version,
                            acquired_at,
                            expires_at
                        )
                        VALUES (?, ?, ?, '1.0', ?, ?)
                        """,
                        (lane_key, owner_run_id, case_id, acquired_at, expires_at),
                    )
                else:
                    connection.execute(
                        """
                        UPDATE leases
                        SET case_id = ?, acquired_at = ?, expires_at = ?
                        WHERE lane_key = ?
                        """,
                        (case_id, acquired_at, expires_at, lane_key),
                    )
                row = connection.execute(
                    f"{_SELECT_LEASE} WHERE lane_key = ?",
                    (lane_key,),
                ).fetchone()
        except sqlite3.Error as exc:
            raise StorageError("Writer lease could not be acquired") from exc
        if row is None:
            raise StorageError("Writer lease was not persisted")
        return _row_to_lease(row)

    def release(self, *, lane_key: str, owner_run_id: str) -> None:
        """Release a lease only when the owner matches."""

        try:
            with self._database.transaction() as connection:
                connection.execute(
                    "DELETE FROM leases WHERE lane_key = ? AND owner_run_id = ?",
                    (lane_key, owner_run_id),
                )
        except sqlite3.Error as exc:
            raise StorageError("Writer lease could not be released") from exc

    def release_all(self) -> int:
        """Release every lease after process-local owners have been interrupted."""

        try:
            with self._database.transaction() as connection:
                cursor = connection.execute("DELETE FROM leases")
        except sqlite3.Error as exc:
            raise StorageError("Writer leases could not be cleared") from exc
        return cursor.rowcount

    def get(self, lane_key: str) -> LeaseRecord:
        """Read one lease."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"{_SELECT_LEASE} WHERE lane_key = ?",
                (lane_key,),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="tool.lease_not_found",
                message="Writer lease was not found",
            )
        return _row_to_lease(row)


_SELECT_LEASE = """
SELECT
    lane_key,
    owner_run_id,
    case_id,
    schema_version,
    acquired_at,
    expires_at
FROM leases
"""


def _row_to_lease(row: sqlite3.Row) -> LeaseRecord:
    return LeaseRecord(
        lane_key=str(row["lane_key"]),
        owner_run_id=str(row["owner_run_id"]),
        case_id=str(row["case_id"]),
        schema_version=str(row["schema_version"]),
        acquired_at=str(row["acquired_at"]),
        expires_at=str(row["expires_at"]),
    )

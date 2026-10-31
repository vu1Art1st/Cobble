"""Case records and case-scoped SQL access."""

import re
import sqlite3
from dataclasses import dataclass
from uuid import uuid4

from cobble.errors import InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.values import require_text, utc_now_text


@dataclass(frozen=True, slots=True)
class CaseRecord:
    """Persisted reverse-engineering case."""

    id: str
    schema_version: str
    name: str
    scope: str
    status: str
    environment: str
    created_at: str
    updated_at: str


_CASE_ID_PATTERN = re.compile(r"case_[0-9a-f]{32}")


class CaseRepository:
    """Create and read locally scoped cases."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def create(
        self,
        *,
        name: str,
        scope: str,
        environment: str = "production",
        case_id: str | None = None,
    ) -> CaseRecord:
        """Create a case after validating user-visible fields."""

        normalized_name = require_text(name, field="case_name", max_length=120)
        normalized_scope = require_text(scope, field="case_scope", max_length=4000)
        if environment not in {"production", "test"}:
            raise InvalidRequestError(
                code="case.environment_invalid",
                message="Case environment must be production or test",
            )
        if case_id is not None and not _CASE_ID_PATTERN.fullmatch(case_id):
            raise InvalidRequestError(
                code="case.id_invalid",
                message="Case ID must use the local case_ prefix and hexadecimal characters",
            )
        now = utc_now_text()
        record = CaseRecord(
            id=case_id or f"case_{uuid4().hex}",
            schema_version="1.0",
            name=normalized_name,
            scope=normalized_scope,
            status="active",
            environment=environment,
            created_at=now,
            updated_at=now,
        )
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO cases (
                        id,
                        schema_version,
                        name,
                        scope,
                        status,
                        environment,
                        created_at,
                        updated_at
                    )
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        record.id,
                        record.schema_version,
                        record.name,
                        record.scope,
                        record.status,
                        record.environment,
                        record.created_at,
                        record.updated_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Case could not be stored") from exc
        return record

    def get(self, case_id: str) -> CaseRecord:
        """Read one case by ID."""

        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT
                    cases.id,
                    cases.schema_version,
                    cases.name,
                    cases.scope,
                    CASE
                        WHEN cases.status = 'archived' THEN 'archived'
                        WHEN (
                            SELECT tasks.status
                            FROM tasks
                            WHERE tasks.case_id = cases.id
                            ORDER BY tasks.created_at DESC, tasks.id DESC
                            LIMIT 1
                        ) = 'done' THEN 'completed'
                        ELSE cases.status
                    END AS status,
                    cases.environment,
                    cases.created_at,
                    cases.updated_at
                FROM cases
                WHERE cases.id = ?
                """,
                (case_id,),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="case.not_found",
                message="Case was not found",
            )
        return _row_to_case(row)

    def list(
        self,
        *,
        environment: str = "production",
        limit: int = 50,
        before_updated_at: str | None = None,
        before_id: str | None = None,
    ) -> tuple[CaseRecord, ...]:
        """List recently updated cases inside one environment."""

        if environment not in {"production", "test"}:
            raise InvalidRequestError(
                code="case.environment_invalid",
                message="Case environment must be production or test",
            )
        bounded_limit = max(1, min(limit, 200))
        cursor_clause = ""
        parameters: list[object] = [environment]
        if before_updated_at is not None and before_id is not None:
            cursor_clause = "AND (cases.updated_at < ? OR (cases.updated_at = ? AND cases.id < ?))"
            parameters.extend((before_updated_at, before_updated_at, before_id))
        parameters.append(bounded_limit)
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT
                    cases.id,
                    cases.schema_version,
                    cases.name,
                    cases.scope,
                    CASE
                        WHEN cases.status = 'archived' THEN 'archived'
                        WHEN (
                            SELECT tasks.status
                            FROM tasks
                            WHERE tasks.case_id = cases.id
                            ORDER BY tasks.created_at DESC, tasks.id DESC
                            LIMIT 1
                        ) = 'done' THEN 'completed'
                        ELSE cases.status
                    END AS status,
                    cases.environment,
                    cases.created_at,
                    cases.updated_at
                FROM cases
                WHERE cases.environment = ?
                {cursor_clause}
                ORDER BY cases.updated_at DESC, cases.id DESC
                LIMIT ?
                """,
                parameters,
            ).fetchall()
        return tuple(_row_to_case(row) for row in rows)


def _row_to_case(row: sqlite3.Row) -> CaseRecord:
    return CaseRecord(
        id=str(row["id"]),
        schema_version=str(row["schema_version"]),
        name=str(row["name"]),
        scope=str(row["scope"]),
        status=str(row["status"]),
        environment=str(row["environment"]),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
    )

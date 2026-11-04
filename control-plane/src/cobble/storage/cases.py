"""Case records and case-scoped SQL access."""

import re
import sqlite3
from dataclasses import dataclass
from hashlib import sha256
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
    project_id: str
    challenge_id: str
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
        project_id: str | None = None,
        challenge_id: str | None = None,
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
        resolved_case_id = case_id or f"case_{uuid4().hex}"
        try:
            with self._database.transaction() as connection:
                resolved_project_id, resolved_challenge_id = _resolve_case_scope(
                    connection,
                    case_id=resolved_case_id,
                    name=normalized_name,
                    scope=normalized_scope,
                    environment=environment,
                    project_id=project_id,
                    challenge_id=challenge_id,
                    now=now,
                )
                record = CaseRecord(
                    id=resolved_case_id,
                    schema_version="1.0",
                    name=normalized_name,
                    scope=normalized_scope,
                    status="active",
                    project_id=resolved_project_id,
                    challenge_id=resolved_challenge_id,
                    environment=environment,
                    created_at=now,
                    updated_at=now,
                )
                connection.execute(
                    """
                    INSERT INTO cases (
                        id,
                        schema_version,
                        name,
                        scope,
                        status,
                        project_id,
                        challenge_id,
                        environment,
                        created_at,
                        updated_at
                    )
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        record.id,
                        record.schema_version,
                        record.name,
                        record.scope,
                        record.status,
                        record.project_id,
                        record.challenge_id,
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
                    cases.project_id,
                    cases.challenge_id,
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
                    cases.project_id,
                    cases.challenge_id,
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
        project_id=str(row["project_id"]),
        challenge_id=str(row["challenge_id"]),
        environment=str(row["environment"]),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
    )


def _resolve_case_scope(
    connection: sqlite3.Connection,
    *,
    case_id: str,
    name: str,
    scope: str,
    environment: str,
    project_id: str | None,
    challenge_id: str | None,
    now: str,
) -> tuple[str, str]:
    if challenge_id is not None:
        row = connection.execute(
            """
            SELECT project_id, environment, status
            FROM challenges WHERE id = ?
            """,
            (challenge_id,),
        ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="challenge.not_found",
                message="Case challenge was not found",
            )
        resolved_project_id = str(row["project_id"])
        if project_id is not None and project_id != resolved_project_id:
            raise InvalidRequestError(
                code="case.scope_mismatch",
                message="Case project_id does not match the Challenge project",
            )
        if str(row["environment"]) != environment:
            raise InvalidRequestError(
                code="case.environment_mismatch",
                message="Case and Challenge environments must match",
            )
        if str(row["status"]) == "archived":
            raise InvalidRequestError(
                code="case.challenge_archived",
                message="A Case cannot be created for an archived Challenge",
            )
        return resolved_project_id, challenge_id

    resolved_project_id = project_id or f"prj_legacy_{environment}"
    project = connection.execute(
        "SELECT environment, status FROM projects WHERE id = ?",
        (resolved_project_id,),
    ).fetchone()
    if project is None:
        connection.execute(
            """
            INSERT INTO projects (
                id, schema_version, name, description, status, environment,
                default_model_id, default_agent_id, default_case_id, source,
                external_id, source_id, source_hash, projection_version, revision,
                created_at, updated_at
            )
            VALUES (?, '1.0', ?, '', 'active', ?, NULL, NULL, NULL,
                    'legacy_case_projection', NULL, ?, ?, 'legacy-case-v1', 1, ?, ?)
            """,
            (
                resolved_project_id,
                f"Legacy {environment.title()}",
                environment,
                f"legacy-{environment}",
                _legacy_source_hash(f"legacy-project|{environment}"),
                now,
                now,
            ),
        )
    elif str(project["environment"]) != environment or str(project["status"]) == "archived":
        raise InvalidRequestError(
            code="case.project_scope_invalid",
            message="Case project must be active and use the same environment",
        )

    resolved_challenge_id = f"chal_legacy_{case_id.removeprefix('case_')}"
    existing = connection.execute(
        "SELECT project_id, environment FROM challenges WHERE id = ?",
        (resolved_challenge_id,),
    ).fetchone()
    if existing is None:
        connection.execute(
            """
            INSERT INTO challenges (
                id, schema_version, project_id, environment, source, external_id,
                title, category, description, score, status, flag_format,
                submission_policy_json, source_id, source_hash, projection_version,
                revision, created_at, updated_at
            )
            VALUES (?, '1.0', ?, ?, 'legacy_case_projection', ?, ?, '', ?, 0,
                    'active', '', '{}', ?, ?, 'legacy-case-v1', 1, ?, ?)
            """,
            (
                resolved_challenge_id,
                resolved_project_id,
                environment,
                case_id,
                name,
                scope,
                case_id,
                _legacy_source_hash(f"{case_id}|{name}|{scope}|{environment}"),
                now,
                now,
            ),
        )
    elif (
        str(existing["project_id"]) != resolved_project_id
        or str(existing["environment"]) != environment
    ):
        raise InvalidRequestError(
            code="case.scope_mismatch",
            message="Legacy Challenge scope does not match the Case",
        )
    return resolved_project_id, resolved_challenge_id


def _legacy_source_hash(value: str) -> str:
    return sha256(value.encode("utf-8")).hexdigest()

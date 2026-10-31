"""Read-only projections for the Cobble Workbench BFF."""

import base64
import binascii
import json
import sqlite3
from collections.abc import Sequence
from dataclasses import dataclass
from typing import Protocol

from cobble.errors import InvalidRequestError, StorageError
from cobble.storage.database import SqliteDatabase


class _CursorRecord(Protocol):
    @property
    def id(self) -> str: ...

    @property
    def updated_at(self) -> str: ...


@dataclass(frozen=True, slots=True)
class WorkbenchDashboardRecord:
    environment: str
    case_count: int
    task_count: int
    active_task_count: int
    completed_task_count: int
    failed_task_count: int
    evidence_count: int
    tool_run_count: int
    pending_approval_count: int
    input_tokens: int
    output_tokens: int
    total_tokens: int
    cache_read_tokens: int


@dataclass(frozen=True, slots=True)
class WorkbenchCaseRecord:
    id: str
    name: str
    scope: str
    status: str
    environment: str
    created_at: str
    updated_at: str


@dataclass(frozen=True, slots=True)
class WorkbenchTaskRecord:
    id: str
    case_id: str
    goal: str
    status: str
    created_at: str
    updated_at: str


@dataclass(frozen=True, slots=True)
class WorkbenchSessionRecord:
    id: str
    case_id: str
    task_id: str
    role: str
    status: str
    created_at: str
    updated_at: str
    last_run_at: str | None


@dataclass(frozen=True, slots=True)
class WorkbenchChallengeRecord:
    challenge_id: str
    case_id: str
    title: str
    status: str
    source: str
    environment: str
    created_at: str
    updated_at: str


class WorkbenchService:
    """Aggregate existing domain tables without creating alternate facts."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def dashboard(self, *, environment: str = "production") -> WorkbenchDashboardRecord:
        normalized_environment = _environment(environment)
        with self._database.connect() as connection:
            cases = _scalar(
                connection,
                "SELECT COUNT(*) FROM cases WHERE environment = ?",
                (normalized_environment,),
            )
            tasks = _scalar(
                connection,
                """
                SELECT COUNT(*)
                FROM tasks JOIN cases ON cases.id = tasks.case_id
                WHERE cases.environment = ?
                """,
                (normalized_environment,),
            )
            active_tasks = _scalar(
                connection,
                """
                SELECT COUNT(*)
                FROM tasks JOIN cases ON cases.id = tasks.case_id
                WHERE cases.environment = ?
                  AND tasks.status IN (
                    'created', 'planning', 'dispatching', 'executing',
                    'checkpointing', 'reporting'
                  )
                """,
                (normalized_environment,),
            )
            completed_tasks = _scalar(
                connection,
                """
                SELECT COUNT(*)
                FROM tasks JOIN cases ON cases.id = tasks.case_id
                WHERE cases.environment = ? AND tasks.status = 'done'
                """,
                (normalized_environment,),
            )
            failed_tasks = _scalar(
                connection,
                """
                SELECT COUNT(*)
                FROM tasks JOIN cases ON cases.id = tasks.case_id
                WHERE cases.environment = ? AND tasks.status = 'failed'
                """,
                (normalized_environment,),
            )
            evidence = _scalar(
                connection,
                """
                SELECT COUNT(*)
                FROM evidence_refs JOIN cases ON cases.id = evidence_refs.case_id
                WHERE cases.environment = ?
                """,
                (normalized_environment,),
            )
            tool_runs = _scalar(
                connection,
                """
                SELECT COUNT(*)
                FROM tool_runs JOIN cases ON cases.id = tool_runs.case_id
                WHERE cases.environment = ?
                """,
                (normalized_environment,),
            )
            approvals = _scalar(
                connection,
                """
                SELECT COUNT(*)
                FROM approvals JOIN cases ON cases.id = approvals.case_id
                WHERE cases.environment = ? AND approvals.status = 'pending'
                """,
                (normalized_environment,),
            )
            usage = connection.execute(
                """
                SELECT
                    COALESCE(SUM(llm_calls.input_tokens), 0) AS input_tokens,
                    COALESCE(SUM(llm_calls.output_tokens), 0) AS output_tokens,
                    COALESCE(SUM(llm_calls.total_tokens), 0) AS total_tokens,
                    COALESCE(SUM(llm_calls.cache_read_tokens), 0) AS cache_read_tokens
                FROM llm_calls JOIN cases ON cases.id = llm_calls.case_id
                WHERE cases.environment = ?
                """,
                (normalized_environment,),
            ).fetchone()
        if usage is None:
            raise StorageError("Workbench usage projection could not be calculated")
        return WorkbenchDashboardRecord(
            environment=normalized_environment,
            case_count=cases,
            task_count=tasks,
            active_task_count=active_tasks,
            completed_task_count=completed_tasks,
            failed_task_count=failed_tasks,
            evidence_count=evidence,
            tool_run_count=tool_runs,
            pending_approval_count=approvals,
            input_tokens=int(usage["input_tokens"]),
            output_tokens=int(usage["output_tokens"]),
            total_tokens=int(usage["total_tokens"]),
            cache_read_tokens=int(usage["cache_read_tokens"]),
        )

    def cases(
        self,
        *,
        environment: str = "production",
        limit: int = 50,
        cursor: str | None = None,
    ) -> tuple[tuple[WorkbenchCaseRecord, ...], str | None]:
        normalized_environment = _environment(environment)
        before_updated_at, before_id = _cursor(cursor)
        clause, parameters = _cursor_clause(
            "cases.updated_at",
            "cases.id",
            before_updated_at,
            before_id,
        )
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT id, name, scope, status, environment, created_at, updated_at
                FROM cases
                WHERE environment = ? {clause}
                ORDER BY updated_at DESC, id DESC
                LIMIT ?
                """,
                (normalized_environment, *parameters, limit + 1),
            ).fetchall()
        records = tuple(
            WorkbenchCaseRecord(
                id=str(row["id"]),
                name=str(row["name"]),
                scope=str(row["scope"]),
                status=str(row["status"]),
                environment=str(row["environment"]),
                created_at=str(row["created_at"]),
                updated_at=str(row["updated_at"]),
            )
            for row in rows[:limit]
        )
        return records, _next_cursor(records, len(rows) > limit)

    def tasks(
        self,
        *,
        environment: str = "production",
        limit: int = 50,
        cursor: str | None = None,
        statuses: tuple[str, ...] = (),
    ) -> tuple[tuple[WorkbenchTaskRecord, ...], str | None]:
        normalized_environment = _environment(environment)
        before_updated_at, before_id = _cursor(cursor)
        clause, parameters = _cursor_clause(
            "tasks.updated_at",
            "tasks.id",
            before_updated_at,
            before_id,
        )
        status_clause = ""
        status_parameters: list[object] = []
        if statuses:
            placeholders = ", ".join("?" for _ in statuses)
            status_clause = f"AND tasks.status IN ({placeholders})"
            status_parameters.extend(statuses)
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT tasks.id, tasks.case_id, tasks.goal, tasks.status,
                       tasks.created_at, tasks.updated_at
                FROM tasks JOIN cases ON cases.id = tasks.case_id
                WHERE cases.environment = ? {status_clause} {clause}
                ORDER BY tasks.updated_at DESC, tasks.id DESC
                LIMIT ?
                """,
                (
                    normalized_environment,
                    *status_parameters,
                    *parameters,
                    limit + 1,
                ),
            ).fetchall()
        records = tuple(
            WorkbenchTaskRecord(
                id=str(row["id"]),
                case_id=str(row["case_id"]),
                goal=str(row["goal"]),
                status=str(row["status"]),
                created_at=str(row["created_at"]),
                updated_at=str(row["updated_at"]),
            )
            for row in rows[:limit]
        )
        return records, _next_cursor(records, len(rows) > limit)

    def sessions(
        self,
        *,
        environment: str = "production",
        limit: int = 50,
        cursor: str | None = None,
    ) -> tuple[tuple[WorkbenchSessionRecord, ...], str | None]:
        normalized_environment = _environment(environment)
        before_updated_at, before_id = _cursor(cursor)
        clause, parameters = _cursor_clause(
            "agent_sessions.updated_at",
            "agent_sessions.id",
            before_updated_at,
            before_id,
        )
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT agent_sessions.id, agent_sessions.case_id,
                       agent_sessions.task_id, agent_sessions.role,
                       agent_sessions.status, agent_sessions.created_at,
                       agent_sessions.updated_at, agent_sessions.last_run_at
                FROM agent_sessions JOIN cases ON cases.id = agent_sessions.case_id
                WHERE cases.environment = ? {clause}
                ORDER BY agent_sessions.updated_at DESC, agent_sessions.id DESC
                LIMIT ?
                """,
                (normalized_environment, *parameters, limit + 1),
            ).fetchall()
        records = tuple(
            WorkbenchSessionRecord(
                id=str(row["id"]),
                case_id=str(row["case_id"]),
                task_id=str(row["task_id"]),
                role=str(row["role"]),
                status=str(row["status"]),
                created_at=str(row["created_at"]),
                updated_at=str(row["updated_at"]),
                last_run_at=None if row["last_run_at"] is None else str(row["last_run_at"]),
            )
            for row in rows[:limit]
        )
        return records, _next_cursor(records, len(rows) > limit)

    def challenges(
        self,
        *,
        environment: str = "production",
        limit: int = 50,
        cursor: str | None = None,
    ) -> tuple[tuple[WorkbenchChallengeRecord, ...], str | None]:
        cases, next_cursor = self.cases(
            environment=environment,
            limit=limit,
            cursor=cursor,
        )
        return (
            tuple(
                WorkbenchChallengeRecord(
                    challenge_id=case.id,
                    case_id=case.id,
                    title=case.name,
                    status=case.status,
                    source="legacy_case_projection",
                    environment=case.environment,
                    created_at=case.created_at,
                    updated_at=case.updated_at,
                )
                for case in cases
            ),
            next_cursor,
        )


def _environment(value: str) -> str:
    if value not in {"production", "test"}:
        raise InvalidRequestError(
            code="workbench.environment_invalid",
            message="Workbench environment must be production or test",
        )
    return value


def _scalar(
    connection: sqlite3.Connection,
    sql: str,
    parameters: tuple[object, ...],
) -> int:
    row = connection.execute(sql, parameters).fetchone()
    return 0 if row is None else int(row[0])


def _cursor(value: str | None) -> tuple[str | None, str | None]:
    if value is None:
        return None, None
    try:
        padded = value + "=" * (-len(value) % 4)
        decoded = base64.urlsafe_b64decode(padded.encode("ascii")).decode("utf-8")
        payload = json.loads(decoded)
    except (ValueError, UnicodeError, binascii.Error, json.JSONDecodeError) as exc:
        raise InvalidRequestError(
            code="workbench.cursor_invalid",
            message="Workbench cursor is invalid",
        ) from exc
    if (
        not isinstance(payload, list)
        or len(payload) != 2
        or not all(isinstance(item, str) and item for item in payload)
    ):
        raise InvalidRequestError(
            code="workbench.cursor_invalid",
            message="Workbench cursor is invalid",
        )
    return payload[0], payload[1]


def _cursor_clause(
    updated_at_column: str,
    id_column: str,
    before_updated_at: str | None,
    before_id: str | None,
) -> tuple[str, tuple[object, ...]]:
    if before_updated_at is None or before_id is None:
        return "", ()
    return (
        f"AND ({updated_at_column} < ? OR ({updated_at_column} = ? AND {id_column} < ?))",
        (before_updated_at, before_updated_at, before_id),
    )


def _next_cursor(records: Sequence[_CursorRecord], has_more: bool) -> str | None:
    if not has_more or not records:
        return None
    last = records[-1]
    record_id = last.id
    updated_at = last.updated_at
    payload = json.dumps([updated_at, record_id], separators=(",", ":")).encode()
    return base64.urlsafe_b64encode(payload).decode("ascii").rstrip("=")

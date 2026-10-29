"""Append-only Context Plan and summary persistence."""

import sqlite3
from dataclasses import dataclass
from hashlib import sha256
from uuid import uuid4

from cobble.errors import InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import utc_now_text


@dataclass(frozen=True, slots=True)
class ContextPlanInput:
    """One immutable Context Plan awaiting persistence."""

    case_id: str
    task_id: str
    role: str
    prompt_template_id: str
    prompt_version: str
    stable_prefix_sha256: str
    policy_id: str
    policy_version: int
    policy_sha256: str
    request_sha256: str
    state: str
    estimated_tokens: int
    input_budget_tokens: int
    sendable: bool
    plan: JsonObject


@dataclass(frozen=True, slots=True)
class ContextPlanRecord:
    """Persisted Context Plan metadata."""

    id: str
    case_id: str
    task_id: str
    schema_version: str
    role: str
    prompt_template_id: str
    prompt_version: str
    stable_prefix_sha256: str
    policy_id: str
    policy_version: int
    policy_sha256: str
    request_sha256: str
    state: str
    estimated_tokens: int
    input_budget_tokens: int
    sendable: bool
    plan: JsonObject
    plan_sha256: str
    created_at: str


@dataclass(frozen=True, slots=True)
class SummarySourceInput:
    """One typed source covered by a summary."""

    kind: str
    id: str
    version: int
    sha256: str
    ordinal: int


@dataclass(frozen=True, slots=True)
class ContextSummaryInput:
    """One summary body and its complete source coverage."""

    case_id: str
    task_id: str
    kind: str
    generator: str
    body: str
    sources: tuple[SummarySourceInput, ...]


@dataclass(frozen=True, slots=True)
class ContextSummaryRecord:
    """Persisted immutable summary."""

    id: str
    case_id: str
    task_id: str
    schema_version: str
    kind: str
    generation: int
    generator: str
    body: str
    body_sha256: str
    sources: tuple[SummarySourceInput, ...]
    created_at: str


class ContextPlanRepository:
    """Append and read task-scoped Context Plans."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def append(self, item: ContextPlanInput) -> ContextPlanRecord:
        """Persist one plan without duplicating source bodies."""

        plan_json, plan_sha256 = encode_json_object(item.plan)
        record = ContextPlanRecord(
            id=f"ctxplan_{uuid4().hex}",
            case_id=item.case_id,
            task_id=item.task_id,
            schema_version="1.0",
            role=item.role,
            prompt_template_id=item.prompt_template_id,
            prompt_version=item.prompt_version,
            stable_prefix_sha256=item.stable_prefix_sha256,
            policy_id=item.policy_id,
            policy_version=item.policy_version,
            policy_sha256=item.policy_sha256,
            request_sha256=item.request_sha256,
            state=item.state,
            estimated_tokens=item.estimated_tokens,
            input_budget_tokens=item.input_budget_tokens,
            sendable=item.sendable,
            plan=item.plan,
            plan_sha256=plan_sha256,
            created_at=utc_now_text(),
        )
        try:
            with self._database.transaction() as connection:
                _ensure_task_case(
                    connection,
                    task_id=item.task_id,
                    case_id=item.case_id,
                )
                connection.execute(
                    """
                    INSERT INTO context_plans (
                        id,
                        case_id,
                        task_id,
                        schema_version,
                        role,
                        prompt_template_id,
                        prompt_version,
                        stable_prefix_sha256,
                        policy_id,
                        policy_version,
                        policy_sha256,
                        request_sha256,
                        state,
                        estimated_tokens,
                        input_budget_tokens,
                        sendable,
                        plan_json,
                        plan_sha256,
                        created_at
                    )
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        record.id,
                        record.case_id,
                        record.task_id,
                        record.schema_version,
                        record.role,
                        record.prompt_template_id,
                        record.prompt_version,
                        record.stable_prefix_sha256,
                        record.policy_id,
                        record.policy_version,
                        record.policy_sha256,
                        record.request_sha256,
                        record.state,
                        record.estimated_tokens,
                        record.input_budget_tokens,
                        int(record.sendable),
                        plan_json,
                        record.plan_sha256,
                        record.created_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Context Plan could not be stored") from exc
        return record

    def latest_for_task(
        self,
        *,
        case_id: str,
        task_id: str,
    ) -> ContextPlanRecord | None:
        """Return the most recent Context Plan for one task."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"""
                {_SELECT_CONTEXT_PLAN}
                WHERE case_id = ? AND task_id = ?
                ORDER BY created_at DESC, id
                LIMIT 1
                """,
                (case_id, task_id),
            ).fetchone()
        return None if row is None else _row_to_context_plan(row)


class ContextSummaryRepository:
    """Append summaries and query source coverage."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def create(self, item: ContextSummaryInput) -> ContextSummaryRecord:
        """Append a summary and all member rows atomically."""

        if not item.sources:
            raise InvalidRequestError(
                code="context.summary_sources_required",
                message="A context summary requires at least one source",
            )
        keys = {(source.kind, source.id) for source in item.sources}
        if len(keys) != len(item.sources):
            raise InvalidRequestError(
                code="context.summary_source_duplicate",
                message="Context summary sources must be unique",
            )
        body_sha256 = _sha256_text(item.body)
        created_at = utc_now_text()
        try:
            with self._database.transaction() as connection:
                _ensure_task_case(
                    connection,
                    task_id=item.task_id,
                    case_id=item.case_id,
                )
                generation = _next_generation(
                    connection,
                    task_id=item.task_id,
                    kind=item.kind,
                )
                summary_id = f"ctxsum_{uuid4().hex}"
                connection.execute(
                    """
                    INSERT INTO context_summaries (
                        id,
                        case_id,
                        task_id,
                        schema_version,
                        kind,
                        generation,
                        generator,
                        body,
                        body_sha256,
                        created_at
                    )
                    VALUES (?, ?, ?, '1.0', ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        summary_id,
                        item.case_id,
                        item.task_id,
                        item.kind,
                        generation,
                        item.generator,
                        item.body,
                        body_sha256,
                        created_at,
                    ),
                )
                for source in item.sources:
                    connection.execute(
                        """
                        INSERT INTO context_summary_members (
                            summary_id,
                            schema_version,
                            source_kind,
                            source_id,
                            source_version,
                            source_sha256,
                            ordinal
                        )
                        VALUES (?, '1.0', ?, ?, ?, ?, ?)
                        """,
                        (
                            summary_id,
                            source.kind,
                            source.id,
                            source.version,
                            source.sha256,
                            source.ordinal,
                        ),
                    )
        except sqlite3.Error as exc:
            raise StorageError("Context summary could not be stored") from exc
        return ContextSummaryRecord(
            id=summary_id,
            case_id=item.case_id,
            task_id=item.task_id,
            schema_version="1.0",
            kind=item.kind,
            generation=generation,
            generator=item.generator,
            body=item.body,
            body_sha256=body_sha256,
            sources=item.sources,
            created_at=created_at,
        )

    def list_for_task(
        self,
        *,
        case_id: str,
        task_id: str,
        kind: str | None = None,
        limit: int = 50,
        offset: int = 0,
    ) -> tuple[ContextSummaryRecord, ...]:
        """List summaries for one task and optional kind."""

        bounded_limit = max(1, min(limit, 200))
        bounded_offset = max(0, offset)
        kind_clause = "" if kind is None else "AND kind = ?"
        parameters: list[object] = [task_id, case_id]
        if kind is not None:
            parameters.append(kind)
        parameters.extend((bounded_limit, bounded_offset))
        try:
            with self._database.connect() as connection:
                _ensure_task_case(connection, task_id=task_id, case_id=case_id)
                rows = connection.execute(
                    f"""
                    SELECT
                        id,
                        case_id,
                        task_id,
                        schema_version,
                        kind,
                        generation,
                        generator,
                        body,
                        body_sha256,
                        created_at
                    FROM context_summaries
                    WHERE task_id = ? AND case_id = ? {kind_clause}
                    ORDER BY created_at DESC, generation DESC
                    LIMIT ? OFFSET ?
                    """,
                    tuple(parameters),
                ).fetchall()
                records = tuple(
                    _row_to_summary(row, _read_sources(connection, str(row["id"]))) for row in rows
                )
        except sqlite3.Error as exc:
            raise StorageError("Context summaries could not be read") from exc
        return records

    def covered_source_ids(
        self,
        *,
        case_id: str,
        task_id: str,
        source_kind: str,
    ) -> frozenset[str]:
        """Return source IDs already covered by this task's summaries."""

        with self._database.connect() as connection:
            _ensure_task_case(connection, task_id=task_id, case_id=case_id)
            rows = connection.execute(
                """
                SELECT DISTINCT m.source_id
                FROM context_summary_members AS m
                JOIN context_summaries AS s ON s.id = m.summary_id
                WHERE s.task_id = ? AND s.case_id = ? AND m.source_kind = ?
                """,
                (task_id, case_id, source_kind),
            ).fetchall()
        return frozenset(str(row["source_id"]) for row in rows)


def _ensure_task_case(
    connection: sqlite3.Connection,
    *,
    task_id: str,
    case_id: str,
) -> None:
    row = connection.execute(
        "SELECT case_id FROM tasks WHERE id = ?",
        (task_id,),
    ).fetchone()
    if row is None or str(row["case_id"]) != case_id:
        raise ResourceNotFoundError(
            code="task.not_found",
            message="Task was not found in this case",
        )


_SELECT_CONTEXT_PLAN = """
SELECT
    id,
    case_id,
    task_id,
    schema_version,
    role,
    prompt_template_id,
    prompt_version,
    stable_prefix_sha256,
    policy_id,
    policy_version,
    policy_sha256,
    request_sha256,
    state,
    estimated_tokens,
    input_budget_tokens,
    sendable,
    plan_json,
    plan_sha256,
    created_at
FROM context_plans
"""


def _row_to_context_plan(row: sqlite3.Row) -> ContextPlanRecord:
    try:
        plan = decode_json_object(str(row["plan_json"]))
    except (TypeError, ValueError) as exc:
        raise StorageError("Stored Context Plan is invalid") from exc
    return ContextPlanRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        task_id=str(row["task_id"]),
        schema_version=str(row["schema_version"]),
        role=str(row["role"]),
        prompt_template_id=str(row["prompt_template_id"]),
        prompt_version=str(row["prompt_version"]),
        stable_prefix_sha256=str(row["stable_prefix_sha256"]),
        policy_id=str(row["policy_id"]),
        policy_version=int(row["policy_version"]),
        policy_sha256=str(row["policy_sha256"]),
        request_sha256=str(row["request_sha256"]),
        state=str(row["state"]),
        estimated_tokens=int(row["estimated_tokens"]),
        input_budget_tokens=int(row["input_budget_tokens"]),
        sendable=bool(row["sendable"]),
        plan=plan,
        plan_sha256=str(row["plan_sha256"]),
        created_at=str(row["created_at"]),
    )


def _next_generation(
    connection: sqlite3.Connection,
    *,
    task_id: str,
    kind: str,
) -> int:
    row = connection.execute(
        """
        SELECT COALESCE(MAX(generation), 0) + 1 AS next_generation
        FROM context_summaries
        WHERE task_id = ? AND kind = ?
        """,
        (task_id, kind),
    ).fetchone()
    if row is None:
        raise StorageError("Context summary generation could not be allocated")
    return int(row["next_generation"])


def _read_sources(
    connection: sqlite3.Connection,
    summary_id: str,
) -> tuple[SummarySourceInput, ...]:
    rows = connection.execute(
        """
        SELECT source_kind, source_id, source_version, source_sha256, ordinal
        FROM context_summary_members
        WHERE summary_id = ?
        ORDER BY ordinal
        """,
        (summary_id,),
    ).fetchall()
    return tuple(
        SummarySourceInput(
            kind=str(row["source_kind"]),
            id=str(row["source_id"]),
            version=int(row["source_version"]),
            sha256=str(row["source_sha256"]),
            ordinal=int(row["ordinal"]),
        )
        for row in rows
    )


def _row_to_summary(
    row: sqlite3.Row,
    sources: tuple[SummarySourceInput, ...],
) -> ContextSummaryRecord:
    return ContextSummaryRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        task_id=str(row["task_id"]),
        schema_version=str(row["schema_version"]),
        kind=str(row["kind"]),
        generation=int(row["generation"]),
        generator=str(row["generator"]),
        body=str(row["body"]),
        body_sha256=str(row["body_sha256"]),
        sources=sources,
        created_at=str(row["created_at"]),
    )


def _sha256_text(value: str) -> str:
    return sha256(value.encode("utf-8")).hexdigest()

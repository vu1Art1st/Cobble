"""Persistent LLM call and attempt usage ledger."""

import sqlite3
from dataclasses import dataclass
from uuid import uuid4

from cobble.errors import ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.values import utc_now_text


@dataclass(frozen=True, slots=True)
class TokenUsageValues:
    """Normalized provider or estimated usage."""

    input_tokens: int
    output_tokens: int
    total_tokens: int
    cache_read_tokens: int
    cache_write_tokens: int
    reasoning_tokens: int
    usage_source: str
    usage_complete: bool


@dataclass(frozen=True, slots=True)
class LlmCallRecord:
    """One logical model call."""

    id: str
    case_id: str
    task_id: str
    agent_session_id: str | None
    context_plan_id: str | None
    role: str
    provider: str
    model: str
    profile_id: str
    status: str
    usage: TokenUsageValues
    error_category: str | None
    error_code: str | None
    created_at: str
    started_at: str | None
    finished_at: str | None
    elapsed_ms: int | None


@dataclass(frozen=True, slots=True)
class LlmAttemptRecord:
    """One provider round trip."""

    id: str
    call_id: str
    attempt_no: int
    provider: str
    model: str
    status: str
    usage: TokenUsageValues
    error_category: str | None
    error_code: str | None
    started_at: str
    finished_at: str | None
    latency_ms: int | None


@dataclass(frozen=True, slots=True)
class SessionUsageSummary:
    """Aggregated LLM usage for one Agent Session."""

    call_count: int
    input_tokens: int
    output_tokens: int
    total_tokens: int
    profile_id: str | None
    provider: str | None
    model: str | None


@dataclass(frozen=True, slots=True)
class UsageSummary:
    """Case-scoped usage aggregation."""

    case_id: str
    call_count: int
    attempt_count: int
    completed_calls: int
    failed_calls: int
    interrupted_calls: int
    incomplete_usage_calls: int
    input_tokens: int
    output_tokens: int
    total_tokens: int
    cache_read_tokens: int
    cache_write_tokens: int
    reasoning_tokens: int


class UsageLedgerRepository:
    """Create and complete logical calls and provider attempts."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def start_call(
        self,
        *,
        case_id: str,
        task_id: str,
        agent_session_id: str | None,
        context_plan_id: str | None,
        role: str,
        provider: str,
        model: str,
        profile_id: str,
    ) -> LlmCallRecord:
        """Write a pending logical call before dispatch."""

        call_id = f"call_{uuid4().hex}"
        created_at = utc_now_text()
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO llm_calls (
                        id,
                        case_id,
                        task_id,
                        agent_session_id,
                        context_plan_id,
                        schema_version,
                        role,
                        provider,
                        model,
                        profile_id,
                        status,
                        created_at
                    )
                    VALUES (?, ?, ?, ?, ?, '1.0', ?, ?, ?, ?, 'pending', ?)
                    """,
                    (
                        call_id,
                        case_id,
                        task_id,
                        agent_session_id,
                        context_plan_id,
                        role,
                        provider,
                        model,
                        profile_id,
                        created_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("LLM call usage record could not be created") from exc
        return self.get_call(call_id)

    def start_attempt(
        self,
        *,
        call_id: str,
        provider: str,
        model: str,
    ) -> LlmAttemptRecord:
        """Create attempt one for the call and mark it running."""

        attempt_id = f"attempt_{uuid4().hex}"
        started_at = utc_now_text()
        try:
            with self._database.transaction() as connection:
                _require_call(connection, call_id)
                next_attempt = connection.execute(
                    """
                    SELECT COALESCE(MAX(attempt_no), 0) + 1 AS attempt_no
                    FROM llm_attempts
                    WHERE call_id = ?
                    """,
                    (call_id,),
                ).fetchone()
                if next_attempt is None:
                    raise StorageError("LLM attempt number could not be allocated")
                attempt_no = int(next_attempt["attempt_no"])
                connection.execute(
                    """
                    INSERT INTO llm_attempts (
                        id,
                        call_id,
                        schema_version,
                        attempt_no,
                        provider,
                        model,
                        status,
                        started_at
                    )
                    VALUES (?, ?, '1.0', ?, ?, ?, 'running', ?)
                    """,
                    (attempt_id, call_id, attempt_no, provider, model, started_at),
                )
                connection.execute(
                    """
                    UPDATE llm_calls
                    SET status = 'running',
                        started_at = COALESCE(started_at, ?)
                    WHERE id = ?
                    """,
                    (started_at, call_id),
                )
        except sqlite3.Error as exc:
            raise StorageError("LLM attempt usage record could not be created") from exc
        return LlmAttemptRecord(
            id=attempt_id,
            call_id=call_id,
            attempt_no=attempt_no,
            provider=provider,
            model=model,
            status="running",
            usage=_empty_usage(),
            error_category=None,
            error_code=None,
            started_at=started_at,
            finished_at=None,
            latency_ms=None,
        )

    def finish_attempt(
        self,
        *,
        attempt_id: str,
        status: str,
        usage: TokenUsageValues,
        latency_ms: int,
        error_category: str | None = None,
        error_code: str | None = None,
    ) -> LlmAttemptRecord:
        """Persist one attempt terminal state."""

        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    UPDATE llm_attempts
                    SET status = ?,
                        input_tokens = ?,
                        output_tokens = ?,
                        total_tokens = ?,
                        cache_read_tokens = ?,
                        cache_write_tokens = ?,
                        reasoning_tokens = ?,
                        usage_source = ?,
                        usage_complete = ?,
                        error_category = ?,
                        error_code = ?,
                        finished_at = ?,
                        latency_ms = ?
                    WHERE id = ?
                    """,
                    (
                        status,
                        usage.input_tokens,
                        usage.output_tokens,
                        usage.total_tokens,
                        usage.cache_read_tokens,
                        usage.cache_write_tokens,
                        usage.reasoning_tokens,
                        usage.usage_source,
                        int(usage.usage_complete),
                        error_category,
                        error_code,
                        utc_now_text(),
                        latency_ms,
                        attempt_id,
                    ),
                )
                if cursor.rowcount != 1:
                    raise ResourceNotFoundError(
                        code="usage.attempt_not_found",
                        message="LLM attempt was not found",
                    )
        except sqlite3.Error as exc:
            raise StorageError("LLM attempt usage could not be updated") from exc
        return self.get_attempt(attempt_id)

    def finish_call(
        self,
        *,
        call_id: str,
        status: str,
        usage: TokenUsageValues,
        elapsed_ms: int,
        error_category: str | None = None,
        error_code: str | None = None,
    ) -> LlmCallRecord:
        """Persist one logical call terminal state."""

        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    """
                    UPDATE llm_calls
                    SET status = ?,
                        input_tokens = ?,
                        output_tokens = ?,
                        total_tokens = ?,
                        cache_read_tokens = ?,
                        cache_write_tokens = ?,
                        reasoning_tokens = ?,
                        usage_source = ?,
                        usage_complete = ?,
                        error_category = ?,
                        error_code = ?,
                        finished_at = ?,
                        elapsed_ms = ?
                    WHERE id = ?
                    """,
                    (
                        status,
                        usage.input_tokens,
                        usage.output_tokens,
                        usage.total_tokens,
                        usage.cache_read_tokens,
                        usage.cache_write_tokens,
                        usage.reasoning_tokens,
                        usage.usage_source,
                        int(usage.usage_complete),
                        error_category,
                        error_code,
                        utc_now_text(),
                        elapsed_ms,
                        call_id,
                    ),
                )
                if cursor.rowcount != 1:
                    raise ResourceNotFoundError(
                        code="usage.call_not_found",
                        message="LLM call was not found",
                    )
        except sqlite3.Error as exc:
            raise StorageError("LLM call usage could not be updated") from exc
        return self.get_call(call_id)

    def get_call(self, call_id: str) -> LlmCallRecord:
        """Read one logical call."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"{_SELECT_CALL} WHERE id = ?",
                (call_id,),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="usage.call_not_found",
                message="LLM call was not found",
            )
        return _row_to_call(row)

    def get_attempt(self, attempt_id: str) -> LlmAttemptRecord:
        """Read one provider attempt."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"{_SELECT_ATTEMPT} WHERE id = ?",
                (attempt_id,),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="usage.attempt_not_found",
                message="LLM attempt was not found",
            )
        return _row_to_attempt(row)

    def interrupt_running(self) -> int:
        """Mark calls and attempts abandoned by a previous process."""

        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                attempt_count = connection.execute(
                    """
                    UPDATE llm_attempts
                    SET status = 'interrupted', finished_at = ?
                    WHERE status = 'running'
                    """,
                    (now,),
                ).rowcount
                connection.execute(
                    """
                    UPDATE llm_calls
                    SET status = 'interrupted', finished_at = ?
                    WHERE status IN ('pending', 'running')
                    """,
                    (now,),
                )
        except sqlite3.Error as exc:
            raise StorageError("Interrupted LLM usage could not be marked") from exc
        return attempt_count

    def session_usage(self, session_id: str) -> SessionUsageSummary:
        """Aggregate one Session's LLM calls and its most recent profile."""

        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT COUNT(*) AS call_count,
                       COALESCE(SUM(input_tokens), 0) AS input_tokens,
                       COALESCE(SUM(output_tokens), 0) AS output_tokens,
                       COALESCE(SUM(total_tokens), 0) AS total_tokens
                FROM llm_calls
                WHERE agent_session_id = ?
                """,
                (session_id,),
            ).fetchone()
            latest = connection.execute(
                """
                SELECT profile_id, model, provider
                FROM llm_calls
                WHERE agent_session_id = ?
                ORDER BY started_at DESC, id DESC
                LIMIT 1
                """,
                (session_id,),
            ).fetchone()
        if row is None:
            raise StorageError("Usage aggregate could not be read")
        return SessionUsageSummary(
            call_count=int(row["call_count"]),
            input_tokens=int(row["input_tokens"]),
            output_tokens=int(row["output_tokens"]),
            total_tokens=int(row["total_tokens"]),
            profile_id=None if latest is None else str(latest["profile_id"]),
            provider=None if latest is None else str(latest["provider"]),
            model=None if latest is None else str(latest["model"]),
        )

    def summary(self, *, case_id: str) -> UsageSummary:
        """Aggregate calls and attempts inside one case."""

        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT
                    COUNT(*) AS call_count,
                    SUM(CASE WHEN status = 'completed' THEN 1 ELSE 0 END) AS completed_calls,
                    SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END) AS failed_calls,
                    SUM(CASE WHEN status = 'interrupted' THEN 1 ELSE 0 END) AS interrupted_calls,
                    SUM(CASE WHEN usage_complete = 0 THEN 1 ELSE 0 END) AS incomplete_calls,
                    COALESCE(SUM(input_tokens), 0) AS input_tokens,
                    COALESCE(SUM(output_tokens), 0) AS output_tokens,
                    COALESCE(SUM(total_tokens), 0) AS total_tokens,
                    COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens,
                    COALESCE(SUM(cache_write_tokens), 0) AS cache_write_tokens,
                    COALESCE(SUM(reasoning_tokens), 0) AS reasoning_tokens
                FROM llm_calls
                WHERE case_id = ?
                """,
                (case_id,),
            ).fetchone()
            attempt_row = connection.execute(
                """
                SELECT COUNT(*) AS attempt_count
                FROM llm_attempts AS a
                JOIN llm_calls AS c ON c.id = a.call_id
                WHERE c.case_id = ?
                """,
                (case_id,),
            ).fetchone()
        if row is None or attempt_row is None:
            raise StorageError("Usage summary could not be calculated")
        return UsageSummary(
            case_id=case_id,
            call_count=int(row["call_count"]),
            attempt_count=int(attempt_row["attempt_count"]),
            completed_calls=int(row["completed_calls"] or 0),
            failed_calls=int(row["failed_calls"] or 0),
            interrupted_calls=int(row["interrupted_calls"] or 0),
            incomplete_usage_calls=int(row["incomplete_calls"] or 0),
            input_tokens=int(row["input_tokens"]),
            output_tokens=int(row["output_tokens"]),
            total_tokens=int(row["total_tokens"]),
            cache_read_tokens=int(row["cache_read_tokens"]),
            cache_write_tokens=int(row["cache_write_tokens"]),
            reasoning_tokens=int(row["reasoning_tokens"]),
        )


def _require_call(connection: sqlite3.Connection, call_id: str) -> None:
    row = connection.execute("SELECT id FROM llm_calls WHERE id = ?", (call_id,)).fetchone()
    if row is None:
        raise ResourceNotFoundError(
            code="usage.call_not_found",
            message="LLM call was not found",
        )


def _empty_usage() -> TokenUsageValues:
    return TokenUsageValues(
        input_tokens=0,
        output_tokens=0,
        total_tokens=0,
        cache_read_tokens=0,
        cache_write_tokens=0,
        reasoning_tokens=0,
        usage_source="unavailable",
        usage_complete=False,
    )


_SELECT_CALL = """
SELECT
    id,
    case_id,
    task_id,
    agent_session_id,
    context_plan_id,
    role,
    provider,
    model,
    profile_id,
    status,
    input_tokens,
    output_tokens,
    total_tokens,
    cache_read_tokens,
    cache_write_tokens,
    reasoning_tokens,
    usage_source,
    usage_complete,
    error_category,
    error_code,
    created_at,
    started_at,
    finished_at,
    elapsed_ms
FROM llm_calls
"""


_SELECT_ATTEMPT = """
SELECT
    id,
    call_id,
    attempt_no,
    provider,
    model,
    status,
    input_tokens,
    output_tokens,
    total_tokens,
    cache_read_tokens,
    cache_write_tokens,
    reasoning_tokens,
    usage_source,
    usage_complete,
    error_category,
    error_code,
    started_at,
    finished_at,
    latency_ms
FROM llm_attempts
"""


def _row_to_call(row: sqlite3.Row) -> LlmCallRecord:
    session_id = row["agent_session_id"]
    plan_id = row["context_plan_id"]
    started_at = row["started_at"]
    finished_at = row["finished_at"]
    elapsed_ms = row["elapsed_ms"]
    return LlmCallRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        task_id=str(row["task_id"]),
        agent_session_id=None if session_id is None else str(session_id),
        context_plan_id=None if plan_id is None else str(plan_id),
        role=str(row["role"]),
        provider=str(row["provider"]),
        model=str(row["model"]),
        profile_id=str(row["profile_id"]),
        status=str(row["status"]),
        usage=_row_usage(row),
        error_category=_optional_text(row["error_category"]),
        error_code=_optional_text(row["error_code"]),
        created_at=str(row["created_at"]),
        started_at=None if started_at is None else str(started_at),
        finished_at=None if finished_at is None else str(finished_at),
        elapsed_ms=None if elapsed_ms is None else int(elapsed_ms),
    )


def _row_to_attempt(row: sqlite3.Row) -> LlmAttemptRecord:
    finished_at = row["finished_at"]
    latency_ms = row["latency_ms"]
    return LlmAttemptRecord(
        id=str(row["id"]),
        call_id=str(row["call_id"]),
        attempt_no=int(row["attempt_no"]),
        provider=str(row["provider"]),
        model=str(row["model"]),
        status=str(row["status"]),
        usage=_row_usage(row),
        error_category=_optional_text(row["error_category"]),
        error_code=_optional_text(row["error_code"]),
        started_at=str(row["started_at"]),
        finished_at=None if finished_at is None else str(finished_at),
        latency_ms=None if latency_ms is None else int(latency_ms),
    )


def _row_usage(row: sqlite3.Row) -> TokenUsageValues:
    return TokenUsageValues(
        input_tokens=int(row["input_tokens"]),
        output_tokens=int(row["output_tokens"]),
        total_tokens=int(row["total_tokens"]),
        cache_read_tokens=int(row["cache_read_tokens"]),
        cache_write_tokens=int(row["cache_write_tokens"]),
        reasoning_tokens=int(row["reasoning_tokens"]),
        usage_source=str(row["usage_source"]),
        usage_complete=bool(row["usage_complete"]),
    )


def _optional_text(value: object) -> str | None:
    return None if value is None else str(value)

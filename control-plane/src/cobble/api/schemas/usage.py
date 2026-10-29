"""Usage ledger HTTP contracts."""

from pydantic import BaseModel, ConfigDict

from cobble.storage.usage import LlmCallRecord, UsageSummary


class LlmCallResponse(BaseModel):
    """One logical model call with normalized usage."""

    model_config = ConfigDict(extra="forbid")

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
    input_tokens: int
    output_tokens: int
    total_tokens: int
    cache_read_tokens: int
    cache_write_tokens: int
    reasoning_tokens: int
    usage_source: str
    usage_complete: bool
    error_category: str | None
    error_code: str | None
    created_at: str
    started_at: str | None
    finished_at: str | None
    elapsed_ms: int | None

    @classmethod
    def from_record(cls, record: LlmCallRecord) -> "LlmCallResponse":
        """Project one call without Prompt or response bodies."""

        return cls(
            id=record.id,
            case_id=record.case_id,
            task_id=record.task_id,
            agent_session_id=record.agent_session_id,
            context_plan_id=record.context_plan_id,
            role=record.role,
            provider=record.provider,
            model=record.model,
            profile_id=record.profile_id,
            status=record.status,
            input_tokens=record.usage.input_tokens,
            output_tokens=record.usage.output_tokens,
            total_tokens=record.usage.total_tokens,
            cache_read_tokens=record.usage.cache_read_tokens,
            cache_write_tokens=record.usage.cache_write_tokens,
            reasoning_tokens=record.usage.reasoning_tokens,
            usage_source=record.usage.usage_source,
            usage_complete=record.usage.usage_complete,
            error_category=record.error_category,
            error_code=record.error_code,
            created_at=record.created_at,
            started_at=record.started_at,
            finished_at=record.finished_at,
            elapsed_ms=record.elapsed_ms,
        )


class UsageSummaryResponse(BaseModel):
    """Case-scoped Usage Ledger aggregate."""

    model_config = ConfigDict(extra="forbid")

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

    @classmethod
    def from_summary(cls, summary: UsageSummary) -> "UsageSummaryResponse":
        """Project one aggregate."""

        return cls(
            case_id=summary.case_id,
            call_count=summary.call_count,
            attempt_count=summary.attempt_count,
            completed_calls=summary.completed_calls,
            failed_calls=summary.failed_calls,
            interrupted_calls=summary.interrupted_calls,
            incomplete_usage_calls=summary.incomplete_usage_calls,
            input_tokens=summary.input_tokens,
            output_tokens=summary.output_tokens,
            total_tokens=summary.total_tokens,
            cache_read_tokens=summary.cache_read_tokens,
            cache_write_tokens=summary.cache_write_tokens,
            reasoning_tokens=summary.reasoning_tokens,
        )

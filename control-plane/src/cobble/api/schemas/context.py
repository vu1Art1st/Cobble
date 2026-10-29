"""Context planning and deterministic summary HTTP contracts."""

from pydantic import BaseModel, ConfigDict, Field

from cobble.context.compactor import CompactionResult
from cobble.context.planner import ContextPlanResult
from cobble.prompts.registry import PromptRole
from cobble.storage.context_records import ContextSummaryRecord, SummarySourceInput


class ContextPlanRequest(BaseModel):
    """Build one deterministic Context Plan for a task."""

    model_config = ConfigDict(extra="forbid")

    role: PromptRole
    user_request: str = Field(min_length=1, max_length=32_000)
    search_query: str | None = Field(default=None, max_length=500)


class ContextSegmentResponse(BaseModel):
    """Safe segment metadata without evidence or tool-result bodies."""

    model_config = ConfigDict(extra="forbid")

    kind: str
    source_id: str
    title: str
    content_sha256: str
    estimated_tokens: int
    priority: int
    truncated: bool
    untrusted: bool


class ContextPlanResponse(BaseModel):
    """Persisted Context Plan metadata."""

    model_config = ConfigDict(extra="forbid")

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
    estimated: bool
    estimated_tokens: int
    input_budget_tokens: int
    sendable: bool
    segments: list[ContextSegmentResponse]
    dropped_reasons: list[str]
    plan_sha256: str
    created_at: str

    @classmethod
    def from_result(cls, result: ContextPlanResult) -> "ContextPlanResponse":
        """Project in-memory selection metadata and persisted hashes."""

        record = result.record
        return cls(
            id=record.id,
            case_id=record.case_id,
            task_id=record.task_id,
            schema_version=record.schema_version,
            role=record.role,
            prompt_template_id=record.prompt_template_id,
            prompt_version=record.prompt_version,
            stable_prefix_sha256=record.stable_prefix_sha256,
            policy_id=record.policy_id,
            policy_version=record.policy_version,
            policy_sha256=record.policy_sha256,
            request_sha256=record.request_sha256,
            state=record.state,
            estimated=True,
            estimated_tokens=record.estimated_tokens,
            input_budget_tokens=record.input_budget_tokens,
            sendable=record.sendable,
            segments=[
                ContextSegmentResponse(
                    kind=item.kind,
                    source_id=item.source_id,
                    title=item.title,
                    content_sha256=item.content_sha256,
                    estimated_tokens=item.estimated_tokens,
                    priority=item.priority,
                    truncated=item.truncated,
                    untrusted=item.untrusted,
                )
                for item in result.segments
            ],
            dropped_reasons=list(result.dropped_reasons),
            plan_sha256=record.plan_sha256,
            created_at=record.created_at,
        )


class ContextCompactionRequest(BaseModel):
    """Trigger threshold-based or forced deterministic compaction."""

    model_config = ConfigDict(extra="forbid")

    force: bool = False


class ContextSummarySourceResponse(BaseModel):
    """One source covered by a deterministic summary."""

    model_config = ConfigDict(extra="forbid")

    kind: str
    id: str
    version: int
    sha256: str
    ordinal: int

    @classmethod
    def from_record(cls, source: SummarySourceInput) -> "ContextSummarySourceResponse":
        """Project one source member."""

        return cls(
            kind=source.kind,
            id=source.id,
            version=source.version,
            sha256=source.sha256,
            ordinal=source.ordinal,
        )


class ContextSummaryResponse(BaseModel):
    """One immutable deterministic summary."""

    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    task_id: str
    schema_version: str
    kind: str
    generation: int
    generator: str
    body: str
    body_sha256: str
    sources: list[ContextSummarySourceResponse]
    created_at: str

    @classmethod
    def from_record(cls, record: ContextSummaryRecord) -> "ContextSummaryResponse":
        """Project one summary and its source lineage."""

        return cls(
            id=record.id,
            case_id=record.case_id,
            task_id=record.task_id,
            schema_version=record.schema_version,
            kind=record.kind,
            generation=record.generation,
            generator=record.generator,
            body=record.body,
            body_sha256=record.body_sha256,
            sources=[ContextSummarySourceResponse.from_record(source) for source in record.sources],
            created_at=record.created_at,
        )


class ContextSummaryListResponse(BaseModel):
    """Immutable summaries for one task."""

    model_config = ConfigDict(extra="forbid")

    summaries: list[ContextSummaryResponse]


class ContextCompactionResponse(BaseModel):
    """Summaries appended by one compaction request."""

    model_config = ConfigDict(extra="forbid")

    created: list[ContextSummaryResponse]

    @classmethod
    def from_result(cls, result: CompactionResult) -> "ContextCompactionResponse":
        """Project newly created summaries."""

        return cls(
            created=[ContextSummaryResponse.from_record(record) for record in result.created]
        )

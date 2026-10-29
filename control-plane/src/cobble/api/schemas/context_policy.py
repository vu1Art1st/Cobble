"""Context Policy HTTP contracts."""

from pydantic import BaseModel, ConfigDict, Field

from cobble.context.policy import ContextPolicySnapshot, ContextPolicyValues


class ContextPolicyUpdateRequest(ContextPolicyValues):
    """Append one Context Policy revision."""

    actor: str = Field(default="local_api", min_length=1, max_length=128)

    def to_values(self) -> ContextPolicyValues:
        """Drop API-only metadata before domain persistence."""

        return ContextPolicyValues.model_validate(self.model_dump(exclude={"actor"}))


class ContextPolicyResponse(BaseModel):
    """Active Context Policy revision and derived budgets."""

    model_config = ConfigDict(extra="forbid")

    id: str
    schema_version: str
    policy_id: str
    version: int
    context_window: int
    max_output_tokens: int
    safety_buffer_tokens: int
    input_budget_tokens: int
    warn_ratio: float
    compact_ratio: float
    trim_ratio: float
    block_ratio: float
    warn_tokens: int
    compact_tokens: int
    trim_tokens: int
    block_tokens: int
    recent_tool_run_limit: int
    retrieval_max_chunks: int
    tool_output_summary_chars: int
    tool_output_preview_lines: int
    auto_compact: bool
    summary_batch_size: int
    cold_digest_batch_size: int
    active_summary_limit: int
    summary_max_chars: int
    policy_sha256: str
    created_by: str
    created_at: str

    @classmethod
    def from_snapshot(cls, snapshot: ContextPolicySnapshot) -> "ContextPolicyResponse":
        """Project a persisted revision with conservative token boundaries."""

        policy = snapshot.policy
        return cls(
            id=snapshot.id,
            schema_version=policy.schema_version,
            policy_id=policy.policy_id,
            version=policy.version,
            context_window=policy.context_window,
            max_output_tokens=policy.max_output_tokens,
            safety_buffer_tokens=policy.safety_buffer_tokens,
            input_budget_tokens=policy.input_budget_tokens,
            warn_ratio=policy.warn_ratio,
            compact_ratio=policy.compact_ratio,
            trim_ratio=policy.trim_ratio,
            block_ratio=policy.block_ratio,
            warn_tokens=policy.threshold_tokens(policy.warn_ratio),
            compact_tokens=policy.threshold_tokens(policy.compact_ratio),
            trim_tokens=policy.threshold_tokens(policy.trim_ratio),
            block_tokens=policy.threshold_tokens(policy.block_ratio),
            recent_tool_run_limit=policy.recent_tool_run_limit,
            retrieval_max_chunks=policy.retrieval_max_chunks,
            tool_output_summary_chars=policy.tool_output_summary_chars,
            tool_output_preview_lines=policy.tool_output_preview_lines,
            auto_compact=policy.auto_compact,
            summary_batch_size=policy.summary_batch_size,
            cold_digest_batch_size=policy.cold_digest_batch_size,
            active_summary_limit=policy.active_summary_limit,
            summary_max_chars=policy.summary_max_chars,
            policy_sha256=snapshot.policy_sha256,
            created_by=snapshot.created_by,
            created_at=snapshot.created_at,
        )

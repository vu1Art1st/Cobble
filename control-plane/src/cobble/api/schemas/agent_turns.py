"""Prompt-bound Agent turn HTTP contracts."""

from pydantic import BaseModel, ConfigDict, Field, JsonValue

from cobble.components.agent_turn import AgentTurnResult
from cobble.prompts.registry import PromptRole
from cobble.storage.task_checkpoints import TaskCheckpointRecord
from cobble.storage.tasks import TaskRecord


class AgentTurnRequest(BaseModel):
    """Run one Context-Plan-backed model turn."""

    model_config = ConfigDict(extra="forbid")

    role: PromptRole
    user_request: str = Field(min_length=1, max_length=32_000)
    search_query: str | None = Field(default=None, max_length=500)
    session_id: str | None = Field(
        default=None,
        pattern=r"^session-[A-Za-z0-9-]{1,120}$",
    )


class AgentTurnResponse(BaseModel):
    """Safe result projection for one prompt-bound turn."""

    model_config = ConfigDict(extra="forbid")

    case_id: str
    task_id: str
    turn_id: str
    turn_status: str
    session_id: str
    session_status: str
    task_status: str
    role: str
    context_plan_id: str
    checkpoint_id: str
    checkpoint_generation: int
    prompt_template_id: str
    prompt_version: str
    stable_prefix_sha256: str
    dynamic_context_sha256: str
    state: str
    estimated_tokens: int
    input_budget_tokens: int
    final_response: str
    finish_reason: str | None
    event_count: int
    notification_count: int
    mirrored_event_count: int
    llm_call_id: str
    provider: str | None
    model: str | None
    input_tokens: int
    output_tokens: int
    total_tokens: int
    usage_source: str
    usage_complete: bool

    @classmethod
    def from_result(cls, result: AgentTurnResult) -> "AgentTurnResponse":
        """Project the coordinator result without Prompt or evidence bodies."""

        plan = result.plan
        return cls(
            case_id=result.task.case_id,
            task_id=result.task.id,
            turn_id=result.turn.id,
            turn_status=result.turn.status,
            session_id=result.session.id,
            session_status=result.session.status,
            task_status=result.task.status,
            role=result.session.role,
            context_plan_id=plan.id,
            checkpoint_id=result.checkpoint.id,
            checkpoint_generation=result.checkpoint.generation,
            prompt_template_id=plan.prompt_template_id,
            prompt_version=plan.prompt_version,
            stable_prefix_sha256=result.prompt_state.stable_prefix_sha256,
            dynamic_context_sha256=result.prompt_state.dynamic_context_sha256,
            state=plan.state,
            estimated_tokens=plan.estimated_tokens,
            input_budget_tokens=plan.input_budget_tokens,
            final_response=result.final_response,
            finish_reason=result.finish_reason,
            event_count=result.event_count,
            notification_count=result.notification_count,
            mirrored_event_count=result.mirrored_event_count,
            llm_call_id=result.llm_call_id,
            provider=result.provider,
            model=result.model,
            input_tokens=result.usage.input_tokens,
            output_tokens=result.usage.output_tokens,
            total_tokens=result.usage.total_tokens,
            usage_source=result.usage.usage_source,
            usage_complete=result.usage.usage_complete,
        )


class TaskCheckpointResponse(BaseModel):
    """One safe immutable task checkpoint."""

    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    task_id: str
    schema_version: str
    generation: int
    reason: str
    task_state: str
    last_event_seq: int
    agent_session_id: str | None
    context_plan_id: str | None
    payload: dict[str, JsonValue]
    payload_sha256: str
    created_at: str

    @classmethod
    def from_record(cls, record: TaskCheckpointRecord) -> "TaskCheckpointResponse":
        """Project a checkpoint without Prompt or evidence bodies."""

        return cls(
            id=record.id,
            case_id=record.case_id,
            task_id=record.task_id,
            schema_version=record.schema_version,
            generation=record.generation,
            reason=record.reason,
            task_state=record.task_state,
            last_event_seq=record.last_event_seq,
            agent_session_id=record.agent_session_id,
            context_plan_id=record.context_plan_id,
            payload=record.payload,
            payload_sha256=record.payload_sha256,
            created_at=record.created_at,
        )


class TaskCheckpointListResponse(BaseModel):
    """Recent checkpoints for one task."""

    model_config = ConfigDict(extra="forbid")

    checkpoints: list[TaskCheckpointResponse]


class TaskRecoveryResponse(BaseModel):
    """Task state after explicit operator recovery."""

    model_config = ConfigDict(extra="forbid")

    task_id: str
    case_id: str
    status: str
    latest_checkpoint: TaskCheckpointResponse | None

    @classmethod
    def from_result(
        cls,
        task: TaskRecord,
        checkpoint: TaskCheckpointRecord | None,
    ) -> "TaskRecoveryResponse":
        """Project a recovered task and optional checkpoint."""

        return cls(
            task_id=task.id,
            case_id=task.case_id,
            status=task.status,
            latest_checkpoint=(
                None if checkpoint is None else TaskCheckpointResponse.from_record(checkpoint)
            ),
        )


class TaskWrapUpRequest(BaseModel):
    """Run the reporter wrap-up and complete the task."""

    model_config = ConfigDict(extra="forbid")

    user_request: str = Field(min_length=1, max_length=32_000)

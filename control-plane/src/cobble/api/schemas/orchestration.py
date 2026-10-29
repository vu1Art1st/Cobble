"""Planner intent-loop HTTP contracts."""

from pydantic import BaseModel, ConfigDict, Field

from cobble.components.agent_orchestrator import IntentOutcome, OrchestrationResult
from cobble.storage.intents import TaskIntentRecord


class OrchestrateRequest(BaseModel):
    """Run one planner/worker intent loop."""

    model_config = ConfigDict(extra="forbid")

    user_request: str = Field(min_length=1, max_length=32_000)
    search_query: str | None = Field(default=None, max_length=500)
    session_id: str | None = Field(
        default=None,
        pattern=r"^session-[A-Za-z0-9-]{1,120}$",
    )
    max_intents: int = Field(default=3, ge=1, le=10)


class TaskIntentResponse(BaseModel):
    """One persisted planner intent."""

    model_config = ConfigDict(extra="forbid")

    id: str
    task_id: str
    sequence: int
    lane: str
    worker_role: str
    tool: str
    action: str
    reason: str
    arguments_sha256: str
    status: str
    tool_run_id: str | None
    worker_session_id: str | None
    worker_summary: str | None
    error_code: str | None
    created_at: str
    started_at: str | None
    finished_at: str | None

    @classmethod
    def from_record(cls, record: TaskIntentRecord) -> "TaskIntentResponse":
        """Project an intent without duplicating argument bodies."""

        error_code = None if record.error is None else str(record.error.get("code"))
        return cls(
            id=record.id,
            task_id=record.task_id,
            sequence=record.sequence,
            lane=record.lane,
            worker_role=record.worker_role,
            tool=record.tool,
            action=record.action,
            reason=record.reason,
            arguments_sha256=record.arguments_sha256,
            status=record.status,
            tool_run_id=record.tool_run_id,
            worker_session_id=record.worker_session_id,
            worker_summary=record.worker_summary,
            error_code=error_code,
            created_at=record.created_at,
            started_at=record.started_at,
            finished_at=record.finished_at,
        )


class TaskIntentListResponse(BaseModel):
    """Persisted intents for one task."""

    model_config = ConfigDict(extra="forbid")

    intents: list[TaskIntentResponse]


class IntentOutcomeResponse(BaseModel):
    """Intent plus bounded tool/worker result metadata."""

    model_config = ConfigDict(extra="forbid")

    intent: TaskIntentResponse
    tool_summary: str | None
    tool_status: str | None
    artifact_count: int
    worker_call_id: str | None

    @classmethod
    def from_outcome(cls, outcome: IntentOutcome) -> "IntentOutcomeResponse":
        """Project one execution outcome."""

        tool = outcome.tool_result
        worker = outcome.worker_turn
        return cls(
            intent=TaskIntentResponse.from_record(outcome.intent),
            tool_summary=None if tool is None else tool.summary,
            tool_status=None if tool is None else tool.status.value,
            artifact_count=0 if tool is None else len(tool.artifacts),
            worker_call_id=None if worker is None else worker.llm_call_id,
        )


class OrchestrationResponse(BaseModel):
    """Result of one planner/worker loop."""

    model_config = ConfigDict(extra="forbid")

    status: str
    task_id: str
    task_status: str
    planner_session_id: str | None
    planner_plan_id: str | None
    planner_call_id: str | None
    outcomes: list[IntentOutcomeResponse]

    @classmethod
    def from_result(cls, result: OrchestrationResult) -> "OrchestrationResponse":
        """Project orchestration without raw Planner response bodies."""

        planner = result.planner_turn
        return cls(
            status=result.status.value,
            task_id=result.task.id,
            task_status=result.task.status,
            planner_session_id=None if planner is None else planner.session.id,
            planner_plan_id=None if planner is None else planner.plan.id,
            planner_call_id=None if planner is None else planner.llm_call_id,
            outcomes=[IntentOutcomeResponse.from_outcome(outcome) for outcome in result.outcomes],
        )

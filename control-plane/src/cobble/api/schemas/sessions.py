"""Session detail and rename contracts."""

from pydantic import BaseModel, ConfigDict, Field

from cobble.components.workbench_sessions import SessionDetail


class SessionUsageResponse(BaseModel):
    """Aggregated LLM usage for one Session."""

    model_config = ConfigDict(extra="forbid")

    call_count: int
    input_tokens: int
    output_tokens: int
    total_tokens: int
    provider: str | None
    model: str | None
    model_profile_id: str | None


class SessionDetailResponse(BaseModel):
    """One Session, projected with its turn and usage aggregates."""

    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    task_id: str
    project_id: str
    challenge_id: str
    title: str | None
    role: str
    status: str
    turn_count: int
    last_turn_id: str | None
    last_turn_status: str | None
    last_finish_reason: str | None
    error: dict[str, object]
    usage: SessionUsageResponse
    last_context_plan_id: str | None
    created_at: str
    updated_at: str
    last_run_at: str | None

    @classmethod
    def from_detail(cls, detail: SessionDetail) -> SessionDetailResponse:
        """Project a composed Session without inventing fields it has no source for."""

        session = detail.session
        return cls(
            id=session.id,
            case_id=session.case_id,
            task_id=session.task_id,
            project_id=detail.project_id,
            challenge_id=detail.challenge_id,
            title=session.title,
            role=session.role,
            status=session.status,
            turn_count=detail.turns.turn_count,
            last_turn_id=detail.turns.last_turn_id,
            last_turn_status=detail.turns.last_turn_status,
            last_finish_reason=detail.turns.last_finish_reason,
            error=dict(detail.turns.last_error),
            usage=SessionUsageResponse(
                call_count=detail.usage.call_count,
                input_tokens=detail.usage.input_tokens,
                output_tokens=detail.usage.output_tokens,
                total_tokens=detail.usage.total_tokens,
                provider=detail.usage.provider,
                model=detail.usage.model,
                model_profile_id=detail.usage.profile_id,
            ),
            last_context_plan_id=session.last_context_plan_id,
            created_at=session.created_at,
            updated_at=session.updated_at,
            last_run_at=session.last_run_at,
        )


class SessionRenameRequest(BaseModel):
    """The one Session field an operator may edit."""

    model_config = ConfigDict(extra="forbid")

    title: str = Field(min_length=1, max_length=200)

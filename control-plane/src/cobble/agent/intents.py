"""Strict planner output contracts."""

from pydantic import BaseModel, ConfigDict, Field, JsonValue, ValidationError

from cobble.errors import InvalidRequestError
from cobble.tools.contracts import ToolName


class PlannedIntent(BaseModel):
    """One planner-proposed tool intent."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    tool: ToolName
    action: str = Field(pattern=r"^[a-z][a-z0-9_]{0,63}$")
    arguments: dict[str, JsonValue] = Field(default_factory=dict)
    reason: str = Field(min_length=1, max_length=1000)


class PlannerOutput(BaseModel):
    """Strict JSON contract expected from the planner role."""

    model_config = ConfigDict(extra="forbid", frozen=True)

    intents: tuple[PlannedIntent, ...] = Field(min_length=0, max_length=10)


def parse_planner_output(value: str, *, max_intents: int) -> tuple[PlannedIntent, ...]:
    """Parse planner JSON without accepting prose or fenced code."""

    normalized = value.strip()
    if not normalized:
        raise InvalidRequestError(
            code="agent.planner_output_empty",
            message="Planner returned an empty response",
        )
    try:
        output = PlannerOutput.model_validate_json(normalized)
    except ValidationError as exc:
        raise InvalidRequestError(
            code="agent.planner_output_invalid",
            message="Planner output does not match the intent schema",
            hint='Return JSON shaped as {"intents": [...]}',
        ) from exc
    if len(output.intents) > max_intents:
        raise InvalidRequestError(
            code="agent.intent_limit_exceeded",
            message="Planner returned more intents than allowed",
        )
    return output.intents

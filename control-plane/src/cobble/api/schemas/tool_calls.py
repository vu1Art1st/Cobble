"""Local UI tool-call HTTP contract."""

from pydantic import BaseModel, ConfigDict, Field, JsonValue

from cobble.tools.contracts import ToolCallRequest, ToolName, ToolRole


class ToolCallInvokeRequest(BaseModel):
    """A local operator request projected into ToolBroker."""

    model_config = ConfigDict(extra="forbid")

    case_id: str = Field(min_length=1, max_length=128)
    task_id: str | None = Field(default=None, max_length=128)
    tool: ToolName
    action: str = Field(pattern=r"^[a-z][a-z0-9_]{0,63}$")
    arguments: dict[str, JsonValue]
    idempotency_key: str = Field(min_length=1, max_length=256)
    timeout_ms: int | None = Field(default=None, ge=1, le=300_000)

    def to_contract(self) -> ToolCallRequest:
        """Bind the request to the fixed local operator identity."""

        return ToolCallRequest(
            case_id=self.case_id,
            task_id=self.task_id,
            tool=self.tool,
            action=self.action,
            arguments=self.arguments,
            requester="local_ui",
            role=ToolRole.operator,
            idempotency_key=self.idempotency_key,
            timeout_ms=self.timeout_ms,
        )

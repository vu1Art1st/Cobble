"""MCP tool approval decisions and execution requests."""

from typing import Literal

from pydantic import BaseModel, ConfigDict, Field, JsonValue

from cobble.api.schemas.tool_definitions import ToolDefinitionResponse


class McpToolDecisionRequest(BaseModel):
    """One reviewer decision on a discovered MCP tool schema."""

    model_config = ConfigDict(extra="forbid")

    decision: Literal["approved", "rejected"]
    reason: str = Field(default="", max_length=2000)


class McpToolDecisionResponse(BaseModel):
    """The definition after the decision, with its new concurrency token."""

    model_config = ConfigDict(extra="forbid")

    definition: ToolDefinitionResponse
    etag: str
    changed: bool


class McpToolCallRequest(BaseModel):
    """Execute one approved MCP tool.

    `definition_id` names the reviewed schema; `tool_name` must match it, so a
    caller cannot approve one tool and run another.
    """

    model_config = ConfigDict(extra="forbid")

    case_id: str = Field(min_length=1, max_length=128)
    task_id: str | None = Field(default=None, max_length=128)
    definition_id: str = Field(min_length=1, max_length=128)
    tool_name: str = Field(min_length=1, max_length=128)
    arguments: dict[str, JsonValue] = Field(default_factory=dict)
    timeout_ms: int | None = Field(default=None, ge=1, le=300_000)

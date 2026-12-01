"""Execution of approved MCP tools through Cobble core's stdio client.

Approval is the BFF's decision (it owns MCP server configuration), execution is
core's (it owns process spawning and the protocol). This module is the seam: it
validates arguments against the reviewed schema, then hands the command to core
and turns the answer into an ordinary tool output so the run is persisted and
audited like every other tool call.
"""

from __future__ import annotations

import json
from collections.abc import Mapping
from dataclasses import dataclass
from typing import Protocol, cast

from pydantic import BaseModel, ConfigDict, Field, JsonValue

from cobble.components.configuration import ConfigurationService, McpToolTarget
from cobble.errors import InvalidRequestError, StorageError, ToolExecutionError
from cobble.storage.json_values import JsonObject
from cobble.tools.catalog import ToolActionDefinition
from cobble.tools.contracts import ToolCallRequest, ToolExecutionOutput

_MAX_ARGUMENT_BYTES = 256 * 1024

_TYPE_CHECKS: dict[str, tuple[type, ...]] = {
    "string": (str,),
    "boolean": (bool,),
    "object": (dict,),
    "array": (list,),
    "null": (type(None),),
}


class McpToolArguments(BaseModel):
    """The envelope the broker passes to the MCP handler."""

    model_config = ConfigDict(extra="forbid")

    definition_id: str = Field(min_length=1, max_length=128)
    tool_name: str = Field(min_length=1, max_length=128)
    arguments: dict[str, JsonValue] = Field(default_factory=dict)


@dataclass(frozen=True, slots=True)
class McpCallOutcome:
    """What core reported for one tools/call."""

    tool: str
    is_error: bool
    content: tuple[dict[str, object], ...]
    elapsed_ms: int
    structured: JsonObject | None = None

    def text(self) -> str:
        """Flatten the text content blocks; other blocks stay in the raw payload."""

        parts: list[str] = []
        for block in self.content:
            if block.get("type") == "text" and isinstance(block.get("text"), str):
                parts.append(cast(str, block["text"]))
        return "\n".join(parts)


class McpCoreGateway(Protocol):
    """The one core verb this module needs."""

    def mcp_call(
        self,
        *,
        command: tuple[str, ...],
        tool: str,
        arguments: Mapping[str, object],
        timeout_seconds: float,
        environment_variables: dict[str, str] | None = None,
    ) -> dict[str, object]: ...


def validate_mcp_arguments(schema: JsonObject, arguments: dict[str, JsonValue]) -> JsonObject:
    """Check arguments against the schema a reviewer approved.

    This is deliberately a small, deterministic subset of JSON Schema: the types
    and constraints an MCP `inputSchema` actually uses. Anything the subset cannot
    judge (a `$ref`, a nested conditional) is refused rather than assumed safe.
    """

    encoded = json.dumps(arguments, ensure_ascii=False)
    if len(encoded.encode("utf-8")) > _MAX_ARGUMENT_BYTES:
        raise InvalidRequestError(
            code="mcp_tool.arguments_too_large",
            message="MCP tool arguments exceed the 256 KiB limit",
        )
    if "$ref" in schema or "oneOf" in schema or "anyOf" in schema or "allOf" in schema:
        raise InvalidRequestError(
            code="mcp_tool.schema_unsupported",
            message="This MCP tool schema uses constructs the reviewer cannot bound",
            hint="Wrap the tool in a server whose schema is a plain object",
        )
    declared_type = schema.get("type", "object")
    if declared_type != "object":
        raise InvalidRequestError(
            code="mcp_tool.schema_unsupported",
            message=f"MCP tool input schema must be an object, this one declares {declared_type}",
        )
    properties = schema.get("properties")
    declared = cast(dict[str, object], properties) if isinstance(properties, dict) else {}
    required = schema.get("required")
    if isinstance(required, list):
        for name in required:
            if isinstance(name, str) and name not in arguments:
                raise InvalidRequestError(
                    code="mcp_tool.arguments_invalid",
                    message=f"MCP tool argument {name!r} is required",
                )
    allow_extra = schema.get("additionalProperties", True)
    for name, value in arguments.items():
        if name not in declared:
            if allow_extra is False:
                raise InvalidRequestError(
                    code="mcp_tool.arguments_invalid",
                    message=f"MCP tool does not accept argument {name!r}",
                )
            continue
        definition = declared[name]
        if not isinstance(definition, dict):
            continue
        _check_value(name, value, cast(dict[str, object], definition))
    return cast(JsonObject, dict(arguments))


def _check_value(name: str, value: JsonValue, definition: dict[str, object]) -> None:
    expected = definition.get("type")
    if isinstance(expected, str):
        allowed = _TYPE_CHECKS.get(expected)
        if expected in {"number", "integer"}:
            if isinstance(value, bool) or not isinstance(value, (int, float)):
                raise _type_error(name, expected)
            if expected == "integer" and not isinstance(value, int):
                raise _type_error(name, expected)
        elif allowed is not None and not isinstance(value, allowed):
            raise _type_error(name, expected)
    enum = definition.get("enum")
    if isinstance(enum, list) and value not in enum:
        raise InvalidRequestError(
            code="mcp_tool.arguments_invalid",
            message=f"MCP tool argument {name!r} must be one of {enum}",
        )
    if isinstance(value, str):
        minimum = definition.get("minLength")
        if isinstance(minimum, int) and len(value) < minimum:
            raise InvalidRequestError(
                code="mcp_tool.arguments_invalid",
                message=f"MCP tool argument {name!r} is shorter than {minimum} characters",
            )
        maximum = definition.get("maxLength")
        if isinstance(maximum, int) and len(value) > maximum:
            raise InvalidRequestError(
                code="mcp_tool.arguments_invalid",
                message=f"MCP tool argument {name!r} is longer than {maximum} characters",
            )
    if isinstance(value, list) and isinstance(definition.get("items"), dict):
        items = cast(dict[str, object], definition["items"])
        for index, item in enumerate(value):
            _check_value(f"{name}[{index}]", item, items)


def _type_error(name: str, expected: str) -> InvalidRequestError:
    return InvalidRequestError(
        code="mcp_tool.arguments_invalid",
        message=f"MCP tool argument {name!r} must be a {expected}",
    )


class McpToolHandler:
    """Run one approved MCP tool and shape the result as a tool output."""

    def __init__(self, configuration: ConfigurationService, core: McpCoreGateway) -> None:
        self._configuration = configuration
        self._core = core

    def target(self, definition_id: str) -> McpToolTarget:
        """Resolve the approved target the broker should execute."""

        return self._configuration.mcp_tool_target(definition_id=definition_id)

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del definition
        envelope = McpToolArguments.model_validate(arguments.model_dump())
        target = self.target(envelope.definition_id)
        if target.tool_name != envelope.tool_name:
            raise InvalidRequestError(
                code="mcp_tool.identity_mismatch",
                message="The call names a tool that does not match the approved definition",
            )
        validated = validate_mcp_arguments(target.schema, envelope.arguments)
        payload = self._core.mcp_call(
            command=target.command,
            tool=target.tool_name,
            arguments=validated,
            timeout_seconds=target.timeout_seconds,
            environment_variables=target.environment_variables,
        )
        outcome = _outcome_from_core(payload)
        text = outcome.text()
        if outcome.is_error:
            raise ToolExecutionError(
                code="mcp.tool_failed",
                message=f"MCP tool {target.tool_name} reported a failure",
                hint=text[:500] or None,
                retryable=False,
                raw_output=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
                raw_mime_type="application/json",
            )
        facts: dict[str, JsonValue] = {
            "mcp_server_id": target.server_id,
            "mcp_tool": target.tool_name,
            "mcp_definition_id": target.definition_id,
            "mcp_schema_sha256": target.schema_sha256,
            "mcp_elapsed_ms": outcome.elapsed_ms,
            "mcp_content_blocks": len(outcome.content),
        }
        if outcome.structured is not None:
            facts["mcp_structured"] = outcome.structured
        preview = tuple(line for line in text.splitlines()[:20] if line.strip())
        return ToolExecutionOutput(
            summary=(text.strip() or f"MCP tool {target.tool_name} returned no text")[:2000],
            facts=facts,
            raw_output=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
            raw_mime_type="application/json",
            preview=preview,
        )

    def describe_run(self, *, run_id: str, request: ToolCallRequest) -> dict[str, object]:
        """Small audit payload helper for the broker."""

        del run_id
        return {"tool": request.tool.value, "action": request.action}


def _outcome_from_core(payload: dict[str, object]) -> McpCallOutcome:
    """Decode the `cobble mcp-call` stdout contract strictly."""

    tool = payload.get("tool")
    is_error = payload.get("is_error")
    content = payload.get("content")
    elapsed_ms = payload.get("elapsed_ms", 0)
    if (
        not isinstance(tool, str)
        or not isinstance(is_error, bool)
        or not isinstance(content, list)
        or isinstance(elapsed_ms, bool)
        or not isinstance(elapsed_ms, int)
    ):
        raise StorageError("Cobble core returned a malformed MCP call payload")
    structured = payload.get("structured")
    return McpCallOutcome(
        tool=tool,
        is_error=is_error,
        content=tuple(
            cast(dict[str, object], block) for block in content if isinstance(block, dict)
        ),
        elapsed_ms=elapsed_ms,
        structured=cast(JsonObject, structured) if isinstance(structured, dict) else None,
    )

"""ToolDefinition catalog projection (native catalog plus discovered MCP tools)."""

from typing import Literal, Protocol, cast

from pydantic import BaseModel, ConfigDict

from cobble.storage.json_values import JsonObject

ToolDefinitionSource = Literal["native", "mcp"]
AllowlistStatus = Literal["pending", "approved", "rejected"]


class ToolActionDefinitionView(Protocol):
    """Fields required to project one registered catalog action."""

    @property
    def tool(self) -> object: ...

    @property
    def action(self) -> str: ...

    @property
    def risk(self) -> object: ...

    @property
    def lane(self) -> object: ...

    @property
    def writer(self) -> bool: ...

    @property
    def idempotent(self) -> bool: ...

    @property
    def arguments_model(self) -> type[BaseModel]: ...

    @property
    def timeout_ms(self) -> int: ...


class McpToolDefinitionView(Protocol):
    """Fields required to project one discovered MCP tool."""

    @property
    def id(self) -> str: ...

    @property
    def server_id(self) -> str: ...

    @property
    def revision(self) -> int: ...

    @property
    def tool_name(self) -> str: ...

    @property
    def description(self) -> str: ...

    @property
    def schema_sha256(self) -> str: ...

    @property
    def schema(self) -> JsonObject: ...

    @property
    def allowlist_status(self) -> str: ...

    @property
    def execution_allowed(self) -> bool: ...

    @property
    def approved_by(self) -> str | None: ...

    @property
    def approved_at(self) -> str | None: ...

    @property
    def rejection_reason(self) -> str | None: ...

    @property
    def updated_at(self) -> str: ...


class ToolDefinitionResponse(BaseModel):
    """One executable tool definition.

    Native actions come from the checksum-locked Cobble catalog; they are already
    allowlisted, so `execution_allowed` is true. A discovered MCP tool carries
    execution authority only after a reviewer approved the schema identified by
    `schema_sha256`.
    """

    model_config = ConfigDict(extra="forbid")

    id: str
    source: ToolDefinitionSource
    name: str
    namespace: str
    category: str
    risk: str
    lane: str | None
    writer: bool | None
    idempotent: bool | None
    arguments_model: str | None
    timeout_ms: int | None
    input_schema: JsonObject
    description: str
    schema_sha256: str | None
    allowlist_status: AllowlistStatus
    execution_allowed: bool
    server_id: str | None = None
    revision: int | None = None
    approved_by: str | None = None
    approved_at: str | None = None
    rejection_reason: str | None = None
    updated_at: str | None = None

    @classmethod
    def from_action(
        cls,
        definition: ToolActionDefinitionView,
        *,
        arguments_model: str,
    ) -> ToolDefinitionResponse:
        """Project one native catalog action."""

        namespace = str(getattr(definition.tool, "value", definition.tool))
        return cls(
            id=f"native.{namespace}.{definition.action}",
            source="native",
            name=definition.action,
            namespace=namespace,
            category=namespace,
            risk=str(getattr(definition.risk, "value", definition.risk)),
            lane=str(getattr(definition.lane, "value", definition.lane)),
            writer=definition.writer,
            idempotent=definition.idempotent,
            arguments_model=arguments_model,
            timeout_ms=definition.timeout_ms,
            input_schema=definition.arguments_model.model_json_schema(),
            description="",
            schema_sha256=None,
            allowlist_status="approved",
            execution_allowed=True,
        )

    @classmethod
    def from_mcp_record(cls, record: McpToolDefinitionView) -> ToolDefinitionResponse:
        """Project one discovered MCP tool definition."""

        return cls(
            id=record.id,
            source="mcp",
            name=record.tool_name,
            namespace=record.server_id,
            category="mcp",
            risk="r0",
            lane=None,
            writer=None,
            idempotent=None,
            arguments_model=None,
            timeout_ms=None,
            input_schema=dict(record.schema),
            description=record.description,
            schema_sha256=record.schema_sha256,
            allowlist_status=cast("AllowlistStatus", record.allowlist_status),
            execution_allowed=record.execution_allowed,
            server_id=record.server_id,
            revision=record.revision,
            approved_by=record.approved_by,
            approved_at=record.approved_at,
            rejection_reason=record.rejection_reason,
            updated_at=record.updated_at,
        )


class ToolDefinitionListResponse(BaseModel):
    """Every tool definition the workbench can see."""

    model_config = ConfigDict(extra="forbid")

    catalog_version: str
    catalog_sha256: str
    tool_definitions: list[ToolDefinitionResponse]

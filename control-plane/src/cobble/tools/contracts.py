"""Tool call contracts and handler outputs."""

from dataclasses import dataclass
from enum import StrEnum

from pydantic import BaseModel, ConfigDict, Field, JsonValue


class ToolName(StrEnum):
    """The only model-facing tool namespaces."""

    case = "case"
    device = "device"
    frida = "frida"
    reverse = "reverse"
    network = "network"
    evidence = "evidence"
    shell = "shell"
    web = "web"
    subagent = "subagent"
    # Approved MCP server tools. The namespace is separate from the native
    # catalog: an MCP action is only executable after a reviewer approved that
    # server's schema for it.
    mcp = "mcp"


class RiskLevel(StrEnum):
    """Tool action risk levels."""

    r0 = "r0"
    r1 = "r1"
    r2 = "r2"
    r3 = "r3"


class ToolLane(StrEnum):
    """Execution lanes used for single-writer coordination."""

    evidence = "evidence"
    device = "device"
    static = "static"
    network = "network"
    process = "process"


class ToolRole(StrEnum):
    """Local caller roles for tool authorization."""

    operator = "operator"
    reviewer = "reviewer"
    admin = "admin"
    model_agent = "model_agent"


class ToolRunStatus(StrEnum):
    """Persisted tool run lifecycle."""

    awaiting_approval = "awaiting_approval"
    running = "running"
    completed = "completed"
    failed = "failed"
    cancelled = "cancelled"
    interrupted = "interrupted"


class ToolCallRequest(BaseModel):
    """A registered tool action request."""

    model_config = ConfigDict(extra="forbid")

    schema_version: str = Field(default="1.0", pattern=r"^1\.0$")
    case_id: str = Field(min_length=1, max_length=128)
    task_id: str | None = Field(default=None, max_length=128)
    tool: ToolName
    action: str = Field(pattern=r"^[a-z][a-z0-9_]{0,63}$")
    arguments: dict[str, JsonValue]
    requester: str = Field(min_length=1, max_length=128)
    role: ToolRole
    idempotency_key: str = Field(min_length=1, max_length=256)
    timeout_ms: int | None = Field(default=None, ge=1, le=300_000)


class ToolError(BaseModel):
    """Safe tool error returned to a local caller."""

    model_config = ConfigDict(extra="forbid")

    code: str
    category: str
    message: str
    hint: str | None = None
    retryable: bool = False


class ToolArtifactReference(BaseModel):
    """Artifact reference returned with a tool result."""

    model_config = ConfigDict(extra="forbid")

    id: str
    type: str
    sha256: str
    relative_path: str


class ToolUsage(BaseModel):
    """Bounded execution usage projection."""

    model_config = ConfigDict(extra="forbid")

    wall_ms: int = Field(ge=0)


class ToolCallResult(BaseModel):
    """Uniform tool result envelope."""

    model_config = ConfigDict(extra="forbid")

    schema_version: str = "1.0"
    ok: bool
    run_id: str
    status: ToolRunStatus
    tool: ToolName
    action: str
    summary: str = ""
    facts: dict[str, JsonValue] = Field(default_factory=dict)
    artifacts: list[ToolArtifactReference] = Field(default_factory=list)
    preview: list[str] = Field(default_factory=list)
    truncated: bool = False
    original_size: int = Field(default=0, ge=0)
    warnings: list[str] = Field(default_factory=list)
    next: list[str] = Field(default_factory=list)
    usage: ToolUsage
    error: ToolError | None = None
    approval_id: str | None = None


@dataclass(frozen=True, slots=True)
class ToolEvidenceDraft:
    """Trusted evidence content to persist after a tool output Artifact exists."""

    content: str
    locator: str
    note: str
    confidence: str = "observed"


@dataclass(frozen=True, slots=True)
class ToolExecutionOutput:
    """Raw handler output before artifact persistence and truncation."""

    summary: str
    facts: dict[str, JsonValue]
    raw_output: bytes
    raw_mime_type: str
    preview: tuple[str, ...] = ()
    warnings: tuple[str, ...] = ()
    next: tuple[str, ...] = ()
    evidence: tuple[ToolEvidenceDraft, ...] = ()
    retain_writer_lease: bool = False

"""HTTP contracts for the Workbench BFF."""

from pydantic import BaseModel, ConfigDict


class WorkbenchDashboardResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    environment: str
    case_count: int
    task_count: int
    active_task_count: int
    completed_task_count: int
    failed_task_count: int
    evidence_count: int
    tool_run_count: int
    pending_approval_count: int
    input_tokens: int
    output_tokens: int
    total_tokens: int
    cache_read_tokens: int


class WorkbenchCaseResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    name: str
    scope: str
    status: str
    environment: str
    created_at: str
    updated_at: str


class WorkbenchCaseListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[WorkbenchCaseResponse]
    next_cursor: str | None
    has_more: bool


class WorkbenchTaskResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    goal: str
    status: str
    created_at: str
    updated_at: str


class WorkbenchTaskListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[WorkbenchTaskResponse]
    next_cursor: str | None
    has_more: bool


class WorkbenchSessionResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    task_id: str
    role: str
    status: str
    created_at: str
    updated_at: str
    last_run_at: str | None


class WorkbenchSessionListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[WorkbenchSessionResponse]
    next_cursor: str | None
    has_more: bool


class WorkbenchChallengeResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    challenge_id: str
    case_id: str
    title: str
    status: str
    source: str
    environment: str
    created_at: str
    updated_at: str


class WorkbenchChallengeListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[WorkbenchChallengeResponse]
    next_cursor: str | None
    has_more: bool

"""Report HTTP contracts."""

from pydantic import BaseModel, ConfigDict, Field


class ReportCreateRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    case_id: str = Field(min_length=1, max_length=128)
    task_id: str = Field(min_length=1, max_length=128)
    agent_profile_id: str = Field(min_length=1, max_length=128)
    title: str = Field(min_length=1, max_length=200)
    evidence_ids: list[str] = Field(default_factory=list, max_length=500)


class ReportResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    case_id: str
    task_id: str
    agent_profile_id: str
    title: str
    status: str
    version: int | None
    artifact_id: str | None
    evidence_ids: list[str]
    failure: dict[str, object] | None
    created_at: str
    updated_at: str
    generated_at: str | None


class ReportListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[ReportResponse]


class ReportRevisionResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    report_id: str
    version: int
    artifact_id: str
    created_at: str


class ReportRevisionListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[ReportRevisionResponse]

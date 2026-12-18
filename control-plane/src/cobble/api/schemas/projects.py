"""Project and Challenge HTTP contracts."""

from typing import Literal

from pydantic import BaseModel, ConfigDict, Field

Environment = Literal["production", "test"]
ProjectSource = Literal["platform", "local", "import", "legacy_case_projection"]
ChallengeSource = Literal["platform", "local", "import", "legacy_case_projection"]
ChallengeStatus = Literal["unseen", "active", "solved", "failed", "archived"]


class ProjectCreateRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    name: str = Field(min_length=1, max_length=160)
    description: str = Field(default="", max_length=8000)
    environment: Environment = "production"
    source: ProjectSource = "local"
    external_id: str | None = Field(default=None, min_length=1, max_length=256)
    default_model_id: str | None = Field(default=None, max_length=128)
    default_agent_id: str | None = Field(default=None, max_length=128)


class ProjectUpdateRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    name: str | None = Field(default=None, min_length=1, max_length=160)
    description: str | None = Field(default=None, max_length=8000)
    default_model_id: str | None = Field(default=None, max_length=128)
    default_agent_id: str | None = Field(default=None, max_length=128)
    default_case_id: str | None = Field(default=None, max_length=128)


class ProjectResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    schema_version: str
    name: str
    description: str
    status: str
    environment: str
    default_model_id: str | None
    default_agent_id: str | None
    default_case_id: str | None
    source: str
    external_id: str | None
    source_id: str
    source_hash: str
    projection_version: str
    revision: int
    created_at: str
    updated_at: str


class ProjectListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[ProjectResponse]
    next_cursor: str | None
    has_more: bool


class ChallengeCreateRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    project_id: str = Field(min_length=1, max_length=128)
    source: ChallengeSource = "local"
    external_id: str | None = Field(default=None, min_length=1, max_length=256)
    title: str = Field(min_length=1, max_length=200)
    category: str = Field(default="", max_length=128)
    description: str = Field(default="", max_length=64000)
    score: int = Field(default=0, ge=0, le=100_000_000)
    status: ChallengeStatus = "unseen"
    flag_format: str = Field(default="", max_length=1000)
    submission_policy: dict[str, object] = Field(default_factory=dict)


class ChallengeUpdateRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    title: str | None = Field(default=None, min_length=1, max_length=200)
    category: str | None = Field(default=None, max_length=128)
    description: str | None = Field(default=None, max_length=64000)
    score: int | None = Field(default=None, ge=0, le=100_000_000)
    status: ChallengeStatus | None = None
    flag_format: str | None = Field(default=None, max_length=1000)
    submission_policy: dict[str, object] | None = None


class ChallengeResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str
    challenge_id: str
    schema_version: str
    project_id: str
    environment: str
    source: str
    external_id: str | None
    title: str
    category: str
    description: str
    score: int
    status: str
    flag_format: str
    submission_policy: dict[str, object]
    attachment_ids: list[str]
    case_ids: list[str]
    source_id: str
    source_hash: str
    projection_version: str
    revision: int
    created_at: str
    updated_at: str


class ChallengeReopenRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    reason: str = Field(min_length=1, max_length=2000)
    source: str = Field(default="operator", min_length=1, max_length=128)


class ChallengeReopenResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    challenge: ChallengeResponse
    reopened: bool
    feedback_fact_id: int
    feedback_fact_source: str
    feedback_fact_content: str


class ChallengeListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[ChallengeResponse]
    next_cursor: str | None
    has_more: bool


class BundleFileRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    filename: str = Field(min_length=1, max_length=512)
    mime_type: str = Field(min_length=1, max_length=255)
    content_base64: str = Field(min_length=1, max_length=16 * 1024 * 1024)


class ChallengeImportRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    project_id: str = Field(min_length=1, max_length=128)
    case_name: str = Field(min_length=1, max_length=120)
    source_id: str | None = Field(default=None, min_length=1, max_length=256)
    title: str = Field(min_length=1, max_length=200)
    category: str = Field(default="", max_length=128)
    description: str = Field(default="", max_length=64000)
    score: int = Field(default=0, ge=0, le=100_000_000)
    flag_format: str = Field(default="", max_length=1000)
    submission_policy: dict[str, object] = Field(default_factory=dict)
    files: list[BundleFileRequest] = Field(default_factory=list, max_length=64)


class ChallengeImportResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    challenge: ChallengeResponse
    case_id: str
    attachment_ids: list[str]
    import_status: Literal["completed"]


class ChallengeAttachmentResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    attachment_id: str
    challenge_id: str
    artifact_id: str
    filename: str
    mime_type: str
    size_bytes: int
    sha256: str
    ordinal: int
    created_at: str


class ChallengeAttachmentListResponse(BaseModel):
    model_config = ConfigDict(extra="forbid")

    items: list[ChallengeAttachmentResponse]

"""Project and Challenge CRUD, import, archive, and attachment routes."""

from typing import Annotated, cast

from fastapi import APIRouter, Depends, Header, Query, status

from cobble.api.dependencies import (
    get_project_challenge_service,
    get_workbench_service,
)
from cobble.api.schemas.projects import (
    ChallengeAttachmentListResponse,
    ChallengeAttachmentResponse,
    ChallengeCreateRequest,
    ChallengeImportRequest,
    ChallengeImportResponse,
    ChallengeListResponse,
    ChallengeReopenRequest,
    ChallengeReopenResponse,
    ChallengeResponse,
    ChallengeUpdateRequest,
    ProjectCreateRequest,
    ProjectListResponse,
    ProjectResponse,
    ProjectUpdateRequest,
)
from cobble.components.projects import BundleFile, ProjectChallengeService
from cobble.components.workbench import WorkbenchService
from cobble.errors import InvalidRequestError
from cobble.storage.json_values import JsonObject
from cobble.storage.projects import ChallengeRecord, ProjectRecord

router = APIRouter(prefix="/api/v1/workbench", tags=["projects"])


@router.get("/projects", response_model=ProjectListResponse)
def list_projects(
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
    environment: str = Query(default="production", pattern="^(production|test)$"),
    status_filter: str | None = Query(default=None, alias="status"),
    limit: int = Query(default=50, ge=1, le=200),
    cursor: str | None = Query(default=None, min_length=1, max_length=4096),
) -> ProjectListResponse:
    records, next_cursor = service.list_projects(
        environment=environment,
        status=status_filter,
        limit=limit,
        cursor=cursor,
    )
    return ProjectListResponse(
        items=[project_response(record) for record in records],
        next_cursor=next_cursor,
        has_more=next_cursor is not None,
    )


@router.post("/projects", response_model=ProjectResponse, status_code=status.HTTP_201_CREATED)
def create_project(
    request: ProjectCreateRequest,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
) -> ProjectResponse:
    return project_response(
        service.create_project(
            name=request.name,
            description=request.description,
            environment=request.environment,
            source=request.source,
            external_id=request.external_id,
            default_model_id=request.default_model_id,
            default_agent_id=request.default_agent_id,
        )
    )


@router.get("/projects/{project_id}", response_model=ProjectResponse)
def get_project(
    project_id: str,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
) -> ProjectResponse:
    return project_response(service.get_project(project_id))


@router.patch("/projects/{project_id}", response_model=ProjectResponse)
def update_project(
    project_id: str,
    request: ProjectUpdateRequest,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> ProjectResponse:
    return project_response(
        service.update_project(
            project_id=project_id,
            expected_revision=_revision(if_match),
            name=request.name,
            description=request.description,
            default_model_id=request.default_model_id,
            default_agent_id=request.default_agent_id,
            default_case_id=request.default_case_id,
        )
    )


@router.post("/projects/{project_id}/archive", response_model=ProjectResponse)
def archive_project(
    project_id: str,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> ProjectResponse:
    return project_response(
        service.archive_project(project_id=project_id, expected_revision=_revision(if_match))
    )


@router.get("/challenges", response_model=ChallengeListResponse)
def list_challenges(
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
    workbench: Annotated[WorkbenchService, Depends(get_workbench_service)],
    environment: str = Query(default="production", pattern="^(production|test)$"),
    project_id: str | None = Query(default=None, min_length=1, max_length=128),
    limit: int = Query(default=50, ge=1, le=200),
    cursor: str | None = Query(default=None, min_length=1, max_length=4096),
) -> ChallengeListResponse:
    records, next_cursor = service.list_challenges(
        environment=environment,
        project_id=project_id,
        limit=limit,
        cursor=cursor,
    )
    return ChallengeListResponse(
        items=[challenge_response(workbench, record) for record in records],
        next_cursor=next_cursor,
        has_more=next_cursor is not None,
    )


@router.post("/challenges/import-bundle", response_model=ChallengeImportResponse, status_code=202)
def import_bundle(
    request: ChallengeImportRequest,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
    workbench: Annotated[WorkbenchService, Depends(get_workbench_service)],
) -> ChallengeImportResponse:
    result = service.import_bundle(
        project_id=request.project_id,
        case_name=request.case_name,
        source_id=request.source_id,
        title=request.title,
        category=request.category,
        description=request.description,
        score=request.score,
        flag_format=request.flag_format,
        submission_policy=_json_object(request.submission_policy),
        files=tuple(
            BundleFile(
                filename=file.filename,
                mime_type=file.mime_type,
                content_base64=file.content_base64,
            )
            for file in request.files
        ),
    )
    return ChallengeImportResponse(
        challenge=challenge_response(workbench, result.challenge),
        case_id=result.case_id,
        attachment_ids=list(result.attachment_ids),
        import_status="completed",
    )


@router.post("/challenges", response_model=ChallengeResponse, status_code=status.HTTP_201_CREATED)
def create_challenge(
    request: ChallengeCreateRequest,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
    workbench: Annotated[WorkbenchService, Depends(get_workbench_service)],
) -> ChallengeResponse:
    record = service.create_challenge(
        project_id=request.project_id,
        source=request.source,
        external_id=request.external_id,
        title=request.title,
        category=request.category,
        description=request.description,
        score=request.score,
        status=request.status,
        flag_format=request.flag_format,
        submission_policy=_json_object(request.submission_policy),
    )
    return challenge_response(workbench, record)


@router.get("/challenges/{challenge_id}", response_model=ChallengeResponse)
def get_challenge(
    challenge_id: str,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
    workbench: Annotated[WorkbenchService, Depends(get_workbench_service)],
) -> ChallengeResponse:
    return challenge_response(workbench, service.get_challenge(challenge_id))


@router.patch("/challenges/{challenge_id}", response_model=ChallengeResponse)
def update_challenge(
    challenge_id: str,
    request: ChallengeUpdateRequest,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
    workbench: Annotated[WorkbenchService, Depends(get_workbench_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> ChallengeResponse:
    record = service.update_challenge(
        challenge_id=challenge_id,
        expected_revision=_revision(if_match),
        title=request.title,
        category=request.category,
        description=request.description,
        score=request.score,
        status=request.status,
        flag_format=request.flag_format,
        submission_policy=None
        if request.submission_policy is None
        else _json_object(request.submission_policy),
    )
    return challenge_response(workbench, record)


@router.post("/challenges/{challenge_id}/archive", response_model=ChallengeResponse)
def archive_challenge(
    challenge_id: str,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
    workbench: Annotated[WorkbenchService, Depends(get_workbench_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> ChallengeResponse:
    return challenge_response(
        workbench,
        service.archive_challenge(
            challenge_id=challenge_id,
            expected_revision=_revision(if_match),
        ),
    )


@router.post("/challenges/{challenge_id}/reopen", response_model=ChallengeReopenResponse)
def reopen_challenge(
    challenge_id: str,
    request: ChallengeReopenRequest,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
    workbench: Annotated[WorkbenchService, Depends(get_workbench_service)],
    if_match: str | None = Header(default=None, alias="If-Match"),
) -> ChallengeReopenResponse:
    """Reopen a solved challenge by appending an external-feedback fact in core."""

    record, outcome = service.reopen_challenge(
        challenge_id=challenge_id,
        expected_revision=_revision(if_match),
        reason=request.reason,
        source=request.source,
    )
    return ChallengeReopenResponse(
        challenge=challenge_response(workbench, record),
        reopened=bool(outcome.get("reopened")),
        feedback_fact_id=int(cast("int", outcome.get("feedback_fact_id", 0))),
        feedback_fact_source=str(outcome.get("feedback_fact_source", "")),
        feedback_fact_content=str(outcome.get("feedback_fact_content", "")),
    )


@router.get(
    "/challenges/{challenge_id}/attachments",
    response_model=ChallengeAttachmentListResponse,
)
def list_challenge_attachments(
    challenge_id: str,
    service: Annotated[ProjectChallengeService, Depends(get_project_challenge_service)],
) -> ChallengeAttachmentListResponse:
    return ChallengeAttachmentListResponse(
        items=[
            ChallengeAttachmentResponse(
                attachment_id=attachment.id,
                challenge_id=attachment.challenge_id,
                artifact_id=artifact.id,
                filename=attachment.filename,
                mime_type=artifact.mime_type,
                size_bytes=artifact.size_bytes,
                sha256=artifact.sha256,
                ordinal=attachment.ordinal,
                created_at=attachment.created_at,
            )
            for attachment, artifact in service.attachments(challenge_id)
        ]
    )


def project_response(record: ProjectRecord) -> ProjectResponse:
    return ProjectResponse(
        id=record.id,
        schema_version=record.schema_version,
        name=record.name,
        description=record.description,
        status=record.status,
        environment=record.environment,
        default_model_id=record.default_model_id,
        default_agent_id=record.default_agent_id,
        default_case_id=record.default_case_id,
        source=record.source,
        external_id=record.external_id,
        source_id=record.source_id,
        source_hash=record.source_hash,
        projection_version=record.projection_version,
        revision=record.revision,
        created_at=record.created_at,
        updated_at=record.updated_at,
    )


def challenge_response(workbench: WorkbenchService, record: ChallengeRecord) -> ChallengeResponse:
    case_ids, attachment_ids = workbench.challenge_links(record.id)
    return ChallengeResponse(
        id=record.id,
        challenge_id=record.id,
        schema_version=record.schema_version,
        project_id=record.project_id,
        environment=record.environment,
        source=record.source,
        external_id=record.external_id,
        title=record.title,
        category=record.category,
        description=record.description,
        score=record.score,
        status=record.status,
        flag_format=record.flag_format,
        submission_policy=dict(record.submission_policy),
        attachment_ids=list(attachment_ids),
        case_ids=list(case_ids),
        source_id=record.source_id,
        source_hash=record.source_hash,
        projection_version=record.projection_version,
        revision=record.revision,
        created_at=record.created_at,
        updated_at=record.updated_at,
    )


def _json_object(value: dict[str, object]) -> JsonObject:
    return cast("JsonObject", value)


def _revision(if_match: str | None) -> int:
    if if_match is None:
        raise InvalidRequestError(
            code="resource.if_match_required",
            message="If-Match is required for this update",
        )
    try:
        revision = int(if_match.strip().strip('"'))
    except ValueError as exc:
        raise InvalidRequestError(
            code="resource.if_match_invalid",
            message="If-Match must contain a positive revision number",
        ) from exc
    if revision < 1:
        raise InvalidRequestError(
            code="resource.if_match_invalid",
            message="If-Match must contain a positive revision number",
        )
    return revision

"""Durable Markdown Report endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query, Response, status

from cobble.api.dependencies import get_report_service
from cobble.api.schemas.reports import (
    ReportCreateRequest,
    ReportListResponse,
    ReportResponse,
    ReportRevisionListResponse,
    ReportRevisionResponse,
)
from cobble.components.reports import ReportRecord, ReportService

router = APIRouter(prefix="/api/v1/workbench/reports", tags=["reports"])


@router.post("", response_model=ReportResponse, status_code=status.HTTP_202_ACCEPTED)
def create_report(
    request: ReportCreateRequest,
    service: Annotated[ReportService, Depends(get_report_service)],
) -> ReportResponse:
    return _response(
        service.create(
            case_id=request.case_id,
            task_id=request.task_id,
            agent_profile_id=request.agent_profile_id,
            title=request.title,
            evidence_ids=tuple(request.evidence_ids),
            session_id=request.session_id,
            allow_deterministic_fallback=request.allow_deterministic_fallback,
        )
    )


@router.get("", response_model=ReportListResponse)
def list_reports(
    service: Annotated[ReportService, Depends(get_report_service)],
    case_id: str = Query(min_length=1),
    environment: str = Query(default="production", pattern="^(production|test)$"),
    limit: int = Query(default=50, ge=1, le=200),
) -> ReportListResponse:
    return ReportListResponse(
        items=[
            _response(item)
            for item in service.list_for_case(case_id=case_id, environment=environment, limit=limit)
        ]
    )


@router.get("/{report_id}", response_model=ReportResponse)
def get_report(
    report_id: str,
    service: Annotated[ReportService, Depends(get_report_service)],
) -> ReportResponse:
    return _response(service.get(report_id))


@router.post(
    "/{report_id}/retry", response_model=ReportResponse, status_code=status.HTTP_202_ACCEPTED
)
def retry_report(
    report_id: str,
    service: Annotated[ReportService, Depends(get_report_service)],
) -> ReportResponse:
    return _response(service.retry(report_id))


@router.get("/{report_id}/revisions", response_model=ReportRevisionListResponse)
def list_report_revisions(
    report_id: str,
    service: Annotated[ReportService, Depends(get_report_service)],
) -> ReportRevisionListResponse:
    return ReportRevisionListResponse(
        items=[
            ReportRevisionResponse(
                report_id=item.report_id,
                version=item.version,
                artifact_id=item.artifact_id,
                created_at=item.created_at,
            )
            for item in service.revisions(report_id)
        ]
    )


@router.get("/{report_id}/content")
def get_report_content(
    report_id: str,
    service: Annotated[ReportService, Depends(get_report_service)],
) -> Response:
    report, content = service.content(report_id)
    return Response(
        content=content,
        media_type="text/markdown",
        headers={
            "Content-Disposition": f'inline; filename="{report.id}.md"',
            "X-Cobble-Report-Version": str(report.version),
        },
    )


def _response(record: ReportRecord) -> ReportResponse:
    return ReportResponse(
        id=record.id,
        case_id=record.case_id,
        challenge_id=record.challenge_id,
        task_id=record.task_id,
        session_id=record.session_id,
        agent_profile_id=record.agent_profile_id,
        title=record.title,
        status=record.status,
        version=record.version,
        artifact_id=record.artifact_id,
        evidence_ids=list(record.evidence_ids),
        failure=record.failure,
        generation_mode=record.generation_mode,
        attempt_count=record.attempt_count,
        created_at=record.created_at,
        updated_at=record.updated_at,
        generated_at=record.generated_at,
    )

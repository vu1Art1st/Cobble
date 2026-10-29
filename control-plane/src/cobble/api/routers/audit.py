"""Case audit verification and export endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends, status

from cobble.api.dependencies import get_audit_log
from cobble.api.schemas.audit import AuditExportResponse, AuditVerificationResponse
from cobble.components.audit_log import AuditLog

router = APIRouter(prefix="/api/v1/audit", tags=["audit"])


@router.get(
    "/cases/{case_id}/verify",
    response_model=AuditVerificationResponse,
)
def verify_case_audit(
    case_id: str,
    audit: Annotated[AuditLog, Depends(get_audit_log)],
) -> AuditVerificationResponse:
    """Verify one case audit hash chain."""

    return AuditVerificationResponse.from_record(audit.verify(case_id))


@router.post(
    "/cases/{case_id}/exports",
    response_model=AuditExportResponse,
    status_code=status.HTTP_201_CREATED,
)
def export_case_audit(
    case_id: str,
    audit: Annotated[AuditLog, Depends(get_audit_log)],
) -> AuditExportResponse:
    """Create one local case audit bundle."""

    return AuditExportResponse.from_record(audit.export(case_id))

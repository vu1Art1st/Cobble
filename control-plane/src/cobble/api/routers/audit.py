"""Case audit verification and export endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends, status

from cobble.api.dependencies import get_audit_log
from cobble.api.schemas.audit import (
    AuditExportResponse,
    AuditVerificationResponse,
    GlobalAuditEventResponse,
    GlobalAuditResponse,
)
from cobble.components.audit_log import AuditLog

router = APIRouter(prefix="/api/v1/audit", tags=["audit"])


@router.get("/global", response_model=GlobalAuditResponse)
def read_global_audit(
    audit: Annotated[AuditLog, Depends(get_audit_log)],
) -> GlobalAuditResponse:
    """Read the global chain and its verification.

    An MCP tool approval belongs to no case, so it cannot live in a case chain.
    Auditors still need to read it back and see that it has not been edited.
    """

    return GlobalAuditResponse(
        events=[GlobalAuditEventResponse.from_record(item) for item in audit.list_global()],
        verification=AuditVerificationResponse.from_record(audit.verify_global()),
    )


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

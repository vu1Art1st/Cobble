"""Case REST endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query, status

from cobble.api.dependencies import get_case_catalog
from cobble.api.schemas.cases import CaseCreateRequest, CaseListResponse, CaseResponse
from cobble.components.case_catalog import CaseCatalog

router = APIRouter(prefix="/api/v1/cases", tags=["cases"])


@router.post("", response_model=CaseResponse, status_code=status.HTTP_201_CREATED)
def create_case(
    request: CaseCreateRequest,
    catalog: Annotated[CaseCatalog, Depends(get_case_catalog)],
) -> CaseResponse:
    """Create a locally authorized case."""

    record = catalog.create(
        name=request.name,
        scope=request.scope,
        environment=request.environment,
        project_id=request.project_id,
        challenge_id=request.challenge_id,
    )
    return CaseResponse.from_record(record)


@router.get("", response_model=CaseListResponse)
def list_cases(
    catalog: Annotated[CaseCatalog, Depends(get_case_catalog)],
    limit: int = Query(default=50, ge=1, le=200),
    environment: str = Query(default="production", pattern="^(production|test)$"),
) -> CaseListResponse:
    """List recently updated cases."""

    records = catalog.list(environment=environment, limit=limit)
    return CaseListResponse(cases=[CaseResponse.from_record(record) for record in records])


@router.get("/{case_id}", response_model=CaseResponse)
def get_case(
    case_id: str,
    catalog: Annotated[CaseCatalog, Depends(get_case_catalog)],
) -> CaseResponse:
    """Read one case."""

    return CaseResponse.from_record(catalog.get(case_id))

"""Case-scoped Artifact upload and listing endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query, Request, status

from cobble.api.dependencies import get_artifact_catalog, get_storage_settings
from cobble.api.schemas.artifacts import ArtifactListResponse, ArtifactResponse
from cobble.components.artifact_catalog import ArtifactCatalog
from cobble.errors import ResourceLimitError
from cobble.settings import StorageSettings

router = APIRouter(prefix="/api/v1", tags=["artifacts"])


@router.post(
    "/cases/{case_id}/artifacts/apk",
    response_model=ArtifactResponse,
    status_code=status.HTTP_201_CREATED,
)
async def ingest_apk(
    case_id: str,
    request: Request,
    catalog: Annotated[ArtifactCatalog, Depends(get_artifact_catalog)],
    storage: Annotated[StorageSettings, Depends(get_storage_settings)],
    filename: str = Query(min_length=5, max_length=255),
) -> ArtifactResponse:
    """Upload one bounded APK body into the selected case."""

    content = await _read_bounded_body(request, storage.artifact_ingest_limit_bytes)
    record = catalog.ingest_apk(case_id=case_id, filename=filename, content=content)
    return ArtifactResponse.from_record(record)


@router.get("/artifacts", response_model=ArtifactListResponse)
def list_artifacts(
    catalog: Annotated[ArtifactCatalog, Depends(get_artifact_catalog)],
    case_id: str = Query(min_length=1),
    limit: int = Query(default=50, ge=1, le=200),
) -> ArtifactListResponse:
    """List ingested APK Artifacts inside one case."""

    records = catalog.list_apks(case_id=case_id, limit=limit)
    return ArtifactListResponse(
        artifacts=[ArtifactResponse.from_record(record) for record in records]
    )


async def _read_bounded_body(request: Request, limit: int) -> bytes:
    content = bytearray()
    async for chunk in request.stream():
        if len(content) + len(chunk) > limit:
            raise ResourceLimitError(
                code="artifact.ingest_limit_exceeded",
                message="APK upload exceeds the configured ingest limit",
            )
        content.extend(chunk)
    return bytes(content)

"""Evidence and artifact content endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query, Response

from cobble.api.dependencies import get_evidence_catalog
from cobble.api.schemas.evidence import (
    EvidenceListResponse,
    EvidenceResponse,
    EvidenceSearchResponse,
    EvidenceSearchResultResponse,
)
from cobble.components.evidence_catalog import EvidenceCatalog

router = APIRouter(prefix="/api/v1", tags=["evidence"])
_SEARCH_SNIPPET_CHARS = 1000


@router.get("/evidence", response_model=EvidenceListResponse)
def list_evidence(
    catalog: Annotated[EvidenceCatalog, Depends(get_evidence_catalog)],
    case_id: str = Query(min_length=1),
    limit: int = Query(default=50, ge=1, le=200),
) -> EvidenceListResponse:
    """List evidence references only inside one case."""

    records = catalog.list(case_id=case_id, limit=limit)
    return EvidenceListResponse(
        evidence=[EvidenceResponse.from_record(record) for record in records]
    )


@router.get("/evidence/search", response_model=EvidenceSearchResponse)
def search_evidence(
    catalog: Annotated[EvidenceCatalog, Depends(get_evidence_catalog)],
    case_id: str = Query(min_length=1),
    q: str = Query(min_length=1, max_length=500),
    limit: int = Query(default=20, ge=1, le=100),
) -> EvidenceSearchResponse:
    """Search case-scoped FTS chunks and return bounded snippets."""

    results = catalog.search(case_id=case_id, query=q, limit=limit)
    return EvidenceSearchResponse(
        query=q,
        results=[
            EvidenceSearchResultResponse(
                chunk_id=result.chunk.id,
                evidence_id=result.evidence_id,
                artifact_id=result.chunk.artifact_id,
                locator=result.chunk.locator,
                snippet=result.chunk.content[:_SEARCH_SNIPPET_CHARS],
                truncated=len(result.chunk.content) > _SEARCH_SNIPPET_CHARS,
                rank=result.rank,
            )
            for result in results
        ],
    )


@router.get("/evidence/{evidence_id}", response_model=EvidenceResponse)
def get_evidence(
    evidence_id: str,
    catalog: Annotated[EvidenceCatalog, Depends(get_evidence_catalog)],
    case_id: str = Query(min_length=1),
) -> EvidenceResponse:
    """Read one evidence reference inside its case."""

    return EvidenceResponse.from_record(catalog.get(case_id=case_id, evidence_id=evidence_id))


@router.get("/artifacts/{artifact_id}/content")
def get_artifact_content(
    artifact_id: str,
    catalog: Annotated[EvidenceCatalog, Depends(get_evidence_catalog)],
    case_id: str = Query(min_length=1),
) -> Response:
    """Read bounded artifact content after a case-scoped lookup."""

    artifact, content = catalog.read_artifact(case_id=case_id, artifact_id=artifact_id)
    return Response(
        content=content,
        media_type=artifact.mime_type,
        headers={
            "Content-Disposition": "inline",
            # ADR-0032: write both names for one release cycle; the new one wins.
            "X-Cobble-Artifact-SHA256": artifact.sha256,
            "X-Cairn-Artifact-SHA256": artifact.sha256,
        },
    )

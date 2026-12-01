"""The Challenge flag ledger: reads plus the Phase 4 write path.

Cobble core keeps the facts. This router validates the wire contract, forwards
the operator's intent, and returns core's own answer: the candidate row, the
grounding decision core's verification path made, or the platform's submission
verdict.
"""

from typing import Annotated

from fastapi import APIRouter, Depends, Query, status

from cobble.api.dependencies import get_challenge_flag_service
from cobble.api.schemas.challenge_flags import (
    CandidateCreateRequest,
    CandidateFlagResponse,
    CandidateGroundingResponse,
    CandidateRejectRequest,
    FlagLedgerResponse,
    SubmissionCreateRequest,
    SubmissionResponse,
)
from cobble.components.challenge_flags import ChallengeFlagService

router = APIRouter(prefix="/api/v1/challenges", tags=["flags"])


@router.get("/{challenge_id}/candidates", response_model=FlagLedgerResponse)
def list_candidate_flags(
    challenge_id: str,
    service: Annotated[ChallengeFlagService, Depends(get_challenge_flag_service)],
    limit: int = Query(default=200, ge=1, le=500),
) -> FlagLedgerResponse:
    """List a Challenge's candidate flags, their grounding and its submissions."""

    return FlagLedgerResponse.from_ledger(service.ledger(challenge_id, limit=limit))


@router.post(
    "/{challenge_id}/candidates",
    response_model=CandidateFlagResponse,
    status_code=status.HTTP_201_CREATED,
)
def create_candidate_flag(
    challenge_id: str,
    request: CandidateCreateRequest,
    service: Annotated[ChallengeFlagService, Depends(get_challenge_flag_service)],
) -> CandidateFlagResponse:
    """Propose a candidate flag literal with the fact it came from.

    A literal without provenance is refused (`candidate.source_required`), and a
    repeated literal replays the stored candidate instead of creating a second
    fact. The request id is returned in the `x-request-id` response header.
    """

    candidate, _created = service.create_candidate(
        challenge_id,
        source_fact_id=request.source_fact_id,
        flag=request.flag,
        body=request.body,
    )
    return CandidateFlagResponse.from_record(candidate)


@router.post(
    "/{challenge_id}/candidates/{candidate_id}/ground",
    response_model=CandidateGroundingResponse,
)
def ground_candidate_flag(
    challenge_id: str,
    candidate_id: int,
    service: Annotated[ChallengeFlagService, Depends(get_challenge_flag_service)],
) -> CandidateGroundingResponse:
    """Ground one candidate through core's verification path.

    The decision is core's: the BFF never re-implements the literal gate or the
    replay verification. A rejected or already-decided candidate is a typed
    conflict, not a silent success.
    """

    return CandidateGroundingResponse.from_record(
        service.ground_candidate(challenge_id, candidate_id)
    )


@router.post(
    "/{challenge_id}/candidates/{candidate_id}/reject",
    response_model=CandidateFlagResponse,
)
def reject_candidate_flag(
    challenge_id: str,
    candidate_id: int,
    request: CandidateRejectRequest,
    service: Annotated[ChallengeFlagService, Depends(get_challenge_flag_service)],
) -> CandidateFlagResponse:
    """Reject one candidate, recording the reason in the ledger."""

    candidate = service.reject_candidate(challenge_id, candidate_id, reason=request.reason)
    return CandidateFlagResponse.from_record(candidate)


@router.post(
    "/{challenge_id}/submissions",
    response_model=SubmissionResponse,
    status_code=status.HTTP_201_CREATED,
)
def create_submission(
    challenge_id: str,
    request: SubmissionCreateRequest,
    service: Annotated[ChallengeFlagService, Depends(get_challenge_flag_service)],
) -> SubmissionResponse:
    """Submit one grounded candidate and return the platform's own verdict."""

    submission = service.create_submission(
        challenge_id, request.candidate_id, flag=request.flag
    )
    return SubmissionResponse.from_record(submission)

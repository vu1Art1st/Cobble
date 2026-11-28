"""Read-only reads of Cobble core's flag ledger for one Challenge."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_challenge_flag_service
from cobble.api.schemas.challenge_flags import FlagLedgerResponse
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

"""Usage Ledger endpoints."""

from typing import Annotated

from fastapi import APIRouter, Depends, Query

from cobble.api.dependencies import get_usage_ledger_repository
from cobble.api.schemas.usage import LlmCallResponse, UsageSummaryResponse
from cobble.storage.usage import UsageLedgerRepository

router = APIRouter(prefix="/api/v1", tags=["usage"])


@router.get("/usage/summary", response_model=UsageSummaryResponse)
def get_usage_summary(
    usage: Annotated[UsageLedgerRepository, Depends(get_usage_ledger_repository)],
    case_id: str = Query(min_length=1),
) -> UsageSummaryResponse:
    """Return case-scoped token and status totals."""

    return UsageSummaryResponse.from_summary(usage.summary(case_id=case_id))


@router.get("/llm/calls/{call_id}", response_model=LlmCallResponse)
def get_llm_call(
    call_id: str,
    usage: Annotated[UsageLedgerRepository, Depends(get_usage_ledger_repository)],
) -> LlmCallResponse:
    """Read one logical model call."""

    return LlmCallResponse.from_record(usage.get_call(call_id))

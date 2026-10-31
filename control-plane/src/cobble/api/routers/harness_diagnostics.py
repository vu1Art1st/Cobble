"""Side-effect-free managed harness diagnostics endpoint."""

from typing import Annotated

from fastapi import APIRouter, Depends

from cobble.api.dependencies import get_harness_control
from cobble.api.schemas.harness_diagnostics import HarnessDiagnosticsResponse
from cobble.components.harness_control import HarnessControl

router = APIRouter(prefix="/api/v1/harness", tags=["harness"])


@router.get("/diagnostics", response_model=HarnessDiagnosticsResponse)
def get_harness_diagnostics(
    control: Annotated[HarnessControl, Depends(get_harness_control)],
) -> HarnessDiagnosticsResponse:
    """Inspect harness readiness without starting the managed runtime."""

    return HarnessDiagnosticsResponse.from_record(control.diagnostics())

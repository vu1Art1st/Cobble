"""Side-effect-free readiness checks for the optional managed harness."""

from dataclasses import dataclass
from os import R_OK, W_OK, access
from pathlib import Path
from typing import Literal

from cobble.harness.dsh_runtime import (
    effective_profile_name,
    dsh_import_available,
    dsh_runtime_version,
    dsh_sdk_version,
)
from cobble.settings import HarnessSettings

DiagnosticLevel = Literal["ok", "warning", "error"]
DiagnosticState = Literal["disabled", "ready", "degraded"]


@dataclass(frozen=True, slots=True)
class HarnessDiagnosticCheck:
    """One safe diagnostic result without filesystem paths or environment data."""

    id: str
    status: DiagnosticLevel
    message: str
    hint: str | None = None


@dataclass(frozen=True, slots=True)
class HarnessDiagnosticSnapshot:
    """Projection of harness configuration and host readiness."""

    state: DiagnosticState
    enabled: bool
    mode: str
    running: bool
    profile: str
    provider: str
    model: str
    sdk_available: bool
    sdk_version: str
    runtime_version: str
    checks: tuple[HarnessDiagnosticCheck, ...]


def diagnose_harness(
    settings: HarnessSettings,
    *,
    running: bool,
) -> HarnessDiagnosticSnapshot:
    """Inspect configuration and dependencies without starting the runtime."""

    sdk_available = dsh_import_available()
    checks = [
        HarnessDiagnosticCheck(
            id="harness.enabled",
            status="ok",
            message="Harness is enabled" if settings.enabled else "Harness is disabled",
        ),
        HarnessDiagnosticCheck(
            id="sdk.import",
            status="ok" if sdk_available else "error",
            message=(
                "DeepSeek Harness SDK is available"
                if sdk_available
                else "DeepSeek Harness SDK is not installed"
            ),
            hint=(
                None
                if sdk_available
                else "Install the optional harness dependency before enabling Agent mode"
            ),
        ),
        _directory_check(
            "workspace",
            settings.workspace,
            writable=False,
            hint="Check harness.workspace in app.yaml",
        ),
        _directory_check(
            "dsh_home",
            settings.dsh_home,
            writable=True,
            hint="Check harness.dsh_home in app.yaml",
        ),
        _patches_check(settings.patches),
        _profile_check(settings.profile, settings.dsh_home),
    ]
    if settings.mode == "agent":
        checks.append(_patch_check("prompt_state_patch", settings.prompt_state_patch))

    errors = sum(check.status == "error" for check in checks)
    state: DiagnosticState
    if not settings.enabled:
        state = "disabled"
    elif errors:
        state = "degraded"
    else:
        state = "ready"
    return HarnessDiagnosticSnapshot(
        state=state,
        enabled=settings.enabled,
        mode=settings.mode,
        running=running,
        profile=settings.profile,
        provider=settings.provider,
        model=settings.model,
        sdk_available=sdk_available,
        sdk_version=dsh_sdk_version(),
        runtime_version=dsh_runtime_version(),
        checks=tuple(checks),
    )


def _directory_check(
    check_id: str,
    path: Path,
    *,
    writable: bool,
    hint: str,
) -> HarnessDiagnosticCheck:
    if not path.exists():
        return HarnessDiagnosticCheck(
            id=check_id,
            status="error",
            message=f"Configured {check_id} directory does not exist",
            hint=hint,
        )
    required_access = R_OK | (W_OK if writable else 0)
    if not path.is_dir() or not access(path, required_access):
        return HarnessDiagnosticCheck(
            id=check_id,
            status="error",
            message=f"Configured {check_id} directory is not accessible",
            hint=hint,
        )
    return HarnessDiagnosticCheck(
        id=check_id,
        status="ok",
        message=f"Configured {check_id} directory is accessible",
    )


def _patches_check(patches: tuple[Path, ...]) -> HarnessDiagnosticCheck:
    if not patches:
        return HarnessDiagnosticCheck(
            id="patches",
            status="warning",
            message="No harness profile patches are configured",
        )
    if any(not patch.is_file() or not access(patch, R_OK) for patch in patches):
        return HarnessDiagnosticCheck(
            id="patches",
            status="error",
            message="One or more configured harness patches are not readable",
            hint="Check harness.patches in app.yaml",
        )
    return HarnessDiagnosticCheck(
        id="patches",
        status="ok",
        message=f"All {len(patches)} configured harness patches are readable",
    )


def _profile_check(profile: str, dsh_home: Path) -> HarnessDiagnosticCheck:
    current = dsh_home / "profiles" / profile
    legacy = effective_profile_name(profile, dsh_home)
    if legacy != profile:
        return HarnessDiagnosticCheck(
            id="profile",
            status="warning",
            message=(
                f"Profile {profile} is missing; legacy profile {legacy} will be used"
            ),
            hint=(
                "Copy harness/profiles/cobble-sdk to $DSH_HOME/profiles/cobble-sdk "
                "(or run pnpm install there), then restart"
            ),
        )
    if current.is_dir():
        return HarnessDiagnosticCheck(
            id="profile",
            status="ok",
            message=f"Profile {profile} directory exists",
        )
    return HarnessDiagnosticCheck(
        id="profile",
        status="ok",
        message="Profile directory is not present under this DSH home yet",
    )


def _patch_check(check_id: str, patch: Path | None) -> HarnessDiagnosticCheck:
    if patch is None:
        return HarnessDiagnosticCheck(
            id=check_id,
            status="error",
            message="Agent mode requires a Prompt state patch",
            hint="Set harness.prompt_state_patch in app.yaml",
        )
    if not patch.is_file() or not access(patch, R_OK):
        return HarnessDiagnosticCheck(
            id=check_id,
            status="error",
            message="The configured Prompt state patch is not readable",
            hint="Check harness.prompt_state_patch in app.yaml",
        )
    return HarnessDiagnosticCheck(
        id=check_id,
        status="ok",
        message="The Prompt state patch is readable",
    )

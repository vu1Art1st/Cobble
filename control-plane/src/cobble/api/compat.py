"""Phase 3D compatibility policy: which legacy mutations need an idempotency key.

Phase 2 left a set of pre-workbench mutation routes in place. Some of them create
facts, so repeating one creates a second fact; some are state-machine controls
that are already idempotent by construction. Treating both the same way would
either leave the fact-creating ones unprotected or force callers to send keys for
transitions that cannot duplicate anything.

Every legacy route is therefore classified explicitly. The two lists below are the
whole policy: a route that is neither a workbench route nor listed here does not
require a key, and a route may not appear in both lists.
"""

import re
from dataclasses import dataclass
from datetime import date
from typing import Final

# The date the compatibility routes stop being served, and the release that
# removes them. A deprecation without a date is an indefinite grace period.
SUNSET_DATE: Final = date(2027, 6, 30)
SUNSET_RELEASE: Final = "post-Phase-4"

# Legacy routes that create a fact, so a repeat must not create a second one.
FACT_MUTATIONS: Final[tuple[tuple[str, str, str], ...]] = (
    ("POST", "/api/v1/cases", "/api/v1/workbench/projects"),
    ("POST", "/api/v1/cases/{case_id}/tasks", "/api/v1/workbench/tasks"),
    ("POST", "/api/v1/cases/{case_id}/artifacts/apk", "/api/v1/workbench/artifacts"),
    ("POST", "/api/v1/tasks/{task_id}/turns", "/api/v1/tasks/{task_id}/turns"),
    ("POST", "/api/v1/tasks/{task_id}/checkpoints", "/api/v1/tasks/{task_id}/checkpoints"),
    ("POST", "/api/v1/tasks/{task_id}/context/plan", "/api/v1/tasks/{task_id}/context/plan"),
    (
        "POST",
        "/api/v1/tasks/{task_id}/context/compact",
        "/api/v1/tasks/{task_id}/context/compact",
    ),
    ("POST", "/api/v1/tasks/{task_id}/orchestrate", "/api/v1/tasks/{task_id}/orchestrate"),
    (
        "POST",
        "/api/v1/tasks/{task_id}/intents/{intent_id}/resume",
        "/api/v1/tasks/{task_id}/intents/{intent_id}/resume",
    ),
    ("POST", "/api/v1/tasks/{task_id}/flag-evidence", "/api/v1/tasks/{task_id}/flag-evidence"),
    ("POST", "/api/v1/tasks/{task_id}/wrap-up", "/api/v1/workbench/reports"),
    ("POST", "/api/v1/tool-calls", "/api/v1/tool-calls"),
    (
        "POST",
        "/api/v1/approvals/{approval_id}/decision",
        "/api/v1/tool-calls/{tool_call_id}/review",
    ),
    ("POST", "/api/v1/audit/cases/{case_id}/exports", "/api/v1/workbench/audit-exports"),
    ("POST", "/api/v1/harness/turns", "/api/v1/tasks/{task_id}/turns"),
    ("POST", "/api/v1/harness/sessions/{session_id}/mirror", "/api/v1/sessions/{session_id}"),
    ("PATCH", "/api/v1/sessions/{session_id}", "/api/v1/sessions/{session_id}"),
    ("PUT", "/api/v1/settings/context-policy", "/api/v1/workbench/settings/context-policy"),
)

# Native (non-legacy) fact mutations added after the compatibility freeze. They
# are not legacy routes, so they have no successor and no removal date, but they
# do create facts and therefore always require an Idempotency-Key, in every
# deployment mode.
NATIVE_FACT_MUTATIONS: Final[tuple[str, ...]] = (
    "/api/v1/challenges/{challenge_id}/candidates",
    "/api/v1/challenges/{challenge_id}/candidates/{candidate_id}/ground",
    "/api/v1/challenges/{challenge_id}/candidates/{candidate_id}/reject",
    "/api/v1/challenges/{challenge_id}/submissions",
)

# Legacy controls that are idempotent by construction: replaying one converges on
# the same state instead of producing another fact. They are deliberately exempt,
# with the reason recorded so the exemption is a decision rather than an omission.
IDEMPOTENT_CONTROLS: Final[tuple[tuple[str, str, str], ...]] = (
    ("POST", "/api/v1/harness/start", "starting an already started runtime is a no-op"),
    ("POST", "/api/v1/harness/restart", "restart converges on one running runtime"),
    ("POST", "/api/v1/harness/cancel", "cancelling a cancelled runtime is a no-op"),
    (
        "POST",
        "/api/v1/harness/sessions/{session_id}/resume",
        "resuming an active session re-binds the same session",
    ),
    ("POST", "/api/v1/tasks/{task_id}/recover", "recovery converges on one task state"),
    ("POST", "/api/v1/tasks/{task_id}/pause", "a transition to a state the task is in"),
    ("POST", "/api/v1/tasks/{task_id}/resume", "a transition to a state the task is in"),
    ("POST", "/api/v1/tasks/{task_id}/cancel", "a transition to a state the task is in"),
    ("POST", "/api/v1/tasks/{task_id}/retry", "a transition to a state the task is in"),
    ("POST", "/api/v1/turns/{turn_id}/cancel", "a cancel request is idempotent by design"),
)

WORKBENCH_PREFIX: Final = "/api/v1/workbench/"


@dataclass(frozen=True, slots=True)
class IdempotencyDecision:
    """What the middleware must do with one request."""

    required: bool
    reason: str
    successor: str | None

    @property
    def deprecated(self) -> bool:
        """Report whether the route is a legacy route with a removal date."""

        return self.successor is not None


def _pattern(template: str) -> re.Pattern[str]:
    """Compile a route template into a matcher over concrete paths."""

    escaped = re.escape(template)
    # re.escape leaves the braces escaped, so replace the whole placeholder.
    return re.compile("^" + re.sub(r"\\\{[a-z_]+\\\}", "[^/]+", escaped) + "$")


_NATIVE: Final[tuple[re.Pattern[str], ...]] = tuple(
    _pattern(template) for template in NATIVE_FACT_MUTATIONS
)

_LEGACY: Final[tuple[tuple[str, re.Pattern[str], str, str | None], ...]] = tuple(
    (method, _pattern(template), "fact mutation", successor)
    for method, template, successor in FACT_MUTATIONS
) + tuple(
    (method, _pattern(template), f"idempotent control: {reason}", None)
    for method, template, reason in IDEMPOTENT_CONTROLS
)


def decide(method: str, path: str, *, require_for_legacy: bool) -> IdempotencyDecision:
    """Classify one request.

    `require_for_legacy` is the deployment's own policy (`server.require_idempotency_key`):
    production requires a key for legacy fact mutations, local development may
    relax it. Workbench routes always require one, because that surface was
    designed for it.
    """

    normalized = method.upper()
    if path.startswith(WORKBENCH_PREFIX) and normalized in {"POST", "PUT", "PATCH", "DELETE"}:
        return IdempotencyDecision(required=True, reason="workbench mutation", successor=None)
    if normalized in {"POST", "PUT", "PATCH", "DELETE"}:
        for pattern in _NATIVE:
            if pattern.match(path):
                return IdempotencyDecision(
                    required=True, reason="native fact mutation", successor=None
                )
    for candidate_method, pattern, reason, successor in _LEGACY:
        if candidate_method != normalized or not pattern.match(path):
            continue
        if successor is not None:
            return IdempotencyDecision(
                required=require_for_legacy,
                reason=reason,
                successor=successor,
            )
        return IdempotencyDecision(required=False, reason=reason, successor=None)
    return IdempotencyDecision(required=False, reason="not a mutation", successor=None)


def deprecation_headers(decision: IdempotencyDecision) -> dict[str, str]:
    """Return the compatibility headers for a deprecated legacy route."""

    if not decision.deprecated:
        return {}
    headers = {
        "Deprecation": "true",
        "Sunset": SUNSET_DATE.strftime("%a, %d %b %Y %H:%M:%S GMT"),
    }
    # A Link header must be a concrete target, so a templated successor is left
    # to the removal table instead of being emitted with placeholders in it.
    if decision.successor is not None and "{" not in decision.successor:
        headers["Link"] = f'<{decision.successor}>; rel="successor-version"'
    return headers

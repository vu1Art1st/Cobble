"""Project Cobble core's domain events into the Workbench BFF event stream.

Cobble core is the origin of the Project/Challenge facts, so the events that
reach `/api/v1/workbench/events` are core's, carrying core's `event_id`. The BFF
only assigns its own stream sequence and scope columns; it never re-authors the
event. Re-running the projection is idempotent because the append is keyed by
core's event id.
"""

from collections.abc import Mapping
from typing import cast

from cobble.core.client import CoreProjectChallengeClient, Environment
from cobble.errors import StorageError
from cobble.storage.json_values import JsonObject
from cobble.storage.workbench_core_events import CoreEventCursorRepository
from cobble.storage.workbench_events import WorkbenchEventRepository

# Only the fact families the published event contract names are projected; core
# also records audit events (projection rebuilds, attachment replacement) that
# the BFF does not surface yet.
_PROJECTED_TYPES = frozenset(
    {
        "project.created",
        "project.updated",
        "project.archived",
        "challenge.created",
        "challenge.updated",
        "challenge.archived",
    }
)
_CORE_SCOPE_TO_BFF_SCOPE = {"project": "project", "challenge": "project", "case": "case"}
_CORE_SCOPE_TO_SUBJECT = {"project": "project", "challenge": "challenge", "case": "case"}
_PAGE_SIZE = 500


class CoreEventProjector:
    """Copy new core domain events into the durable BFF event log."""

    def __init__(
        self,
        *,
        core: CoreProjectChallengeClient,
        events: WorkbenchEventRepository,
        cursors: CoreEventCursorRepository,
    ) -> None:
        self._core = core
        self._events = events
        self._cursors = cursors

    def project(self, environment: Environment) -> int:
        """Append every new core event for one environment; return how many.

        Core's sequence is global while this cursor is per environment, so the
        loop follows the returned high-water mark rather than the projected count.
        """

        appended = 0
        cursor = self._cursors.get(environment)
        while True:
            events, next_cursor = self._core.events(
                environment,
                after_seq=cursor,
                limit=_PAGE_SIZE,
            )
            for event in events:
                if self._append(event):
                    appended += 1
            if next_cursor <= cursor:
                break
            cursor = next_cursor
        self._cursors.advance(environment, cursor)
        return appended

    def _append(self, event: Mapping[str, object]) -> bool:
        event_type = _text(event, "type")
        scope_kind = _text(event, "scope_kind")
        bff_scope = _CORE_SCOPE_TO_BFF_SCOPE.get(scope_kind)
        subject_type = _CORE_SCOPE_TO_SUBJECT.get(scope_kind)
        scope_id = _text(event, "scope_id")
        project_id = _text(event, "project_id")
        if event_type not in _PROJECTED_TYPES or bff_scope is None or subject_type is None:
            return False
        if not scope_id or (bff_scope == "project" and not project_id):
            return False
        payload = event.get("payload")
        if not isinstance(payload, Mapping):
            raise StorageError("Cobble core returned a malformed event payload")
        self._events.append(
            event_id=_text(event, "event_id"),
            created_at=_text(event, "created_at") or None,
            scope_kind=bff_scope,
            project_id=project_id or None,
            challenge_id=scope_id if scope_kind == "challenge" else None,
            subject_type=subject_type,
            subject_id=scope_id,
            correlation_id="core",
            event_type=event_type,
            payload=cast("JsonObject", dict(payload)),
        )
        return True


def _text(event: Mapping[str, object], key: str) -> str:
    value = event.get(key)
    if not isinstance(value, str):
        raise StorageError(f"Cobble core event omitted {key!r}")
    return value

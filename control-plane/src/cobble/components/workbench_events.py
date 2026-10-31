"""Safe domain event publication for the Workbench BFF."""

from cobble.storage.json_values import JsonObject
from cobble.storage.workbench_events import WorkbenchEventRecord, WorkbenchEventRepository


class WorkbenchEventLog:
    """Publish only identifiers and bounded state, never credentials or raw output."""

    def __init__(self, repository: WorkbenchEventRepository) -> None:
        self._repository = repository

    def publish(
        self,
        *,
        event_type: str,
        subject_type: str,
        subject_id: str,
        data: JsonObject,
        scope_kind: str = "global",
        project_id: str | None = None,
        challenge_id: str | None = None,
        case_id: str | None = None,
        session_id: str | None = None,
        task_id: str | None = None,
        correlation_id: str = "workbench",
    ) -> WorkbenchEventRecord:
        """Append one event after the domain write has committed."""

        return self._repository.append(
            scope_kind=scope_kind,
            project_id=project_id,
            challenge_id=challenge_id,
            case_id=case_id,
            session_id=session_id,
            task_id=task_id,
            subject_type=subject_type,
            subject_id=subject_id,
            correlation_id=correlation_id,
            event_type=event_type,
            payload=data,
        )

    def current_epoch(self) -> str:
        """Return the durable event stream epoch."""

        return self._repository.current_epoch()

    def list_after(
        self,
        *,
        scope_kind: str,
        after_seq: int,
        limit: int = 500,
        project_id: str | None = None,
        challenge_id: str | None = None,
        case_id: str | None = None,
        session_id: str | None = None,
        task_id: str | None = None,
    ) -> tuple[WorkbenchEventRecord, ...]:
        """Read persisted events for one exact scope."""

        return self._repository.list_after(
            scope_kind=scope_kind,
            after_seq=after_seq,
            limit=limit,
            project_id=project_id,
            challenge_id=challenge_id,
            case_id=case_id,
            session_id=session_id,
            task_id=task_id,
        )

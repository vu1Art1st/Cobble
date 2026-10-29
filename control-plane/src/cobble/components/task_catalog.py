"""Task creation and timeline reads."""

from cobble.components.audit_log import AuditLog
from cobble.storage.events import TaskEventRecord, TaskEventRepository
from cobble.storage.tasks import TaskRecord, TaskRepository


class TaskCatalog:
    """Create tasks and read their persisted event timeline."""

    def __init__(
        self,
        tasks: TaskRepository,
        events: TaskEventRepository,
        audit: AuditLog | None = None,
    ) -> None:
        self._tasks = tasks
        self._events = events
        self._audit = audit

    def create(
        self,
        *,
        case_id: str,
        goal: str,
        actor: str = "local_api",
    ) -> TaskRecord:
        """Create a task without fabricating runtime events."""

        record = self._tasks.create(case_id=case_id, goal=goal)
        if self._audit is not None:
            self._audit.append(
                case_id=record.case_id,
                kind="task.created",
                actor=actor,
                payload={
                    "task_id": record.id,
                    "goal": record.goal,
                    "status": record.status,
                },
            )
        return record

    def get(self, task_id: str) -> TaskRecord:
        """Read a task."""

        return self._tasks.get(task_id)

    def timeline(
        self,
        *,
        task_id: str,
        after_seq: int = 0,
        limit: int = 200,
    ) -> tuple[TaskEventRecord, ...]:
        """Read ordered events for one task."""

        return self._events.list_after(task_id=task_id, after_seq=after_seq, limit=limit)

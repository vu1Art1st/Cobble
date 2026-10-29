"""Manual checkpoint and task recovery operations."""

from cobble.components.task_execution import TaskExecutionJournal
from cobble.storage.task_checkpoints import TaskCheckpointRecord
from cobble.storage.tasks import TaskRecord


class TaskRecoveryCoordinator:
    """Expose serialized operator checkpoint and recovery actions."""

    def __init__(self, journal: TaskExecutionJournal) -> None:
        self._journal = journal

    def checkpoint(self, task_id: str) -> TaskCheckpointRecord:
        """Create one manual checkpoint."""

        with self._journal.serialized():
            return self._journal.manual_checkpoint(task_id)

    def list_checkpoints(
        self,
        *,
        task_id: str,
        limit: int = 50,
    ) -> tuple[TaskCheckpointRecord, ...]:
        """List immutable checkpoints."""

        return self._journal.list_checkpoints(task_id=task_id, limit=limit)

    def recover(
        self,
        task_id: str,
    ) -> tuple[TaskRecord, TaskCheckpointRecord | None]:
        """Move a paused/interrupted task back to planning."""

        with self._journal.serialized():
            return self._journal.recover(task_id)

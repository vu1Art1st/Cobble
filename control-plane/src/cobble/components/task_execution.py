"""Task transitions, checkpoints, task events, and case audit."""

from collections.abc import Iterator
from contextlib import contextmanager
from threading import RLock

from cobble.agent.state import (
    TaskState,
    can_cancel,
    can_pause,
    can_resume,
    can_retry,
    ensure_transition,
)
from cobble.components.audit_log import AuditLog
from cobble.components.task_events import TaskEventLog
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.errors import InvalidRequestError
from cobble.storage.agent_sessions import AgentSessionRepository
from cobble.storage.context_records import ContextPlanRepository
from cobble.storage.json_values import JsonObject
from cobble.storage.task_checkpoints import (
    TaskCheckpointInput,
    TaskCheckpointRecord,
    TaskCheckpointRepository,
)
from cobble.storage.tasks import TaskInterruptionRecord, TaskRecord, TaskRepository


class TaskExecutionJournal:
    """Record legal task transitions and immutable recovery checkpoints."""

    def __init__(
        self,
        *,
        tasks: TaskRepository,
        checkpoints: TaskCheckpointRepository,
        plans: ContextPlanRepository,
        sessions: AgentSessionRepository,
        events: TaskEventLog,
        audit: AuditLog,
        workbench_events: WorkbenchEventLog | None = None,
    ) -> None:
        self._tasks = tasks
        self._checkpoints = checkpoints
        self._plans = plans
        self._sessions = sessions
        self._events = events
        self._audit = audit
        self._workbench_events = workbench_events
        self._lock = RLock()

    @contextmanager
    def serialized(self) -> Iterator[None]:
        """Serialize task mutation with prompt-bound execution."""

        with self._lock:
            yield

    def prepare_turn(self, task_id: str) -> TaskRecord:
        """Move a new task into planning or reject an unrecovered task."""

        task = self._tasks.get(task_id)
        if task.status == TaskState.created.value:
            return self.transition(task, TaskState.planning, reason="turn_requested")
        if task.status == TaskState.planning.value:
            return task
        if task.status in {TaskState.paused.value, TaskState.interrupted.value}:
            raise InvalidRequestError(
                code="task.recovery_required",
                message="Task must be recovered before another Agent turn",
            )
        raise InvalidRequestError(
            code="task.state_conflict",
            message="Task is not available for an Agent turn",
        )

    def task(self, task_id: str) -> TaskRecord:
        """Read one task through the execution journal."""

        return self._tasks.get(task_id)

    def prepare_wrap_up(self, task_id: str) -> TaskRecord:
        """Move a task into reporting for the explicit wrap-up turn."""

        task = self._tasks.get(task_id)
        if task.status == TaskState.reporting.value:
            return task
        if task.status not in {
            TaskState.created.value,
            TaskState.planning.value,
            TaskState.paused.value,
            TaskState.interrupted.value,
        }:
            raise InvalidRequestError(
                code="task.state_conflict",
                message="Task is not available for wrap-up",
            )
        if task.status == TaskState.created.value:
            task = self.transition(task, TaskState.planning, reason="wrap_up_requested")
        return self.transition(task, TaskState.reporting, reason="wrap_up")

    def transition(
        self,
        task: TaskRecord,
        target: TaskState,
        *,
        reason: str,
        actor: str = "agent_runtime",
    ) -> TaskRecord:
        """Persist one legal transition and its event/audit projection."""

        ensure_transition(task.status, target)
        updated = self._tasks.transition(
            task_id=task.id,
            from_state=task.status,
            to_state=target.value,
        )
        payload: JsonObject = {
            "task_id": task.id,
            "from_state": task.status,
            "to_state": target.value,
            "reason": reason,
        }
        self._events.append(
            task_id=task.id,
            kind="task.state_changed",
            actor=actor,
            payload=payload,
        )
        self._audit.append(
            case_id=task.case_id,
            kind="task.state_changed",
            actor=actor,
            payload=payload,
        )
        if task.status == TaskState.created.value and target is TaskState.planning:
            started: JsonObject = {
                "task_id": task.id,
                "status": TaskState.planning.value,
            }
            self._events.append(
                task_id=task.id,
                kind="task.started",
                actor=actor,
                payload=started,
            )
            self._audit.append(
                case_id=task.case_id,
                kind="task.started",
                actor=actor,
                payload=started,
            )
        if target is TaskState.done:
            completed: JsonObject = {"task_id": task.id, "status": TaskState.done.value}
            self._events.append(
                task_id=task.id,
                kind="task.completed",
                actor=actor,
                payload=completed,
            )
            self._audit.append(
                case_id=task.case_id,
                kind="task.completed",
                actor=actor,
                payload=completed,
            )
        return updated

    def pause(self, task_id: str, *, actor: str) -> TaskRecord:
        """Pause a running task. Pausing a paused task is a no-op."""

        with self.serialized():
            task = self._tasks.get(task_id)
            if task.status == TaskState.paused.value:
                return task
            if not can_pause(task.status):
                raise InvalidRequestError(
                    code="task.not_pausable",
                    message=f"Task in state {task.status} cannot be paused",
                )
            return self._control(task, TaskState.paused, "task.paused", "operator_pause", actor)

    def resume(self, task_id: str, *, actor: str) -> TaskRecord:
        """Resume a paused task into planning."""

        with self.serialized():
            task = self._tasks.get(task_id)
            if not can_resume(task.status):
                raise InvalidRequestError(
                    code="task.not_paused",
                    message="Task is not paused",
                )
            return self._control(task, TaskState.planning, "task.resumed", "operator_resume", actor)

    def cancel(self, task_id: str, *, actor: str) -> TaskRecord:
        """Cancel a task. Cancelling a cancelled task is a no-op."""

        with self.serialized():
            task = self._tasks.get(task_id)
            if task.status == TaskState.cancelled.value:
                return task
            if not can_cancel(task.status):
                raise InvalidRequestError(
                    code="task.not_cancellable",
                    message=f"Task in state {task.status} cannot be cancelled",
                )
            return self._control(
                task, TaskState.cancelled, "task.cancelled", "operator_cancel", actor
            )

    def retry(self, task_id: str, *, actor: str) -> TaskRecord:
        """Restart a failed, cancelled or interrupted task from planning."""

        with self.serialized():
            task = self._tasks.get(task_id)
            if not can_retry(task.status):
                raise InvalidRequestError(
                    code="task.not_retryable",
                    message=f"Task in state {task.status} cannot be retried",
                )
            return self._control(
                task, TaskState.planning, "task.retry_requested", "operator_retry", actor
            )

    def _control(
        self,
        task: TaskRecord,
        target: TaskState,
        event_kind: str,
        reason: str,
        actor: str,
    ) -> TaskRecord:
        """Apply one operator control action and record its own event."""

        updated = self.transition(task, target, reason=reason, actor=actor)
        payload: JsonObject = {
            "task_id": task.id,
            "from_state": task.status,
            "to_state": target.value,
            "reason": reason,
        }
        self._events.append(
            task_id=task.id,
            kind=event_kind,
            actor=actor,
            payload=payload,
        )
        self._audit.append(
            case_id=task.case_id,
            kind=event_kind,
            actor=actor,
            payload=payload,
        )
        if self._workbench_events is not None:
            # A workbench client watching the live stream learns about the control
            # without polling the task's own event list.
            self._workbench_events.publish(
                event_type=event_kind,
                subject_type="task",
                subject_id=task.id,
                scope_kind="case",
                case_id=task.case_id,
                task_id=task.id,
                correlation_id=task.id,
                data={**payload, "actor": actor},
            )
        return updated

    def checkpoint(
        self,
        *,
        task: TaskRecord,
        reason: str,
        context_plan_id: str | None = None,
        agent_session_id: str | None = None,
        payload: JsonObject | None = None,
        actor: str = "agent_runtime",
    ) -> TaskCheckpointRecord:
        """Append a checkpoint for the task's current state."""

        checkpoint_payload = dict(payload or {})
        checkpoint_payload.update(
            {
                "task_id": task.id,
                "task_state": task.status,
                "reason": reason,
            }
        )
        checkpoint = self._checkpoints.append(
            TaskCheckpointInput(
                case_id=task.case_id,
                task_id=task.id,
                reason=reason,
                task_state=task.status,
                last_event_seq=self._events.latest_seq(task.id),
                agent_session_id=agent_session_id,
                context_plan_id=context_plan_id,
                payload=checkpoint_payload,
            )
        )
        event_payload: JsonObject = {
            "checkpoint_id": checkpoint.id,
            "generation": checkpoint.generation,
            "reason": checkpoint.reason,
            "task_state": checkpoint.task_state,
            "payload_sha256": checkpoint.payload_sha256,
        }
        self._events.append(
            task_id=task.id,
            kind="checkpoint.created",
            actor=actor,
            payload=event_payload,
        )
        self._audit.append(
            case_id=task.case_id,
            kind="checkpoint.created",
            actor=actor,
            payload=event_payload,
        )
        return checkpoint

    def manual_checkpoint(self, task_id: str) -> TaskCheckpointRecord:
        """Append a manual checkpoint using the latest stable references."""

        task = self._tasks.get(task_id)
        if task.status == TaskState.done.value:
            raise InvalidRequestError(
                code="task.state_conflict",
                message="Completed task cannot create another checkpoint",
            )
        plan = self._plans.latest_for_task(case_id=task.case_id, task_id=task.id)
        session = self._sessions.latest_for_task(case_id=task.case_id, task_id=task.id)
        payload: JsonObject = {
            "summary": "Manual checkpoint requested by the local operator",
        }
        if plan is not None:
            payload["plan_sha256"] = plan.plan_sha256
            payload["stable_prefix_sha256"] = plan.stable_prefix_sha256
        return self.checkpoint(
            task=task,
            reason="manual",
            context_plan_id=None if plan is None else plan.id,
            agent_session_id=None if session is None else session.id,
            payload=payload,
            actor="local_operator",
        )

    def recover(self, task_id: str) -> tuple[TaskRecord, TaskCheckpointRecord | None]:
        """Move a paused/interrupted task back to planning without running it."""

        task = self._tasks.get(task_id)
        if task.status not in {TaskState.paused.value, TaskState.interrupted.value}:
            raise InvalidRequestError(
                code="task.state_conflict",
                message="Only paused or interrupted tasks can be recovered",
            )
        recovered = self.transition(task, TaskState.planning, reason="operator_recovery")
        latest = self._checkpoints.latest(case_id=task.case_id, task_id=task.id)
        return recovered, latest

    def list_checkpoints(
        self,
        *,
        task_id: str,
        limit: int = 50,
    ) -> tuple[TaskCheckpointRecord, ...]:
        """List checkpoints for one task."""

        task = self._tasks.get(task_id)
        return self._checkpoints.list_for_task(
            case_id=task.case_id,
            task_id=task.id,
            limit=limit,
        )

    def record_event(
        self,
        *,
        task: TaskRecord,
        kind: str,
        payload: JsonObject,
        actor: str = "agent_runtime",
    ) -> None:
        """Append the same safe event to task timeline and case audit."""

        self._events.append(
            task_id=task.id,
            kind=kind,
            actor=actor,
            payload=payload,
        )
        self._audit.append(
            case_id=task.case_id,
            kind=kind,
            actor=actor,
            payload=payload,
        )

    def interrupt_process_restart_tasks(self) -> tuple[TaskInterruptionRecord, ...]:
        """Persist startup recovery for tasks abandoned by the prior process."""

        with self.serialized():
            interrupted = self._tasks.interrupt_active_tasks()
            for item in interrupted:
                task = self._tasks.get(item.task_id)
                payload: JsonObject = {
                    "task_id": task.id,
                    "from_state": item.previous_state,
                    "to_state": TaskState.interrupted.value,
                    "reason": "process_restart",
                }
                self._events.append(
                    task_id=task.id,
                    kind="task.interrupted",
                    actor="startup_recovery",
                    payload=payload,
                )
                self._audit.append(
                    case_id=task.case_id,
                    kind="task.interrupted",
                    actor="startup_recovery",
                    payload=payload,
                )
        return interrupted

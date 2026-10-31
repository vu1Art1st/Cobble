"""Explicit task state transitions for recoverable Agent execution."""

from enum import StrEnum

from cobble.errors import InvalidRequestError


class TaskState(StrEnum):
    """Persisted task lifecycle states."""

    created = "created"
    planning = "planning"
    dispatching = "dispatching"
    executing = "executing"
    checkpointing = "checkpointing"
    reporting = "reporting"
    done = "done"
    paused = "paused"
    failed = "failed"
    cancelled = "cancelled"
    interrupted = "interrupted"


_ALLOWED_TRANSITIONS: dict[TaskState, frozenset[TaskState]] = {
    TaskState.created: frozenset({TaskState.planning}),
    TaskState.planning: frozenset(
        {
            TaskState.dispatching,
            TaskState.reporting,
            TaskState.paused,
            TaskState.failed,
            TaskState.interrupted,
        }
    ),
    TaskState.dispatching: frozenset(
        {TaskState.executing, TaskState.failed, TaskState.interrupted}
    ),
    TaskState.executing: frozenset(
        {
            TaskState.checkpointing,
            TaskState.paused,
            TaskState.failed,
            TaskState.interrupted,
        }
    ),
    TaskState.checkpointing: frozenset(
        {
            TaskState.planning,
            TaskState.done,
            TaskState.failed,
            TaskState.interrupted,
        }
    ),
    TaskState.reporting: frozenset(
        {TaskState.checkpointing, TaskState.failed, TaskState.interrupted}
    ),
    TaskState.paused: frozenset({TaskState.planning, TaskState.reporting, TaskState.failed}),
    TaskState.interrupted: frozenset({TaskState.planning, TaskState.reporting, TaskState.failed}),
    TaskState.done: frozenset(),
    TaskState.failed: frozenset(),
    TaskState.cancelled: frozenset(),
}


def ensure_transition(current: str, target: TaskState) -> None:
    """Reject an invalid task transition before persistence."""

    try:
        current_state = TaskState(current)
    except ValueError as exc:
        raise InvalidRequestError(
            code="task.state_invalid",
            message="Task state is not recognized",
        ) from exc
    if target not in _ALLOWED_TRANSITIONS[current_state]:
        raise InvalidRequestError(
            code="task.state_conflict",
            message=f"Task cannot transition from {current_state.value} to {target.value}",
        )

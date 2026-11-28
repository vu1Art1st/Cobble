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
    TaskState.created: frozenset({TaskState.planning, TaskState.cancelled}),
    TaskState.planning: frozenset(
        {
            TaskState.dispatching,
            TaskState.reporting,
            TaskState.paused,
            TaskState.failed,
            TaskState.interrupted,
            TaskState.cancelled,
        }
    ),
    TaskState.dispatching: frozenset(
        {TaskState.executing, TaskState.failed, TaskState.interrupted, TaskState.cancelled}
    ),
    TaskState.executing: frozenset(
        {
            TaskState.checkpointing,
            TaskState.paused,
            TaskState.failed,
            TaskState.interrupted,
            TaskState.cancelled,
        }
    ),
    TaskState.checkpointing: frozenset(
        {
            TaskState.planning,
            TaskState.done,
            TaskState.failed,
            TaskState.interrupted,
            TaskState.cancelled,
        }
    ),
    TaskState.reporting: frozenset(
        {
            TaskState.checkpointing,
            TaskState.failed,
            TaskState.interrupted,
            TaskState.cancelled,
        }
    ),
    TaskState.paused: frozenset(
        {TaskState.planning, TaskState.reporting, TaskState.failed, TaskState.cancelled}
    ),
    TaskState.interrupted: frozenset(
        {TaskState.planning, TaskState.reporting, TaskState.failed, TaskState.cancelled}
    ),
    TaskState.done: frozenset(),
    # Retry is an explicit, recorded decision: a terminal failure or a cancelled
    # attempt may re-enter planning, which is the only way forward from here.
    TaskState.failed: frozenset({TaskState.planning}),
    TaskState.cancelled: frozenset({TaskState.planning}),
}

TERMINAL_STATES = frozenset({TaskState.done, TaskState.failed, TaskState.cancelled})

RETRYABLE_STATES = frozenset({TaskState.failed, TaskState.cancelled, TaskState.interrupted})


def can_transition(current: str, target: TaskState) -> bool:
    """Report whether a transition is allowed, without raising."""

    try:
        current_state = TaskState(current)
    except ValueError:
        return False
    return target in _ALLOWED_TRANSITIONS[current_state]


def can_pause(current: str) -> bool:
    """Report whether an operator may pause the task."""

    return can_transition(current, TaskState.paused)


def can_resume(current: str) -> bool:
    """Report whether an operator may resume the task."""

    return current == TaskState.paused.value


def can_cancel(current: str) -> bool:
    """Report whether an operator may cancel the task."""

    return can_transition(current, TaskState.cancelled)


def can_retry(current: str) -> bool:
    """Report whether an operator may retry the task."""

    return current in {state.value for state in RETRYABLE_STATES}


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

import pytest

from cobble.agent.state import TaskState, ensure_transition
from cobble.errors import InvalidRequestError


def test_task_state_machine_accepts_agent_cycle_and_recovery() -> None:
    transitions = (
        ("created", TaskState.planning),
        ("planning", TaskState.dispatching),
        ("dispatching", TaskState.executing),
        ("executing", TaskState.checkpointing),
        ("checkpointing", TaskState.planning),
        ("planning", TaskState.paused),
        ("paused", TaskState.planning),
        ("planning", TaskState.reporting),
        ("reporting", TaskState.checkpointing),
        ("checkpointing", TaskState.done),
    )

    for current, target in transitions:
        ensure_transition(current, target)


def test_task_state_machine_rejects_done_and_unknown_states() -> None:
    with pytest.raises(InvalidRequestError) as completed:
        ensure_transition("done", TaskState.planning)
    with pytest.raises(InvalidRequestError) as unknown:
        ensure_transition("not-a-state", TaskState.planning)

    assert completed.value.code == "task.state_conflict"
    assert unknown.value.code == "task.state_invalid"

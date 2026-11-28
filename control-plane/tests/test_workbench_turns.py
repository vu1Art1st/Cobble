"""Turn history storage: bounds, ordering, and settled turns staying settled."""

from __future__ import annotations

from pathlib import Path

import pytest

from cobble.errors import ResourceNotFoundError
from cobble.settings import SettingsStore
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.migrations import MigrationRunner
from cobble.storage.tasks import TaskRepository
from cobble.storage.values import utc_now_text
from cobble.storage.workbench_turns import (
    MAX_MESSAGE_CHARS,
    WorkbenchTurnRepository,
)

_MIGRATIONS_PATH = Path(__file__).resolve().parents[1] / "migrations"


def _open_repository(
    settings_store: SettingsStore,
) -> tuple[WorkbenchTurnRepository, SqliteDatabase]:
    database = SqliteDatabase.from_settings(settings_store.get_storage())
    MigrationRunner(database, _MIGRATIONS_PATH).apply_pending()
    return WorkbenchTurnRepository(database), database


@pytest.fixture
def turn_scope(settings_store: SettingsStore):
    """Create a case, task and session to hang turns on."""

    turns, database = _open_repository(settings_store)
    case = CaseRepository(database).create(
        name="Turn history",
        scope="Local CTF sample",
        environment="production",
    )
    task = TaskRepository(database).create(case_id=case.id, goal="Record turns")
    # Insert the session binding directly: this test is about turn storage, and
    # creating one through the repository would drag in the context planner.
    session_id = "session-turn-history"
    now = utc_now_text()
    with database.connect() as connection:
        connection.execute(
            """
            INSERT INTO agent_sessions (
                id, case_id, task_id, schema_version, role, status,
                last_context_plan_id, created_at, updated_at, last_run_at
            )
            VALUES (?, ?, ?, '1.0', 'planner', 'completed', NULL, ?, ?, NULL)
            """,
            (session_id, case.id, task.id, now, now),
        )
    return turns, case.id, task.id, session_id


def _open(turns: WorkbenchTurnRepository, case_id: str, task_id: str, session_id: str, text: str):
    return turns.open(
        case_id=case_id,
        task_id=task_id,
        session_id=session_id,
        role="planner",
        input_summary=text,
    )


def test_turn_numbers_increment_per_session_and_ordering_is_stable(turn_scope) -> None:
    turns, case_id, task_id, session_id = turn_scope

    first = _open(turns, case_id, task_id, session_id, "First request")
    second = _open(turns, case_id, task_id, session_id, "Second request")

    assert (first.turn_no, second.turn_no) == (1, 2)
    assert first.status == "running"
    assert first.finished_at is None
    # Newest first for the task, chronological inside the session.
    assert [item.turn_no for item in turns.list_for_task(task_id=task_id)] == [2, 1]
    assert [item.turn_no for item in turns.list_for_session(session_id=session_id)] == [1, 2]
    assert turns.list_for_session(session_id=session_id, limit=1)[0].turn_no == 1


def test_settling_a_turn_is_one_way(turn_scope) -> None:
    """A settled turn keeps its first terminal state and reason."""

    turns, case_id, task_id, session_id = turn_scope
    turn = _open(turns, case_id, task_id, session_id, "Settle me")

    completed = turns.finish(
        turn_id=turn.id,
        status="completed",
        finish_reason="stop",
        usage={"total_tokens": 15},
        llm_call_id="call_1",
    )
    repeated = turns.finish(turn_id=turn.id, status="failed", error={"code": "late"})

    assert completed.status == "completed"
    assert completed.finish_reason == "stop"
    assert completed.usage["total_tokens"] == 15
    assert repeated.status == "completed"
    assert repeated.finish_reason == "stop"
    assert repeated.error == {}


def test_message_bounds_and_ordering(turn_scope) -> None:
    turns, case_id, task_id, session_id = turn_scope
    turn = _open(turns, case_id, task_id, session_id, "Bounded")

    turns.append_message(turn_id=turn.id, role="user", content="short")
    long_message = turns.append_message(
        turn_id=turn.id,
        role="assistant",
        content="x" * (MAX_MESSAGE_CHARS + 500),
    )
    messages = turns.list_messages(turn_id=turn.id)

    assert [item.role for item in messages] == ["user", "assistant"]
    assert [item.seq for item in messages] == [0, 1]
    assert messages[0].truncated is False
    assert long_message.truncated is True
    assert len(messages[1].content) == MAX_MESSAGE_CHARS
    assert len(turns.list_messages(turn_id=turn.id, limit=1)) == 1


def test_unknown_turns_and_messages_are_typed_errors(turn_scope) -> None:
    turns, _case_id, task_id, session_id = turn_scope

    with pytest.raises(ResourceNotFoundError) as get_error:
        turns.get("turn_missing")
    with pytest.raises(ResourceNotFoundError):
        turns.list_messages(turn_id="turn_missing")
    with pytest.raises(ResourceNotFoundError):
        turns.append_message(turn_id="turn_missing", role="user", content="hi")
    with pytest.raises(ResourceNotFoundError) as finish_error:
        turns.finish(turn_id="turn_missing", status="completed")

    assert get_error.value.code == "turn.not_found"
    assert finish_error.value.code == "turn.not_found"
    assert turns.list_for_task(task_id=task_id) == ()
    assert turns.list_for_session(session_id=session_id) == ()

import json
import sqlite3
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from threading import Lock
from types import SimpleNamespace

import pytest
from deepseek_harness.errors import HarnessError
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.components.harness_control import HarnessControl
from cobble.errors import DshRuntimeError
from cobble.harness.dsh_runtime import DshRuntimeAdapter, DshRuntimeConfig
from cobble.prompts.registry import PromptRole
from cobble.settings import MODEL_ONLY_PATCH, HarnessSettings, SettingsStore
from cobble.storage.database import SqliteDatabase
from cobble.tools.contracts import ToolExecutionOutput


class AgentFakeHarness:
    def __init__(
        self,
        *,
        fail_start: bool = False,
        fail_run: bool = False,
        run_delay_seconds: float = 0,
        responses: tuple[str, ...] = (),
        events: list[dict[str, object]] | None = None,
        finish_reason: str = "stop",
    ) -> None:
        self.fail_start = fail_start
        self.fail_run = fail_run
        self.run_delay_seconds = run_delay_seconds
        self.responses = list(responses)
        self.events = events
        self.finish_reason = finish_reason
        self.run_count = 0
        self.resumed: list[str] = []
        self._lock = Lock()
        self._active_runs = 0
        self.max_active_runs = 0
        # The real adapter cancels by closing the runtime, which tears down an
        # in-flight turn. `close()` must therefore actually stop a running run.
        self._closed = False

    def start(self) -> None:
        if self.fail_start:
            raise HarnessError("fake start failed")

    def close(self) -> None:
        self._closed = True

    def run(
        self,
        input: str | list[dict[str, object]],
        *,
        session_id: str | None = None,
        on_notification: object = None,
    ) -> object:
        del input, on_notification
        with self._lock:
            self.run_count += 1
            self._active_runs += 1
            self.max_active_runs = max(self.max_active_runs, self._active_runs)
        try:
            deadline = time.monotonic() + self.run_delay_seconds
            while time.monotonic() < deadline:
                if self._closed:
                    raise HarnessError("runtime closed during the turn")
                time.sleep(min(0.02, max(0.0, deadline - time.monotonic())))
            if self._closed:
                raise HarnessError("runtime closed during the turn")
            if self.fail_run:
                raise HarnessError("fake turn failed")
            response = self.responses.pop(0) if self.responses else "COBBLE_AGENT_TURN_OK"
            return SimpleNamespace(
                session_id=session_id or "session-generated",
                final_response=response,
                finish_reason=self.finish_reason,
                events=self.events
                if self.events is not None
                else [
                    {
                        "type": "assistant/message",
                        "seq": 0,
                        "data": {
                            "message": {"role": "assistant", "content": []},
                            "usage": {
                                "inputTokens": 10,
                                "outputTokens": 5,
                                "totalTokens": 15,
                                "cacheReadTokens": 2,
                                "cacheWriteTokens": 1,
                                "reasoningTokens": 0,
                            },
                        },
                    },
                    {"type": "turn/end", "seq": 1},
                ],
                notifications=[SimpleNamespace(method="session.status")],
            )
        finally:
            with self._lock:
                self._active_runs -= 1

    def resume_session(self, session_id: str) -> object:
        # Resuming is what makes a cancelled runtime usable again.
        self._closed = False
        self.resumed.append(session_id)
        return SimpleNamespace(session_id=session_id)


class FailingMirror:
    def mirror_if_present(self, session_id: str) -> object:
        del session_id
        raise DshRuntimeError(
            "fake mirror failed",
            code="model.session_mirror_read_failed",
            retryable=False,
        )


class InstallHandler:
    def execute(
        self,
        *,
        request: object,
        definition: object,
        arguments: object,
        run_id: str,
    ) -> ToolExecutionOutput:
        del request, definition, arguments, run_id
        return ToolExecutionOutput(
            summary="Test install completed",
            facts={"installed": True},
            raw_output=b'{"installed":true}',
            raw_mime_type="application/json",
            preview=("installed: true",),
        )


def _control(
    work_tmp_path: Path,
    fake: AgentFakeHarness,
    *,
    mode: str = "agent",
) -> HarnessControl:
    dsh_home = work_tmp_path / "agent-dsh-home"
    workspace = work_tmp_path / "agent-workspace"
    dsh_home.mkdir(exist_ok=True)
    workspace.mkdir(exist_ok=True)
    patch = work_tmp_path / "agent-fake.yml"
    patch.write_text("[]\n", encoding="utf-8")
    state_patch = work_tmp_path / "agent-prompt-state.yml"
    state_patch.write_text("[]\n", encoding="utf-8")
    settings = HarnessSettings(
        enabled=True,
        mode=mode,
        profile="cobble-sdk",
        patches=(patch,),
        prompt_state_patch=state_patch,
        dsh_home=dsh_home,
        workspace=workspace,
        provider="cobble-mock",
        model="cobble-mock",
        reasoning_effort=None,
        max_tokens=4096,
        initialize_timeout_seconds=30,
        request_timeout_seconds=60,
        shutdown_timeout_seconds=5,
    )
    adapter = DshRuntimeAdapter(
        DshRuntimeConfig(
            profile=settings.profile,
            patches=settings.effective_patches,
            dsh_home=settings.dsh_home,
            workspace=settings.workspace,
            provider=settings.provider,
            model=settings.model,
            reasoning_effort=settings.reasoning_effort,
            max_tokens=settings.max_tokens,
            initialize_timeout_seconds=settings.initialize_timeout_seconds,
            request_timeout_seconds=settings.request_timeout_seconds,
            shutdown_timeout_seconds=settings.shutdown_timeout_seconds,
        ),
        harness_factory=lambda _: fake,
    )
    return HarnessControl(settings=settings, adapter=adapter)


def _create_task(client: TestClient, name: str) -> tuple[str, str]:
    case = client.post(
        "/api/v1/cases",
        json={"name": name, "scope": "Local CTF only"},
    ).json()
    task = client.post(
        f"/api/v1/cases/{case['id']}/tasks",
        json={"goal": "Analyze the local sample"},
    ).json()
    return str(case["id"]), str(task["id"])


def test_agent_mode_includes_mandatory_model_only_policy(
    settings_store: SettingsStore,
) -> None:
    settings = settings_store.get_harness().model_copy(update={"mode": "agent"})

    assert MODEL_ONLY_PATCH in settings.effective_patches
    policy = MODEL_ONLY_PATCH.read_text(encoding="utf-8")
    for tool_id in (
        "tool-bash",
        "tool-pwsh",
        "tool-fs",
        "tool-fs-search",
        "tool-web",
        "web-fetch-http",
    ):
        assert f"- id: {tool_id}\n  disabled: true" in policy


def test_agent_turn_binds_and_reuses_immutable_session(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness()
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        case_id, task_id = _create_task(client, "Agent binding")
        first = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Plan the first read-only step"},
        )
        cancelled = client.post("/api/v1/harness/cancel")
        second = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={
                "role": "planner",
                "user_request": "Inspect the verifier",
                "session_id": first.json()["session_id"],
            },
        )
        manual = client.post(f"/api/v1/tasks/{task_id}/checkpoints")
        checkpoints = client.get(f"/api/v1/tasks/{task_id}/checkpoints").json()["checkpoints"]
        other_case_id, other_task_id = _create_task(client, "Other case")
        mismatch = client.post(
            f"/api/v1/tasks/{other_task_id}/turns",
            json={
                "role": "planner",
                "user_request": "Cross-case attempt",
                "session_id": first.json()["session_id"],
            },
        )
        timeline = client.get(f"/api/v1/tasks/{task_id}/timeline").json()["events"]
        task_turns = client.get(f"/api/v1/tasks/{task_id}/turns").json()["turns"]
        session_turns = client.get(f"/api/v1/sessions/{first.json()['session_id']}/turns").json()[
            "turns"
        ]
        first_turn = client.get(f"/api/v1/turns/{first.json()['turn_id']}").json()
        first_messages = client.get(f"/api/v1/turns/{first.json()['turn_id']}/messages").json()
        missing_turn = client.get("/api/v1/turns/turn_missing")
        unknown_task_turns = client.get("/api/v1/tasks/task_missing/turns")
        detail = client.get(f"/api/v1/sessions/{first.json()['session_id']}").json()
        renamed = client.patch(
            f"/api/v1/sessions/{first.json()['session_id']}",
            json={"title": "Verifier inspection"},
        )
        missing_session = client.get("/api/v1/sessions/session_missing")
        after_rename = client.get(f"/api/v1/audit/cases/{case_id}/verify").json()
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            rename_audits = connection.execute(
                "SELECT kind FROM audit_events WHERE kind = 'session.renamed'"
            ).fetchall()
            rename_events = connection.execute(
                "SELECT event_type, payload_json FROM workbench_events"
                " WHERE event_type = 'session.renamed'"
            ).fetchall()
        verification = client.get(f"/api/v1/audit/cases/{case_id}/verify").json()
        usage = client.get("/api/v1/usage/summary", params={"case_id": case_id}).json()
        call = client.get(f"/api/v1/llm/calls/{first.json()['llm_call_id']}").json()
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            session_row = connection.execute(
                "SELECT status, case_id, task_id, role, last_context_plan_id "
                "FROM agent_sessions WHERE id = ?",
                (first.json()["session_id"],),
            ).fetchone()
        with pytest.raises(sqlite3.IntegrityError), database.connect() as connection:
            connection.execute(
                "UPDATE task_checkpoints SET reason = 'manual' WHERE task_id = ?",
                (task_id,),
            )

    assert first.status_code == 200
    assert cancelled.status_code == 200
    assert cancelled.json()["running"] is False
    assert second.status_code == 200
    assert first.json()["session_status"] == "completed"
    assert first.json()["task_status"] == "planning"
    assert first.json()["checkpoint_generation"] == 1
    assert second.json()["session_id"] == first.json()["session_id"]
    assert second.json()["context_plan_id"] != first.json()["context_plan_id"]
    assert second.json()["checkpoint_generation"] == 2
    assert manual.status_code == 201
    assert manual.json()["generation"] == 3
    assert [item["reason"] for item in checkpoints] == ["manual", "turn", "turn"]
    assert fake.resumed == [first.json()["session_id"]]
    assert mismatch.status_code == 400
    assert mismatch.json()["error"]["code"] == "agent.session_binding_mismatch"
    assert session_row is not None
    assert session_row["status"] == "completed"
    assert session_row["case_id"] == case_id
    assert session_row["task_id"] == task_id
    assert session_row["role"] == "planner"
    assert session_row["last_context_plan_id"] == second.json()["context_plan_id"]
    assert [event["kind"] for event in timeline].count("llm.call.started") == 2
    assert [event["kind"] for event in timeline].count("llm.call.finished") == 2
    assert [event["kind"] for event in timeline].count("checkpoint.created") == 3
    assert verification["ok"] is True
    assert usage["call_count"] == 2
    assert usage["attempt_count"] == 2
    assert usage["input_tokens"] == 20
    assert usage["output_tokens"] == 10
    assert usage["total_tokens"] == 30
    assert usage["incomplete_usage_calls"] == 0
    assert call["usage_source"] == "provider"
    assert call["cache_read_tokens"] == 2
    assert other_case_id != case_id
    # Turn history is real: one record per executed turn, newest first.
    assert [item["turn_no"] for item in task_turns] == [2, 1]
    assert [item["role"] for item in task_turns] == ["planner", "planner"]
    assert all(item["status"] == "completed" for item in task_turns)
    assert [item["turn_no"] for item in session_turns] == [1, 2]
    assert task_turns[1]["input_summary"] == "Plan the first read-only step"
    assert task_turns[0]["input_summary"] == "Inspect the verifier"
    assert first_turn["finish_reason"] == "stop"
    assert first_turn["llm_call_id"] == first.json()["llm_call_id"]
    assert first_turn["usage"]["total_tokens"] == 15
    assert first_turn["finished_at"] is not None
    assert first_messages["turn_id"] == first.json()["turn_id"]
    assert [item["role"] for item in first_messages["messages"]] == ["user", "assistant"]
    assert first_messages["messages"][0]["content"] == "Plan the first read-only step"
    assert first_messages["messages"][1]["content"] == "COBBLE_AGENT_TURN_OK"
    assert missing_turn.status_code == 404
    assert missing_turn.json()["error"]["code"] == "turn.not_found"
    assert unknown_task_turns.status_code == 404
    assert unknown_task_turns.json()["error"]["code"] == "task.not_found"
    # Session detail composes the runtime's own facts, it does not add any.
    assert detail["id"] == first.json()["session_id"]
    assert detail["case_id"] == case_id
    assert detail["task_id"] == task_id
    assert detail["role"] == "planner"
    assert detail["status"] == "completed"
    assert detail["turn_count"] == 2
    assert detail["last_turn_id"] == task_turns[0]["id"]
    assert detail["last_turn_status"] == "completed"
    assert detail["last_finish_reason"] == "stop"
    assert detail["error"] == {}
    assert detail["usage"]["call_count"] == 2
    assert detail["usage"]["total_tokens"] == 30
    assert detail["usage"]["model_profile_id"] is not None
    assert detail["project_id"]
    assert detail["challenge_id"]
    assert detail["title"] is None
    # An operator names a Session; the runtime still owns its status.
    assert renamed.status_code == 200, renamed.text
    assert renamed.json()["title"] == "Verifier inspection"
    assert renamed.json()["status"] == detail["status"]
    assert renamed.json()["turn_count"] == detail["turn_count"]
    assert missing_session.status_code == 404
    assert missing_session.json()["error"]["code"] == "agent.session_not_found"
    # The rename is announced on the workbench stream and in the case audit chain.
    assert after_rename["ok"] is True
    assert len(rename_audits) == 1
    assert len(rename_events) == 1
    assert json.loads(rename_events[0]["payload_json"])["title"] == "Verifier inspection"


def test_agent_turn_requires_agent_mode(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness()
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake, mode="diagnostic"),
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Diagnostic mode")
        response = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Do not run"},
        )

    assert response.status_code == 400
    assert response.json()["error"]["code"] == "harness.mode_agent_required"
    assert fake.run_count == 0


def test_agent_wrap_up_completes_task_with_reporter_session(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness()
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        case_id, task_id = _create_task(client, "Wrap-up agent")
        planner_turn = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Plan the local analysis"},
        )
        wrapped = client.post(
            f"/api/v1/tasks/{task_id}/wrap-up",
            json={"user_request": "Write the final verified report"},
        )
        task = client.get(f"/api/v1/tasks/{task_id}").json()
        checkpoints = client.get(f"/api/v1/tasks/{task_id}/checkpoints").json()["checkpoints"]
        verification = client.get(f"/api/v1/audit/cases/{case_id}/verify").json()

    assert planner_turn.status_code == 200
    assert wrapped.status_code == 200
    assert wrapped.json()["role"] == "reporter"
    assert wrapped.json()["task_status"] == "done"
    assert wrapped.json()["session_id"] != planner_turn.json()["session_id"]
    assert wrapped.json()["checkpoint_generation"] == 2
    assert task["status"] == "done"
    assert [item["reason"] for item in checkpoints] == ["wrap_up", "turn"]
    assert verification["ok"] is True


def test_blocked_agent_turn_does_not_create_session(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness()
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Blocked agent")
        response = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "阻" * 27_000},
        )
        task_after = client.get(f"/api/v1/tasks/{task_id}").json()
        checkpoint = client.get(f"/api/v1/tasks/{task_id}/checkpoints").json()["checkpoints"][0]
        recovered = client.post(f"/api/v1/tasks/{task_id}/recover")
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            count = connection.execute(
                "SELECT COUNT(*) AS count FROM agent_sessions WHERE task_id = ?",
                (task_id,),
            ).fetchone()

    assert response.status_code == 413
    assert response.json()["error"]["code"] == "context.plan_blocked"
    assert task_after["status"] == "paused"
    assert checkpoint["reason"] == "context_blocked"
    assert recovered.status_code == 200
    assert recovered.json()["status"] == "planning"
    assert recovered.json()["latest_checkpoint"]["id"] == checkpoint["id"]
    assert fake.run_count == 0
    assert count is not None and count["count"] == 0


def test_startup_marks_active_task_interrupted(
    settings_store: SettingsStore,
) -> None:
    first_app = create_app(settings_store)
    with TestClient(first_app) as client:
        case_id, task_id = _create_task(client, "Restart recovery")
        database: SqliteDatabase = first_app.state.database
        with database.connect() as connection:
            connection.execute(
                "UPDATE tasks SET status = 'executing' WHERE id = ?",
                (task_id,),
            )

    restarted_app = create_app(settings_store)
    with TestClient(restarted_app) as client:
        task = client.get(f"/api/v1/tasks/{task_id}").json()
        timeline = client.get(f"/api/v1/tasks/{task_id}/timeline").json()["events"]
        verification = client.get(f"/api/v1/audit/cases/{case_id}/verify").json()

    assert task["status"] == "interrupted"
    assert any(event["kind"] == "task.interrupted" for event in timeline)
    assert verification["ok"] is True


def test_agent_turn_failure_marks_session_failed(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness(fail_run=True)
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Failed agent")
        response = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Trigger a fake failure"},
        )
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            row = connection.execute(
                "SELECT status, case_id FROM agent_sessions WHERE task_id = ?",
                (task_id,),
            ).fetchone()
        usage = client.get(
            "/api/v1/usage/summary",
            params={"case_id": row["case_id"] if row else ""},
        )
        turns = client.get(f"/api/v1/tasks/{task_id}/turns").json()["turns"]
        messages = client.get(f"/api/v1/turns/{turns[0]['id']}/messages").json()["messages"]

    assert response.status_code == 502
    assert response.json()["error"]["code"] == "model.runtime_turn_failed"
    assert row is not None and row["status"] == "failed"
    # A failed turn still leaves history, and the failure is on the record.
    assert len(turns) == 1
    assert turns[0]["status"] == "failed"
    assert turns[0]["error"]["code"] == "model.runtime_turn_failed"
    assert turns[0]["finished_at"] is not None
    assert [item["role"] for item in messages] == ["user"]
    assert usage.status_code == 200
    assert usage.json()["failed_calls"] == 1
    assert usage.json()["incomplete_usage_calls"] == 1


def test_agent_turn_start_failure_marks_session_failed(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness(fail_start=True)
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Startup failed agent")
        response = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Trigger startup failure"},
        )
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            row = connection.execute(
                "SELECT status, case_id FROM agent_sessions WHERE task_id = ?",
                (task_id,),
            ).fetchone()
        usage = client.get(
            "/api/v1/usage/summary",
            params={"case_id": row["case_id"] if row else ""},
        )

    assert response.status_code == 503
    assert response.json()["error"]["code"] == "model.runtime_unavailable"
    assert row is not None and row["status"] == "failed"
    assert usage.json()["failed_calls"] == 1


def test_agent_turn_provider_error_marks_task_and_session_failed(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness(
        finish_reason="error",
        events=[
            {
                "type": "assistant/message",
                "seq": 0,
                "data": {
                    "usage": {
                        "inputTokens": 11,
                        "outputTokens": 4,
                        "totalTokens": 15,
                    }
                },
            },
            {
                "type": "turn/end",
                "seq": 1,
                "data": {
                    "reason": {
                        "kind": "error",
                        "message": "PI_AI_ERROR: VM memory limit exceeded",
                    }
                },
            },
        ],
    )
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        case_id, task_id = _create_task(client, "Provider error")
        response = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Trigger provider error"},
        )
        task = client.get(f"/api/v1/tasks/{task_id}").json()
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            session = connection.execute(
                "SELECT status FROM agent_sessions WHERE task_id = ?",
                (task_id,),
            ).fetchone()
            call = connection.execute(
                "SELECT id, status, error_code, total_tokens FROM llm_calls WHERE task_id = ?",
                (task_id,),
            ).fetchone()
            attempt = connection.execute(
                "SELECT status, error_code, total_tokens FROM llm_attempts WHERE call_id = ?",
                (call["id"] if call is not None else "",),
            ).fetchone()
        usage = client.get("/api/v1/usage/summary", params={"case_id": case_id}).json()
        timeline = client.get(f"/api/v1/tasks/{task_id}/timeline").json()["events"]

    assert response.status_code == 502
    assert response.json()["error"]["code"] == "model.provider_turn_failed"
    assert task["status"] == "failed"
    assert session is not None and session["status"] == "failed"
    assert call is not None
    assert call["status"] == "failed"
    assert call["error_code"] == "model.provider_turn_failed"
    assert call["total_tokens"] == 15
    assert attempt is not None
    assert attempt["status"] == "failed"
    assert attempt["error_code"] == "model.provider_turn_failed"
    assert attempt["total_tokens"] == 15
    assert usage["failed_calls"] == 1
    assert usage["total_tokens"] == 15
    assert any(event["kind"] == "task.failed" for event in timeline)


def test_agent_turn_builtin_tool_bypass_marks_failed(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness(
        events=[
            {
                "type": "tool/call",
                "seq": 0,
                "data": {"tool": "bash", "input": {"command": "id"}},
            },
            {
                "type": "turn/end",
                "seq": 1,
                "data": {"reason": {"kind": "stop"}},
            },
        ]
    )
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Tool bypass")
        response = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Try direct shell"},
        )
        task = client.get(f"/api/v1/tasks/{task_id}").json()
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            session = connection.execute(
                "SELECT status FROM agent_sessions WHERE task_id = ?",
                (task_id,),
            ).fetchone()
            call = connection.execute(
                "SELECT status, error_code FROM llm_calls WHERE task_id = ?",
                (task_id,),
            ).fetchone()

    assert response.status_code == 502
    assert response.json()["error"]["code"] == "model.tool_bypass_rejected"
    assert task["status"] == "failed"
    assert session is not None and session["status"] == "failed"
    assert call is not None
    assert call["status"] == "failed"
    assert call["error_code"] == "model.tool_bypass_rejected"


def test_agent_turn_mirror_failure_marks_session_failed(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness()
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
        session_mirror_override=FailingMirror(),  # type: ignore[arg-type]
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Mirror failed agent")
        response = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Trigger mirror failure"},
        )
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            row = connection.execute(
                "SELECT status FROM agent_sessions WHERE task_id = ?",
                (task_id,),
            ).fetchone()

    assert response.status_code == 503
    assert response.json()["error"]["code"] == "model.session_mirror_read_failed"
    assert row is not None and row["status"] == "failed"


def test_agent_turns_are_serialized(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness(run_delay_seconds=0.05)
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Serialized agent")
        coordinator = app.state.agent_turn_coordinator

        def run_turn(index: int) -> str:
            result = coordinator.run(
                task_id=task_id,
                role=PromptRole.planner,
                user_request=f"Serialized request {index}",
            )
            return result.session.id

        with ThreadPoolExecutor(max_workers=2) as executor:
            session_ids = list(executor.map(run_turn, (1, 2)))

    assert fake.run_count == 2
    assert fake.max_active_runs == 1
    assert len(set(session_ids)) == 2


def test_agent_orchestrator_executes_valid_intent_and_worker_turn(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    plan = json.dumps(
        {
            "intents": [
                {
                    "tool": "case",
                    "action": "status",
                    "arguments": {},
                    "reason": "Confirm the local case before further work",
                }
            ]
        }
    )
    fake = AgentFakeHarness(responses=(plan, "COBBLE_WORKER_SUMMARY"))
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        case_id, task_id = _create_task(client, "Intent loop")
        response = client.post(
            f"/api/v1/tasks/{task_id}/orchestrate",
            json={"user_request": "Plan one local status intent", "max_intents": 2},
        )
        usage = client.get("/api/v1/usage/summary", params={"case_id": case_id}).json()
        checkpoints = client.get(f"/api/v1/tasks/{task_id}/checkpoints").json()["checkpoints"]
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            intent = connection.execute(
                "SELECT status, tool_run_id, worker_session_id, worker_summary "
                "FROM task_intents WHERE task_id = ?",
                (task_id,),
            ).fetchone()

    assert response.status_code == 200
    body = response.json()
    assert body["status"] == "completed"
    assert body["task_status"] == "planning"
    assert body["outcomes"][0]["intent"]["tool"] == "case"
    assert body["outcomes"][0]["tool_status"] == "completed"
    assert body["outcomes"][0]["worker_call_id"] is not None
    assert intent is not None
    assert intent["status"] == "completed"
    assert intent["tool_run_id"] is not None
    assert intent["worker_session_id"] is not None
    assert intent["worker_summary"] == "COBBLE_WORKER_SUMMARY"
    assert usage["call_count"] == 2
    assert usage["attempt_count"] == 2
    assert "intent" in [item["reason"] for item in checkpoints]


def test_agent_orchestrator_stops_on_approval_required_intent(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    plan = json.dumps(
        {
            "intents": [
                {
                    "tool": "device",
                    "action": "install",
                    "arguments": {
                        "artifact_id": "art_0123456789abcdef0123456789abcdef",
                        "serial": "127.0.0.1:16384",
                    },
                    "reason": "Install the authorized APK",
                }
            ]
        }
    )
    fake = AgentFakeHarness(responses=(plan,))
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Intent approval")
        response = client.post(
            f"/api/v1/tasks/{task_id}/orchestrate",
            json={"user_request": "Request the install intent"},
        )
        task = client.get(f"/api/v1/tasks/{task_id}").json()
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            intent = connection.execute(
                "SELECT status, tool_run_id FROM task_intents WHERE task_id = ?",
                (task_id,),
            ).fetchone()

    assert response.status_code == 200
    assert response.json()["status"] == "awaiting_approval"
    assert task["status"] == "paused"
    assert intent is not None
    assert intent["status"] == "awaiting_approval"
    assert intent["tool_run_id"] is not None


def test_approval_auto_resumes_and_continues_pending_intents(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    plan = json.dumps(
        {
            "intents": [
                {
                    "tool": "device",
                    "action": "install",
                    "arguments": {
                        "artifact_id": "art_0123456789abcdef0123456789abcdef",
                        "serial": "127.0.0.1:16384",
                    },
                    "reason": "Install the authorized APK",
                },
                {
                    "tool": "case",
                    "action": "status",
                    "arguments": {},
                    "reason": "Confirm the case after install",
                },
            ]
        }
    )
    fake = AgentFakeHarness(responses=(plan,))
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    app.state.tool_broker._handlers[("device", "install")] = InstallHandler()
    with TestClient(app) as client:
        case_id, task_id = _create_task(client, "Approval resume")
        initial = client.post(
            f"/api/v1/tasks/{task_id}/orchestrate",
            json={"user_request": "Install then confirm case status", "max_intents": 2},
        )
        pending = client.get(
            "/api/v1/approvals",
            params={"case_id": case_id, "status": "pending"},
        ).json()["approvals"][0]
        decision = client.post(
            f"/api/v1/approvals/{pending['id']}/decision",
            json={
                "decision": "approved",
                "actor": "local-operator",
                "reason": "Authorized local CTF install",
                "arguments_sha256": pending["arguments_sha256"],
            },
        )
        blind = client.post(
            f"/api/v1/approvals/{pending['id']}/decision",
            json={
                "decision": "approved",
                "actor": "local-operator",
                "reason": "Decided without reading the arguments",
            },
        )
        # Deciding by approval id alone is refused: the digest is required.
        assert blind.status_code == 422
        intents = client.get(f"/api/v1/tasks/{task_id}/intents").json()["intents"]
        task = client.get(f"/api/v1/tasks/{task_id}").json()
        usage = client.get("/api/v1/usage/summary", params={"case_id": case_id}).json()

    assert initial.status_code == 200
    assert initial.json()["status"] == "awaiting_approval"
    assert decision.status_code == 200
    assert [item["status"] for item in intents] == ["completed", "completed"]
    assert task["status"] == "planning"
    assert usage["call_count"] == 3
    assert usage["attempt_count"] == 3


def test_approval_rejection_marks_intent_failed_without_worker_turn(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    plan = json.dumps(
        {
            "intents": [
                {
                    "tool": "device",
                    "action": "install",
                    "arguments": {
                        "artifact_id": "art_0123456789abcdef0123456789abcdef",
                        "serial": "127.0.0.1:16384",
                    },
                    "reason": "Install the authorized APK",
                }
            ]
        }
    )
    fake = AgentFakeHarness(responses=(plan,))
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        case_id, task_id = _create_task(client, "Approval rejection")
        client.post(
            f"/api/v1/tasks/{task_id}/orchestrate",
            json={"user_request": "Request install"},
        )
        pending = client.get(
            "/api/v1/approvals",
            params={"case_id": case_id, "status": "pending"},
        ).json()["approvals"][0]
        decision = client.post(
            f"/api/v1/approvals/{pending['id']}/decision",
            json={
                "decision": "rejected",
                "actor": "local-operator",
                "reason": "Install is not necessary",
                "arguments_sha256": pending["arguments_sha256"],
            },
        )
        intents = client.get(f"/api/v1/tasks/{task_id}/intents").json()["intents"]
        task = client.get(f"/api/v1/tasks/{task_id}").json()
        usage = client.get("/api/v1/usage/summary", params={"case_id": case_id}).json()

    assert decision.status_code == 200
    assert intents[0]["status"] == "failed"
    assert intents[0]["worker_session_id"] is None
    assert intents[0]["error_code"] == "approval.rejected"
    assert task["status"] == "planning"
    assert usage["call_count"] == 1


def test_agent_orchestrator_rejects_invalid_planner_output_before_tools(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness(responses=('{"intents":[{"tool":"shell"}]}',))
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Invalid plan")
        response = client.post(
            f"/api/v1/tasks/{task_id}/orchestrate",
            json={"user_request": "Return an invalid plan"},
        )
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            count = connection.execute(
                "SELECT COUNT(*) AS count FROM task_intents WHERE task_id = ?",
                (task_id,),
            ).fetchone()

    assert response.status_code == 400
    assert response.json()["error"]["code"] == "agent.planner_output_invalid"
    assert count is not None and count["count"] == 0


def test_turn_cancel_stops_the_turn_without_calling_it_a_failure(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    """Cancel is an operator decision: the turn is cancelled, the task resumable.

    DSH has no mid-turn wire cancel, so the coordinator settles the request when
    the run comes back. The request itself must be recorded immediately.
    """

    fake = AgentFakeHarness(run_delay_seconds=0.5)
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    database: SqliteDatabase = app.state.database
    with TestClient(app) as client:
        case_id, task_id = _create_task(client, "Cancelled turn")

        def start_turn() -> object:
            return client.post(
                f"/api/v1/tasks/{task_id}/turns",
                json={"role": "planner", "user_request": "Work while I cancel"},
            )

        with ThreadPoolExecutor(max_workers=1) as pool:
            pending = pool.submit(start_turn)
            deadline = time.monotonic() + 10
            turn_id = ""
            while time.monotonic() < deadline:
                with database.connect() as connection:
                    row = connection.execute(
                        "SELECT id FROM workbench_turns WHERE task_id = ? AND status = 'running'",
                        (task_id,),
                    ).fetchone()
                if row is not None:
                    turn_id = str(row["id"])
                    break
                time.sleep(0.02)
            assert turn_id, "the turn never reached the running state"

            requested = client.post(f"/api/v1/turns/{turn_id}/cancel")
            original = pending.result(timeout=30)

        turn = client.get(f"/api/v1/turns/{turn_id}").json()
        task = client.get(f"/api/v1/tasks/{task_id}").json()
        session = client.get(f"/api/v1/sessions/{turn['session_id']}").json()
        timeline = client.get(f"/api/v1/tasks/{task_id}/timeline").json()["events"]
        verification = client.get(f"/api/v1/audit/cases/{case_id}/verify").json()
        with database.connect() as connection:
            streamed = connection.execute(
                "SELECT subject_id, payload_json FROM workbench_events"
                " WHERE event_type = 'turn.cancel_requested'",
            ).fetchall()
        retried = client.post(f"/api/v1/tasks/{task_id}/retry")

    # The request is acknowledged while the run is still in flight.
    assert requested.status_code == 200, requested.text
    assert requested.json()["cancel_requested_at"] is not None
    # A client watching the live stream learns about the request immediately,
    # without polling the turn.
    assert [str(row["subject_id"]) for row in streamed] == [turn_id]
    assert '"actor"' in str(streamed[0]["payload_json"])
    assert requested.json()["status"] == "running"
    # The turn that owns the run settles it, exactly once.
    assert turn["status"] == "cancelled"
    assert turn["finish_reason"] == "cancelled"
    assert turn["finished_at"] is not None
    # An operator decision is not reported as a defect.
    assert task["status"] == "interrupted"
    assert session["status"] == "interrupted"
    assert [event["kind"] for event in timeline].count("task.cancelled") == 1
    assert "task.failed" not in [event["kind"] for event in timeline]
    assert verification["ok"] is True
    # The caller of the cancelled turn is told, not left guessing.
    assert original.status_code == 409
    assert original.json()["error"]["code"] == "turn.cancelled"
    # And the work is recoverable rather than lost.
    assert retried.status_code == 200
    assert retried.json()["status"] == "planning"


def test_cancelling_a_settled_turn_changes_nothing(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness()
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Settled turn")
        turn = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Finish normally"},
        ).json()
        settled = client.get(f"/api/v1/turns/{turn['turn_id']}").json()

        cancelled = client.post(f"/api/v1/turns/{turn['turn_id']}/cancel")
        repeated = client.post(f"/api/v1/turns/{turn['turn_id']}/cancel")
        timeline = client.get(f"/api/v1/tasks/{task_id}/timeline").json()["events"]
        missing = client.post("/api/v1/turns/turn_missing/cancel")

    assert settled["status"] == "completed"
    assert cancelled.status_code == 200
    assert cancelled.json()["status"] == "completed"
    assert cancelled.json()["cancel_requested_at"] is None
    assert repeated.json()["status"] == "completed"
    assert "turn.cancel_requested" not in [event["kind"] for event in timeline]
    assert missing.status_code == 404
    assert missing.json()["error"]["code"] == "turn.not_found"


def test_a_run_torn_down_by_cancel_is_cancelled_not_failed(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    """The real adapter cancels by closing the runtime, so the run raises.

    That error must be recognised as a cancellation; reporting it as a model
    failure would blame the provider for an operator decision.
    """

    fake = AgentFakeHarness(run_delay_seconds=0.5)
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fake),
    )
    database: SqliteDatabase = app.state.database
    with TestClient(app) as client:
        case_id, task_id = _create_task(client, "Torn down turn")

        def start_turn() -> object:
            return client.post(
                f"/api/v1/tasks/{task_id}/turns",
                json={"role": "planner", "user_request": "Cancel me mid-run"},
            )

        with ThreadPoolExecutor(max_workers=1) as pool:
            pending = pool.submit(start_turn)
            deadline = time.monotonic() + 10
            turn_id = ""
            while time.monotonic() < deadline:
                with database.connect() as connection:
                    row = connection.execute(
                        "SELECT id FROM workbench_turns WHERE task_id = ? AND status = 'running'",
                        (task_id,),
                    ).fetchone()
                if row is not None:
                    turn_id = str(row["id"])
                    break
                time.sleep(0.02)
            assert turn_id
            client.post(f"/api/v1/turns/{turn_id}/cancel")
            original = pending.result(timeout=30)

        turn = client.get(f"/api/v1/turns/{turn_id}").json()
        task = client.get(f"/api/v1/tasks/{task_id}").json()
        usage = client.get("/api/v1/usage/summary", params={"case_id": case_id}).json()
        timeline = client.get(f"/api/v1/tasks/{task_id}/timeline").json()["events"]
        verification = client.get(f"/api/v1/audit/cases/{case_id}/verify").json()

    assert original.status_code == 409
    assert original.json()["error"]["code"] == "turn.cancelled"
    assert turn["status"] == "cancelled"
    # Not a failed turn: no failure was recorded and no model error was blamed.
    assert turn["error"] == {}
    assert task["status"] == "interrupted"
    assert [event["kind"] for event in timeline].count("task.cancelled") == 1
    assert "task.failed" not in [event["kind"] for event in timeline]
    assert [event["kind"] for event in timeline].count("llm.call.failed") == 0
    # The run really was torn down: it never reached the checkpointing stage.
    kinds = [event["kind"] for event in timeline]
    assert "checkpoint.created" not in kinds
    assert kinds.count("llm.call.started") == 1
    attempts = client.get("/api/v1/usage/summary", params={"case_id": case_id}).json()
    assert attempts["attempt_count"] == 1
    assert attempts["failed_calls"] == 0
    # The interrupted call is still accounted for, and attributed to the
    # cancellation rather than to a provider defect.
    assert usage["call_count"] == 1
    assert usage["interrupted_calls"] == 1
    assert usage["failed_calls"] == 0
    assert turn["llm_call_id"] is not None
    call = client.get(f"/api/v1/llm/calls/{turn['llm_call_id']}").json()
    assert call["error_code"] == "turn.cancelled"
    assert call["error_category"] == "cancelled"
    assert verification["ok"] is True

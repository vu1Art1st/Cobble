import json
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
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            intent = connection.execute(
                "SELECT status, tool_run_id, worker_session_id, worker_summary "
                "FROM task_intents WHERE task_id = ?",
                (task_id,),
            ).fetchone()
            checkpoints = connection.execute(
                "SELECT reason FROM task_checkpoints WHERE task_id = ?",
                (task_id,),
            ).fetchall()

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


from pathlib import Path
from types import SimpleNamespace

from deepseek_harness.errors import HarnessError
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.components.harness_control import HarnessControl
from cobble.harness.dsh_runtime import DshRuntimeAdapter, DshRuntimeConfig
from cobble.settings import HarnessSettings, SettingsStore


class FakeHarness:
    def __init__(self, *, fail_start: bool = False) -> None:
        self.fail_start = fail_start
        self.close_count = 0

    def start(self) -> None:
        if self.fail_start:
            raise HarnessError("fake start failed")

    def close(self) -> None:
        self.close_count += 1

    def run(
        self,
        input: str | list[dict[str, object]],
        *,
        session_id: str | None = None,
        on_notification: object = None,
    ) -> object:
        del input, on_notification
        return SimpleNamespace(
            session_id=session_id or "session-fake",
            final_response="COBBLE_API_OK",
            finish_reason="stop",
            events=[{"type": "assistant/message", "seq": 0}],
            notifications=[SimpleNamespace(method="session.status")],
        )

    def resume_session(self, session_id: str) -> object:
        return SimpleNamespace(session_id=session_id)


def _harness_settings(
    work_tmp_path: Path,
    *,
    enabled: bool = True,
    mode: str = "diagnostic",
) -> HarnessSettings:
    dsh_home = work_tmp_path / "dsh-home"
    workspace = work_tmp_path / "workspace"
    dsh_home.mkdir(exist_ok=True)
    workspace.mkdir(exist_ok=True)
    patch = work_tmp_path / "fake.yml"
    patch.write_text("[]\n", encoding="utf-8")
    prompt_state_patch = work_tmp_path / "prompt-state.yml"
    prompt_state_patch.write_text("[]\n", encoding="utf-8")
    return HarnessSettings(
        enabled=enabled,
        mode=mode,
        profile="cobble-sdk",
        patches=(patch,),
        prompt_state_patch=prompt_state_patch,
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


def _control(
    work_tmp_path: Path,
    *,
    fail_start: bool = False,
    mode: str = "diagnostic",
) -> HarnessControl:
    settings = _harness_settings(work_tmp_path, mode=mode)
    fake = FakeHarness(fail_start=fail_start)
    adapter = DshRuntimeAdapter(
        _adapter_config(settings),
        harness_factory=lambda _: fake,
    )
    return HarnessControl(settings=settings, adapter=adapter)


def _adapter_config(settings: HarnessSettings) -> DshRuntimeConfig:
    return DshRuntimeConfig(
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
    )


def test_harness_disabled_status_and_start(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        status = client.get("/api/v1/harness/status")
        start = client.post("/api/v1/harness/start")

    assert status.status_code == 200
    assert status.json()["enabled"] is False
    assert status.json()["mode"] == "diagnostic"
    assert status.json()["running"] is False
    assert start.status_code == 503
    assert start.json()["error"]["code"] == "model.runtime_disabled"


def test_harness_api_start_turn_resume_cancel(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path),
    )

    with TestClient(app) as client:
        started = client.post("/api/v1/harness/start")
        turn = client.post(
            "/api/v1/harness/turns",
            json={"prompt": "hello", "session_id": "session-test"},
        )
        resumed = client.post("/api/v1/harness/sessions/session-test/resume")
        cancelled = client.post("/api/v1/harness/cancel")

    assert started.status_code == 200
    assert started.json()["running"] is True
    assert turn.status_code == 200
    assert turn.json() == {
        "session_id": "session-test",
        "final_response": "COBBLE_API_OK",
        "finish_reason": "stop",
        "event_count": 1,
        "notification_count": 1,
        "mirrored_event_count": 0,
    }
    assert resumed.status_code == 200
    assert resumed.json()["last_session_id"] == "session-test"
    assert cancelled.status_code == 200
    assert cancelled.json()["running"] is False


def test_agent_mode_rejects_generic_harness_turn(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, mode="agent"),
    )

    with TestClient(app) as client:
        status = client.get("/api/v1/harness/status")
        response = client.post(
            "/api/v1/harness/turns",
            json={"prompt": "generic prompt"},
        )

    assert status.json()["mode"] == "agent"
    assert response.status_code == 400
    assert response.json()["error"]["code"] == "harness.turn_mode_agent_only"


def test_harness_api_maps_start_failure(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, fail_start=True),
    )

    with TestClient(app) as client:
        response = client.post("/api/v1/harness/start")

    assert response.status_code == 503
    assert response.json()["error"]["code"] == "model.runtime_unavailable"

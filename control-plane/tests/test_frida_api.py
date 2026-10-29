from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.tools.frida_sessions import FridaSessionSnapshot


class _SessionManager:
    def __init__(self, snapshot: FridaSessionSnapshot) -> None:
        self._snapshot = snapshot

    def get_session(self, *, case_id: str, session_id: str) -> FridaSessionSnapshot:
        assert case_id == self._snapshot.case_id
        assert session_id == self._snapshot.session_id
        return self._snapshot

    def list_sessions(self, *, case_id: str) -> tuple[FridaSessionSnapshot, ...]:
        assert case_id == self._snapshot.case_id
        return (self._snapshot,)


def test_frida_templates_and_empty_session_list(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "Frida API", "scope": "Local CTF sample"},
        ).json()
        templates = client.get("/api/v1/frida/templates")
        sessions = client.get("/api/v1/frida/sessions", params={"case_id": case["id"]})

    assert templates.status_code == 200
    assert templates.json()["template_ids"] == ["heartbeat", "java_smoke"]
    assert sessions.status_code == 200
    assert sessions.json()["sessions"] == []


def test_frida_sessions_reject_unknown_case(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        response = client.get(
            "/api/v1/frida/sessions",
            params={"case_id": "case_missing"},
        )

    assert response.status_code == 404


def test_frida_session_events_stream_terminal_snapshot(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "Frida SSE", "scope": "Local CTF sample"},
        ).json()
        snapshot = FridaSessionSnapshot(
            session_id="fs_0123456789abcdef0123456789abcdef",
            case_id=case["id"],
            task_id=None,
            mode="attach",
            template_id="heartbeat",
            package_name="com.example.target",
            serial="127.0.0.1:16384",
            target_pid=100,
            process_pid=200,
            status="stopped",
            output="done",
            output_truncated=False,
            reused=False,
            artifact_ids=("art_0123456789abcdef0123456789abcdef",),
            started_at="2026-10-27T00:00:00Z",
        )
        app.state.frida_session_manager = _SessionManager(snapshot)
        response = client.get(
            f"/api/v1/frida/sessions/{snapshot.session_id}/events",
            params={"case_id": case["id"]},
        )

    assert response.status_code == 200
    assert "event: frida.session" in response.text
    assert snapshot.session_id in response.text

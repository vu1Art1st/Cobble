import json
from pathlib import Path
from types import SimpleNamespace

import pytest
import zstandard
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.components.harness_control import HarnessControl
from cobble.errors import InvalidRequestError
from cobble.harness.dsh_runtime import DshRuntimeAdapter, DshRuntimeConfig
from cobble.harness.session_mirror import SessionMirror
from cobble.settings import HarnessSettings, SettingsStore
from cobble.storage.database import SqliteDatabase
from cobble.storage.dsh_sessions import DshSessionRepository
from cobble.storage.migrations import MigrationRunner

_MIGRATIONS_PATH = Path(__file__).resolve().parents[1] / "migrations"
_SESSION_ID = "session-mirror-test"
_SECRET_PROMPT = "SECRET_PROMPT_TEXT_SHOULD_NOT_APPEAR"


def _session_events(*, include_final: bool = True) -> list[dict[str, object]]:
    events: list[dict[str, object]] = [
        {
            "type": "agent/inbox/spliced",
            "seq": 0,
            "time": 1000,
            "data": {
                "target": "next-turn",
                "inserted": [
                    {
                        "role": "user",
                        "content": [{"type": "text", "text": _SECRET_PROMPT}],
                    }
                ],
            },
        },
        {"type": "turn/start", "seq": 1, "time": 1001, "data": {"turn": 1}},
        {
            "type": "request/header",
            "seq": 2,
            "time": 1002,
            "data": {
                "header": {
                    "config": {
                        "provider": "cobble-mock",
                        "model": "cobble-mock",
                        "maxTokens": 4096,
                    },
                    "tools": [{"name": "working_directory"}],
                }
            },
        },
        {
            "type": "assistant/message",
            "seq": 3,
            "time": 1003,
            "data": {
                "message": {
                    "role": "assistant",
                    "content": [{"type": "text", "text": "COBBLE_MIRROR_OK"}],
                },
                "usage": {"inputTokens": 3, "outputTokens": 4, "totalTokens": 7},
                "stream": [{"type": "chunk"}],
            },
        },
    ]
    if include_final:
        events.append(
            {
                "type": "turn/end",
                "seq": 4,
                "time": 1004,
                "data": {"turn": 1, "reason": {"kind": "completed"}},
            }
        )
    return events


def _write_session(
    dsh_home: Path,
    *,
    session_id: str = _SESSION_ID,
    events: list[dict[str, object]] | None = None,
) -> Path:
    session_directory = dsh_home / "sessions" / "workspace" / session_id
    session_directory.mkdir(parents=True, exist_ok=True)
    source_path = session_directory / "session.v4.jsonl.zstd"
    header = {"type": "session", "version": 4, "id": session_id}
    rows = [header, *(events if events is not None else _session_events())]
    compressor = zstandard.ZstdCompressor()
    source_path.write_bytes(
        b"".join(
            compressor.compress((json.dumps(row, separators=(",", ":")) + "\n").encode())
            for row in rows
        )
    )
    return source_path


def _mirror(settings_store: SettingsStore, work_tmp_path: Path) -> SessionMirror:
    database = SqliteDatabase.from_settings(settings_store.get_storage())
    MigrationRunner(database, _MIGRATIONS_PATH).apply_pending()
    dsh_home = work_tmp_path / "dsh-home"
    dsh_home.mkdir(exist_ok=True)
    return SessionMirror(
        repository=DshSessionRepository(database),
        dsh_home=dsh_home,
    )


def test_session_mirror_is_incremental_and_redacted(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    mirror = _mirror(settings_store, work_tmp_path)
    source_path = _write_session(work_tmp_path / "dsh-home")

    first = mirror.mirror(_SESSION_ID)
    second = mirror.mirror(_SESSION_ID)
    events = mirror.list_events(session_id=_SESSION_ID)

    assert first.new_event_count == 5
    assert first.status == "completed"
    assert second.new_event_count == 0
    assert mirror.get(_SESSION_ID).last_seq == 4
    assert _SECRET_PROMPT not in json.dumps([event.meta for event in events])
    assert events[2].meta["provider"] == "cobble-mock"
    assert events[2].meta["tool_count"] == 1
    assert events[3].meta["usage"]["inputTokens"] == 3
    assert mirror.verify(_SESSION_ID).ok is True

    original = source_path.read_bytes()
    source_path.write_bytes(
        original
        + zstandard.ZstdCompressor().compress(
            b'{"type":"turn/start","seq":5,"time":1005,"data":{"turn":2}}\n'
        )
        + zstandard.ZstdCompressor().compress(
            b'{"type":"turn/end","seq":6,"time":1006,"data":{"turn":2,'
            b'"reason":{"kind":"completed"}}}\n'
        )
    )
    third = mirror.mirror(_SESSION_ID)
    assert third.new_event_count == 2
    assert third.last_seq == 6


def test_session_mirror_rejects_source_truncation(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    mirror = _mirror(settings_store, work_tmp_path)
    _write_session(work_tmp_path / "dsh-home")
    mirror.mirror(_SESSION_ID)

    _write_session(work_tmp_path / "dsh-home", events=[])

    with pytest.raises(InvalidRequestError) as raised:
        mirror.mirror(_SESSION_ID)

    assert raised.value.code == "harness.session_source_truncated"


def test_session_mirror_rejects_sequence_gap(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    mirror = _mirror(settings_store, work_tmp_path)
    _write_session(
        work_tmp_path / "dsh-home",
        session_id="session-gap",
        events=[
            {"type": "turn/start", "seq": 0, "time": 1000, "data": {"turn": 1}},
            {"type": "turn/end", "seq": 2, "time": 1001, "data": {"turn": 1}},
        ],
    )

    with pytest.raises(InvalidRequestError) as raised:
        mirror.mirror("session-gap")

    assert raised.value.code == "harness.session_sequence_gap"


def test_session_mirror_verify_detects_metadata_rewrite(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    mirror = _mirror(settings_store, work_tmp_path)
    _write_session(work_tmp_path / "dsh-home")
    mirror.mirror(_SESSION_ID)
    database = SqliteDatabase.from_settings(settings_store.get_storage())
    with database.connect() as connection:
        connection.execute("DROP TRIGGER dsh_session_events_reject_update")
        connection.execute(
            """
            UPDATE dsh_session_events
            SET meta_json = '{}'
            WHERE session_id = ? AND seq = 2
            """,
            (_SESSION_ID,),
        )

    verification = mirror.verify(_SESSION_ID)

    assert verification.ok is False
    assert verification.first_bad_seq == 2
    assert verification.reason == "event_hash_mismatch"


class _FakeHarness:
    def start(self) -> None:
        return None

    def close(self) -> None:
        return None

    def run(
        self,
        input: str | list[dict[str, object]],
        *,
        session_id: str | None = None,
        on_notification: object = None,
    ) -> object:
        del input, on_notification
        return SimpleNamespace(
            session_id=session_id or _SESSION_ID,
            final_response="COBBLE_MIRROR_OK",
            finish_reason="stop",
            events=[],
            notifications=[],
        )

    def resume_session(self, session_id: str) -> object:
        return SimpleNamespace(session_id=session_id)


def test_turn_api_mirrors_and_exposes_redacted_events(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    dsh_home = work_tmp_path / "dsh-home"
    dsh_home.mkdir()
    _write_session(dsh_home)
    mirror = _mirror(settings_store, work_tmp_path)
    workspace = work_tmp_path / "workspace"
    workspace.mkdir()
    patch = work_tmp_path / "fake.yml"
    patch.write_text("[]\n", encoding="utf-8")
    settings = HarnessSettings(
        enabled=True,
        mode="diagnostic",
        profile="cobble-sdk",
        patches=(patch,),
        prompt_state_patch=None,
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
            patches=settings.patches,
            dsh_home=settings.dsh_home,
            workspace=settings.workspace,
            provider=settings.provider,
            model=settings.model,
            max_tokens=settings.max_tokens,
        ),
        harness_factory=lambda _: _FakeHarness(),
    )
    control = HarnessControl(settings=settings, adapter=adapter)
    app = create_app(
        settings_store,
        harness_control_override=control,
        session_mirror_override=mirror,
    )

    with TestClient(app) as client:
        turn = client.post(
            "/api/v1/harness/turns",
            json={"prompt": "hello", "session_id": _SESSION_ID},
        )
        session = client.get(f"/api/v1/harness/sessions/{_SESSION_ID}")
        events = client.get(f"/api/v1/harness/sessions/{_SESSION_ID}/events")
        mirrored_again = client.post(f"/api/v1/harness/sessions/{_SESSION_ID}/mirror")
        verified = client.get(f"/api/v1/harness/sessions/{_SESSION_ID}/verify")

    assert turn.status_code == 200
    assert turn.json()["mirrored_event_count"] == 5
    assert session.status_code == 200
    assert session.json()["last_seq"] == 4
    assert events.status_code == 200
    assert _SECRET_PROMPT not in events.text
    assert mirrored_again.json()["new_event_count"] == 0
    assert verified.status_code == 200
    assert verified.json()["ok"] is True

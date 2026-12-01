"""Phase 3D: the entity families the brief names either report or are explained.

Session and Turn stream events are asserted where those flows live
(`tests/test_agent_turns.py`); this file covers the events added for the rest and
proves that the two families with no BFF write path register no type at all,
rather than emitting a plausible-looking event nothing can produce.
"""

from __future__ import annotations

from io import BytesIO
from uuid import uuid4
from zipfile import ZIP_DEFLATED, ZipFile

import pytest
from fastapi.testclient import TestClient
from pydantic import BaseModel

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.storage.workbench_events import _EVENT_TYPES
from cobble.tools.catalog import ToolActionDefinition
from cobble.tools.contracts import ToolCallRequest, ToolExecutionOutput, ToolName


class FakeInstallHandler:
    """A device install needs approval, so it is the cheapest way to make one."""

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del definition, arguments, run_id
        return ToolExecutionOutput(
            summary="Installed test APK",
            facts={"installed": True, "case_id": request.case_id},
            raw_output=b'{"installed":true}',
            raw_mime_type="application/json",
            preview=("install: success",),
        )


def _apk_bytes() -> bytes:
    buffer = BytesIO()
    with ZipFile(buffer, "w", compression=ZIP_DEFLATED) as archive:
        archive.writestr("AndroidManifest.xml", b"binary-manifest")
        archive.writestr("classes.dex", b"dex\n035\x00")
    return buffer.getvalue()


def _events(client: TestClient, **params: str) -> list[dict[str, object]]:
    """Read the durable rows the stream is built from.

    The SSE endpoint never returns, so a test must not call it.
    """

    query = "SELECT event_type, subject_type, subject_id, payload_json FROM workbench_events"
    clauses: list[str] = []
    values: list[object] = []
    for column, value in params.items():
        clauses.append(f"{column} = ?")
        values.append(value)
    if clauses:
        query += " WHERE " + " AND ".join(clauses)
    query += " ORDER BY seq"
    with client.app.state.database.connect() as connection:
        rows = connection.execute(query, tuple(values)).fetchall()
    return [
        {
            "event_type": str(row["event_type"]),
            "subject_type": str(row["subject_type"]),
            "subject_id": str(row["subject_id"]),
            "payload_json": str(row["payload_json"]),
        }
        for row in rows
    ]


def _planning_task(client: TestClient) -> dict[str, object]:
    """Create a task and move it to the state a control can act on."""

    case = client.post(
        "/api/v1/cases",
        headers={"Idempotency-Key": uuid4().hex},
        json={"name": "Event coverage", "scope": "Local CTF sample"},
    ).json()
    task = client.post(
        f"/api/v1/cases/{case['id']}/tasks",
        headers={"Idempotency-Key": uuid4().hex},
        json={"goal": "Prove events"},
    ).json()
    client.app.state.task_execution_journal.prepare_turn(str(task["id"]))
    return dict(task)


def test_a_task_control_reports_on_the_stream(settings_store: SettingsStore) -> None:
    with TestClient(create_app(settings_store)) as client:
        task = _planning_task(client)
        paused = client.post(f"/api/v1/tasks/{task['id']}/pause")
        events = _events(client, task_id=str(task["id"]))

    assert paused.status_code == 200, paused.text
    assert [event["event_type"] for event in events] == ["task.paused"]
    assert events[0]["subject_type"] == "task"
    assert events[0]["subject_id"] == str(task["id"])
    assert '"to_state":"paused"' in events[0]["payload_json"]


def test_each_task_control_has_its_own_event(settings_store: SettingsStore) -> None:
    with TestClient(create_app(settings_store)) as client:
        task = _planning_task(client)
        task_id = str(task["id"])
        assert client.post(f"/api/v1/tasks/{task_id}/pause").status_code == 200
        assert client.post(f"/api/v1/tasks/{task_id}/cancel").status_code == 200
        events = _events(client, task_id=task_id)

    assert [event["event_type"] for event in events] == ["task.paused", "task.cancelled"]


def test_an_approval_decision_reports_on_the_stream(
    settings_store: SettingsStore,
) -> None:
    """The deciding operator and the watching operator can be different people."""

    app = create_app(settings_store)
    app.state.tool_broker._handlers[(ToolName.device, "install")] = FakeInstallHandler()
    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            headers={"Idempotency-Key": uuid4().hex},
            json={"name": "Approval stream", "scope": "Local CTF sample"},
        ).json()
        artifact = client.post(
            f"/api/v1/cases/{case['id']}/artifacts/apk",
            headers={
                "Idempotency-Key": uuid4().hex,
                "Content-Type": "application/vnd.android.package-archive",
            },
            params={"filename": "authorized.apk"},
            content=_apk_bytes(),
        ).json()
        pending = client.post(
            "/api/v1/tool-calls",
            headers={"Idempotency-Key": uuid4().hex},
            json={
                "case_id": case["id"],
                "tool": "device",
                "action": "install",
                "arguments": {"artifact_id": artifact["id"]},
                "idempotency_key": "stream-approval",
            },
        )
        approval = client.get(
            "/api/v1/approvals",
            params={"case_id": case["id"], "status": "pending"},
        ).json()["approvals"][0]
        decided = client.post(
            f"/api/v1/approvals/{approval['id']}/decision",
            headers={"Idempotency-Key": uuid4().hex},
            json={
                "decision": "approved",
                "actor": "local-operator",
                "reason": "Authorized APK install",
                "arguments_sha256": approval["arguments_sha256"],
            },
        )
        events = _events(client, case_id=str(case["id"]))

    assert pending.status_code == 200, pending.text
    assert decided.status_code == 200, decided.text
    reported = [event for event in events if event["event_type"] == "approval.decided"]
    assert len(reported) == 1
    assert reported[0]["subject_type"] == "approval"
    assert reported[0]["subject_id"] == approval["id"]
    # The stream carries the binding hash, not a tool's raw arguments.
    assert approval["arguments_sha256"] in reported[0]["payload_json"]
    assert "arguments_json" not in reported[0]["payload_json"]


_PASSWORD = "sk-live-do-not-leak"


def _create_profile(client: TestClient, name: str) -> dict[str, object]:
    created = client.post(
        "/api/v1/workbench/model-profiles",
        headers={"Idempotency-Key": uuid4().hex},
        json={
            "name": name,
            "environment": "production",
            "enabled": False,
            "provider": "openai",
            "base_url": "https://example.invalid",
            "model": "gpt",
            "api_key": _PASSWORD,
        },
    )
    assert created.status_code == 201, created.text
    return dict(created.json())


def test_secret_references_report_without_their_values(
    settings_store: SettingsStore,
) -> None:
    with TestClient(create_app(settings_store)) as client:
        profile = _create_profile(client, "Streamed secrets")
        events = _events(client)

    refs = [event for event in events if event["event_type"] == "config.secret_ref_set"]
    assert len(refs) == 1
    assert refs[0]["subject_id"] == profile["id"]
    assert '"paths":["api_key"]' in refs[0]["payload_json"]
    # A reference event names the path; the value stays in core.
    assert _PASSWORD not in refs[0]["payload_json"]


def test_deleting_a_configuration_reports_released_references(
    settings_store: SettingsStore,
) -> None:
    with TestClient(create_app(settings_store)) as client:
        profile = _create_profile(client, "Released secrets")
        deleted = client.delete(
            f"/api/v1/workbench/model-profiles/{profile['id']}",
            headers={"Idempotency-Key": uuid4().hex, "If-Match": '"1"'},
        )
        events = _events(client)

    assert deleted.status_code == 204, deleted.text
    kinds = [event["event_type"] for event in events]
    assert "config.secret_ref_removed" in kinds
    removed = next(e for e in events if e["event_type"] == "config.secret_ref_removed")
    assert '"paths":["api_key"]' in removed["payload_json"]
    assert _PASSWORD not in removed["payload_json"]


def test_a_settings_write_reports_on_the_stream(settings_store: SettingsStore) -> None:
    with TestClient(create_app(settings_store)) as client:
        written = client.put(
            "/api/v1/workbench/settings",
            headers={"Idempotency-Key": uuid4().hex},
            params={"environment": "production"},
            json={"expected_revision": 0, "values": {"retentionDays": 5}},
        )
        events = _events(client)

    assert written.status_code == 200, written.text
    updated = [event for event in events if event["event_type"] == "settings.updated"]
    assert len(updated) == 1
    assert updated[0]["subject_type"] == "workspace_settings"
    assert '"retentionDays"' in updated[0]["payload_json"]


@pytest.mark.parametrize(
    ("family", "expected"),
    [
        ("candidate", {"candidate.created", "candidate.grounded", "candidate.rejected"}),
        ("submission", {"submission.recorded"}),
    ],
)
def test_flag_write_families_register_exactly_the_events_core_emits(
    family: str, expected: set[str]
) -> None:
    """Phase 4A gave Candidate and Submission a core write path.

    The registered types must match what `internal/workbench/flags.go` emits: a
    superset would advertise a state core never reaches, a subset would drop a
    real transition from the stream.
    """

    assert {name for name in _EVENT_TYPES if name.startswith(f"{family}.")} == expected

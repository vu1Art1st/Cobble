"""Phase 4C: one Report attempt has exactly one owner across processes.

These tests run two ReportServices against the same database, which is what two
control-plane processes look like from the lease's point of view.
"""

from __future__ import annotations

import json
import sqlite3
import time
from threading import Event
from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.components.reporter import ReporterTurnInput, ReporterTurnOutput
from cobble.errors import ConflictError
from cobble.settings import SettingsStore
from cobble.storage import report_leases

PID = None


class BlockingReporterRunner:
    """Hold generation until the test releases it, so the lease stays live."""

    mode = "model"

    def __init__(self) -> None:
        self.started = Event()
        self.release = Event()
        self.calls = 0

    def run(self, request: ReporterTurnInput) -> ReporterTurnOutput:
        del request
        self.calls += 1
        self.started.set()
        if not self.release.wait(timeout=10):
            raise AssertionError("the test never released the blocking reporter")
        return ReporterTurnOutput(markdown="# Blocked\n\nDone.", generation_mode="model")


class RecordingReporterRunner:
    mode = "model"

    def __init__(self) -> None:
        self.calls = 0

    def run(self, request: ReporterTurnInput) -> ReporterTurnOutput:
        del request
        self.calls += 1
        return ReporterTurnOutput(markdown="# Second\n\nDone.", generation_mode="model")


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def _report_inputs(client: TestClient) -> tuple[str, str, str]:
    model = client.post(
        "/api/v1/workbench/model-profiles",
        headers=_headers(),
        json={
            "name": "Lease model",
            "provider": "openai-compatible",
            "base_url": "https://model.invalid/v1",
            "model": "mock-model",
            "max_tokens": 4096,
            "environment": "production",
        },
    ).json()
    agent = client.post(
        "/api/v1/workbench/agent-profiles",
        headers=_headers(),
        json={
            "name": "Lease reporter",
            "role": "reporter",
            "system_prompt": "Write a grounded report.",
            "model_profile_id": model["id"],
            "tool_allowlist": [],
            "budget_tokens": 20000,
            "timeout_seconds": 300,
            "max_concurrency": 1,
            "max_children": 0,
            "permission_mode": "read_only",
            "environment": "production",
        },
    ).json()
    case = client.post(
        "/api/v1/cases", json={"name": "Lease case", "scope": "Local", "environment": "production"}
    ).json()
    task = client.post(f"/api/v1/cases/{case['id']}/tasks", json={"goal": "Report"}).json()
    return str(case["id"]), str(task["id"]), str(agent["id"])


def _wait_status(client: TestClient, report_id: str, status: str) -> dict[str, object]:
    deadline = time.monotonic() + 5
    payload: dict[str, object] = {}
    while time.monotonic() < deadline:
        payload = client.get(f"/api/v1/workbench/reports/{report_id}").json()
        if payload["status"] == status:
            return payload
        time.sleep(0.02)
    raise AssertionError(f"report did not reach {status}: {payload}")


def _database_path(settings_store: SettingsStore) -> str:
    return str(settings_store.get_app().storage.sqlite_path)


def _lease_rows(settings_store: SettingsStore) -> list[sqlite3.Row]:
    with sqlite3.connect(_database_path(settings_store)) as connection:
        connection.row_factory = sqlite3.Row
        return list(connection.execute("SELECT * FROM report_leases").fetchall())


def test_a_live_lease_blocks_a_second_process_and_survives_its_start(
    settings_store: SettingsStore,
) -> None:
    blocking = BlockingReporterRunner()
    first = create_app(settings_store, report_runner_override=blocking)
    second_runner = RecordingReporterRunner()
    second = create_app(settings_store, report_runner_override=second_runner)

    with TestClient(first) as client:
        case_id, task_id, agent_id = _report_inputs(client)
        report_id = client.post(
            "/api/v1/workbench/reports",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "Owned report",
                "evidence_ids": [],
            },
        ).json()["id"]
        assert blocking.started.wait(timeout=5)
        _wait_status(client, report_id, "running")
        leases = _lease_rows(settings_store)
        assert len(leases) == 1
        assert leases[0]["attempt_no"] == 1

        # A second process starting up must not interrupt the first one's work.
        second_service = second.state.report_service
        second_service.start()
        assert second_runner.calls == 0
        assert client.get(f"/api/v1/workbench/reports/{report_id}").json()["status"] == "running"

        # Nor may it generate the same report if it is handed the id directly.
        second_service._run(report_id)
        assert second_runner.calls == 0
        assert client.get(f"/api/v1/workbench/reports/{report_id}").json()["status"] == "running"

        blocking.release.set()
        completed = _wait_status(client, report_id, "completed")
        assert completed["attempt_count"] == 1
        revisions = client.get(f"/api/v1/workbench/reports/{report_id}/revisions").json()
        assert len(revisions) == 1
        assert _lease_rows(settings_store) == []
    second.state.report_service.stop()


def test_an_expired_lease_is_taken_over_once_and_recorded(
    settings_store: SettingsStore,
) -> None:
    blocking = BlockingReporterRunner()
    first = create_app(settings_store, report_runner_override=blocking)
    takeover_runner = RecordingReporterRunner()
    second = create_app(settings_store, report_runner_override=takeover_runner)

    with TestClient(first) as client:
        case_id, task_id, agent_id = _report_inputs(client)
        report_id = client.post(
            "/api/v1/workbench/reports",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "Abandoned report",
                "evidence_ids": [],
            },
        ).json()["id"]
        assert blocking.started.wait(timeout=5)
        _wait_status(client, report_id, "running")

        # Simulate a process that died: its lease is in the past, the report row
        # is still running, and nobody will ever finish it.
        with sqlite3.connect(_database_path(settings_store)) as connection:
            connection.execute(
                "UPDATE report_leases SET expires_at = '2000-01-01T00:00:00.000000+00:00'"
            )

        # The takeover is what start()'s reclaim scan is for.
        second.state.report_service.start()
        deadline = time.monotonic() + 5
        while time.monotonic() < deadline:
            payload = client.get(f"/api/v1/workbench/reports/{report_id}").json()
            if payload["status"] == "completed":
                break
            time.sleep(0.02)
        assert takeover_runner.calls == 1
        completed = client.get(f"/api/v1/workbench/reports/{report_id}").json()
        assert completed["status"] == "completed"
        assert completed["attempt_count"] == 2

        event_types = {
            event.event_type
            for event in first.state.workbench_event_log.list_after(
                scope_kind="case", case_id=case_id, after_seq=0
            )
        }
        assert "report.lease_reclaimed" in event_types
        assert "report.completed" in event_types

        # A takeover also lands in the case's tamper-evident audit chain: who ran
        # the attempt is a fact about the case, not only a live-stream message.
        with sqlite3.connect(_database_path(settings_store)) as connection:
            connection.row_factory = sqlite3.Row
            reclaimed = connection.execute(
                "SELECT actor, payload_json FROM audit_events "
                "WHERE case_id = ? AND kind = 'report.lease_reclaimed'",
                (case_id,),
            ).fetchall()
        assert len(reclaimed) == 1
        payload = json.loads(str(reclaimed[0]["payload_json"]))
        assert payload["report_id"] == report_id
        assert payload["displaced_attempt"] == 1
        assert payload["reason"] in {"expired", "no_lease"}
        assert str(reclaimed[0]["actor"]).startswith("report_service:")
        verified = client.get(f"/api/v1/audit/cases/{case_id}/verify")
        assert verified.status_code == 200, verified.text
        assert verified.json()["ok"] is True
        assert verified.json()["event_count"] >= 1

        # The abandoned owner finally wakes up: it must not write a second version.
        blocking.release.set()
        deadline = time.monotonic() + 5
        while time.monotonic() < deadline:
            if any(
                event.event_type == "report.lease_lost"
                for event in first.state.workbench_event_log.list_after(
                    scope_kind="case", case_id=case_id, after_seq=0
                )
            ):
                break
            time.sleep(0.02)
        time.sleep(0.1)
        revisions = client.get(f"/api/v1/workbench/reports/{report_id}/revisions").json()
        assert len(revisions) == 1
        event_types = {
            event.event_type
            for event in first.state.workbench_event_log.list_after(
                scope_kind="case", case_id=case_id, after_seq=0
            )
        }
        assert "report.lease_lost" in event_types
    second.state.report_service.stop()


def test_the_claim_is_a_conditional_write_not_a_read_then_write(
    settings_store: SettingsStore,
) -> None:
    first = create_app(settings_store)
    second = create_app(settings_store)
    with TestClient(first):
        _report_inputs(TestClient(first))
        database_path = _database_path(settings_store)

        with sqlite3.connect(database_path) as connection:
            connection.row_factory = sqlite3.Row
            # One report row is enough: the lease table only needs the id.
            connection.execute(
                "INSERT INTO reports (id, schema_version, case_id, task_id, agent_profile_id, "
                "title, status, input_evidence_ids_json, created_at, updated_at) "
                "VALUES ('rpt_lease', '1.0', 'case_x', 'task_x', 'agent_x', 't', 'queued', "
                "'[]', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')"
            )
            previous, acquired = report_leases.claim(
                connection,
                report_id="rpt_lease",
                holder="host-a-1",
                attempt_no=1,
                acquired_at="2026-01-01T00:00:00.000000+00:00",
                expires_at="2026-01-01T00:10:00.000000+00:00",
            )
            assert acquired is True
            assert previous is None

            # A live lease cannot be replaced, no matter who asks.
            previous, acquired = report_leases.claim(
                connection,
                report_id="rpt_lease",
                holder="host-b-2",
                attempt_no=1,
                acquired_at="2026-01-01T00:05:00.000000+00:00",
                expires_at="2026-01-01T00:15:00.000000+00:00",
            )
            assert acquired is False
            assert previous is None
            assert report_leases.read(connection, "rpt_lease").holder == "host-a-1"

            # An expired lease is replaced, and the previous holder is reported
            # so the takeover can be recorded.
            previous, acquired = report_leases.claim(
                connection,
                report_id="rpt_lease",
                holder="host-b-2",
                attempt_no=2,
                acquired_at="2026-01-01T00:11:00.000000+00:00",
                expires_at="2026-01-01T00:21:00.000000+00:00",
            )
            assert acquired is True
            assert previous is not None and previous.holder == "host-a-1"
            # Only the owner may release it.
            assert (
                report_leases.release(connection, report_id="rpt_lease", holder="host-a-1") is False
            )
            assert (
                report_leases.release(connection, report_id="rpt_lease", holder="host-b-2") is True
            )
            connection.rollback()
    second.state.report_service.stop()
    first.state.report_service.stop()


def test_completing_a_report_another_process_owns_is_refused(
    settings_store: SettingsStore,
) -> None:
    """A stale owner must not overwrite the version the new owner wrote."""

    runner = RecordingReporterRunner()
    app = create_app(settings_store, report_runner_override=runner)
    with TestClient(app) as client:
        case_id, task_id, agent_id = _report_inputs(client)
        report_id = client.post(
            "/api/v1/workbench/reports",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "Contested report",
                "evidence_ids": [],
            },
        ).json()["id"]
        _wait_status(client, report_id, "completed")

    service = app.state.report_service
    with sqlite3.connect(_database_path(settings_store)) as connection:
        connection.execute(
            "INSERT INTO report_leases (report_id, schema_version, holder, attempt_no, "
            "acquired_at, renewed_at, expires_at) VALUES (?, '1.0', 'someone-else', 9, ?, ?, ?)",
            (report_id, "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z", "2030-01-01T00:00:00Z"),
        )

    report = service.get(report_id)
    with pytest.raises(ConflictError) as raised:
        service._complete(
            report=report,
            attempt_no=report.attempt_count,
            artifact_id=report.artifact_id or "",
            generation_mode=report.generation_mode or "model",
            started_monotonic=time.monotonic(),
        )
    assert raised.value.code == "report.lease_lost"

"""Phase 3C: workspace settings are honest about what the backend enforces."""

from __future__ import annotations

import json
from datetime import datetime
from pathlib import Path
from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore


def _client(settings_store: SettingsStore) -> TestClient:
    return TestClient(create_app(settings_store))


def _field(body: dict[str, object], name: str) -> dict[str, object]:
    fields = body["fields"]
    assert isinstance(fields, list)
    for entry in fields:
        if entry["field"] == name:
            return dict(entry)
    raise AssertionError(f"field {name} was not reported")


def test_defaults_are_reported_without_inventing_values(settings_store: SettingsStore) -> None:
    with _client(settings_store) as client:
        response = client.get("/api/v1/workbench/settings")

    assert response.status_code == 200, response.text
    body = response.json()
    assert body["environment"] == "production"
    assert body["revision"] == 0
    # Nothing was ever stated, so nothing is claimed.
    assert body["values"] == {}
    retention = _field(body, "retentionDays")
    assert retention["writable"] is True
    assert retention["value"] is None


def test_unsupported_fields_are_reported_with_a_reason_and_owner(
    settings_store: SettingsStore,
) -> None:
    with _client(settings_store) as client:
        body = client.get("/api/v1/workbench/settings").json()

    unsupported = {entry["field"]: entry for entry in body["fields"] if entry["writable"] is False}
    # The legacy Settings shape minus the one enforceable field.
    assert set(unsupported) == {
        "logLevel",
        "environment",
        "concurrency",
        "requireFlagConfirmation",
        "autoApproveReadonly",
        "redactSecrets",
    }
    for name, entry in unsupported.items():
        assert entry["reason"], name
    # Every field the backend cannot enforce must name who owns it instead.
    for name in ("environment", "concurrency", "requireFlagConfirmation", "autoApproveReadonly"):
        assert "unsupported" in str(unsupported[name]["reason"]) or unsupported[name]["owner"]
    # The log level is real but decided at startup, so its value is reported.
    assert unsupported["logLevel"]["value"] is not None
    assert unsupported["logLevel"]["owner"] is None


def test_writing_an_unsupported_field_is_refused_not_stored(
    settings_store: SettingsStore,
) -> None:
    with _client(settings_store) as client:
        response = client.put(
            "/api/v1/workbench/settings",
            headers={"Idempotency-Key": uuid4().hex},
            json={"expected_revision": 0, "values": {"autoApproveReadonly": True}},
        )
        after = client.get("/api/v1/workbench/settings").json()

    assert response.status_code == 400
    error = response.json()["error"]
    assert error["code"] == "settings.field_not_writable"
    # The refusal names the field and why, and nothing was persisted.
    assert "autoApproveReadonly" in error["message"]
    assert "unsupported" in error["message"]
    assert after["revision"] == 0
    assert after["values"] == {}


@pytest.mark.parametrize("bad", [0, 366, "seven", True])
def test_retention_is_validated(settings_store: SettingsStore, bad: object) -> None:
    with _client(settings_store) as client:
        response = client.put(
            "/api/v1/workbench/settings",
            headers={"Idempotency-Key": uuid4().hex},
            json={"expected_revision": 0, "values": {"retentionDays": bad}},
        )
        after = client.get("/api/v1/workbench/settings").json()

    assert response.status_code == 400, response.text
    assert after["revision"] == 0


def test_write_bumps_the_revision_and_keeps_history(
    settings_store: SettingsStore, tmp_path: Path
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        first = client.put(
            "/api/v1/workbench/settings",
            headers={"Idempotency-Key": uuid4().hex},
            json={"expected_revision": 0, "values": {"retentionDays": 7}},
        )
        second = client.put(
            "/api/v1/workbench/settings",
            headers={"Idempotency-Key": uuid4().hex},
            json={"expected_revision": 1, "values": {"retentionDays": 30}},
        )
        stale = client.put(
            "/api/v1/workbench/settings",
            headers={"Idempotency-Key": uuid4().hex},
            json={"expected_revision": 1, "values": {"retentionDays": 99}},
        )
        versions = client.get("/api/v1/workbench/settings/versions").json()

    # The workbench event feed is an SSE stream that never ends, so read the
    # recorded events the way any other consumer would: from the store.
    with app.state.database.connect() as connection:
        events = connection.execute(
            "SELECT scope_kind, payload_json FROM workbench_events"
            " WHERE event_type = 'settings.updated' ORDER BY seq"
        ).fetchall()

    assert first.status_code == 200, first.text
    assert first.json()["revision"] == 1
    assert first.json()["values"] == {"retentionDays": 7}
    assert second.json()["revision"] == 2
    assert second.json()["values"] == {"retentionDays": 30}
    # Optimistic concurrency: a stale writer cannot overwrite a newer revision.
    assert stale.status_code == 409
    assert stale.json()["error"]["code"] == "settings.revision_conflict"
    assert [entry["revision"] for entry in versions] == [2, 1]
    assert versions[0]["values"] == {"retentionDays": 30}
    assert versions[0]["actor"] == "local_operator"
    # One event per write, at global scope, carrying the revision transition.
    assert len(events) == 2
    assert events[0]["scope_kind"] == "global"
    latest = json.loads(str(events[1]["payload_json"]))
    assert latest["revision"] == 2
    assert latest["previous_revision"] == 1
    assert latest["changed_fields"] == "retentionDays"


def test_empty_write_is_refused(settings_store: SettingsStore) -> None:
    with _client(settings_store) as client:
        response = client.put(
            "/api/v1/workbench/settings",
            headers={"Idempotency-Key": uuid4().hex},
            json={"expected_revision": 0, "values": {}},
        )

    assert response.status_code == 400
    assert response.json()["error"]["code"] == "settings.values_empty"


def test_the_setting_is_enforced_and_not_merely_stored(
    settings_store: SettingsStore,
) -> None:
    """The proof that retention is a real setting: it moves a real reservation.

    `expires_at` on an idempotency record is computed from the enforced window, so
    changing the setting must move it.
    """

    app = create_app(settings_store)
    with TestClient(app) as client:
        before = client.post(
            "/api/v1/workbench/projects",
            headers={"Idempotency-Key": uuid4().hex},
            json={"name": "Before", "description": "d", "environment": "production"},
        )
        assert before.status_code == 201, before.text
        written = client.put(
            "/api/v1/workbench/settings",
            headers={"Idempotency-Key": uuid4().hex},
            json={"expected_revision": 0, "values": {"retentionDays": 3}},
        )
        assert written.status_code == 200, written.text
        after = client.post(
            "/api/v1/workbench/projects",
            headers={"Idempotency-Key": uuid4().hex},
            json={"name": "After", "description": "d", "environment": "production"},
        )
        assert after.status_code == 201, after.text

    database = app.state.database
    with database.connect() as connection:
        rows = connection.execute(
            "SELECT created_at, expires_at FROM idempotency_records"
            " WHERE route = '/api/v1/workbench/projects' ORDER BY created_at"
        ).fetchall()

    assert len(rows) == 2
    spans = [
        (
            datetime.fromisoformat(str(row["expires_at"]))
            - datetime.fromisoformat(str(row["created_at"]))
        )
        for row in rows
    ]
    # Unset keeps the built-in 25-hour grace; a stated value is used as days.
    hours = [span.total_seconds() / 3600 for span in spans]
    assert 25 <= hours[0] < 26
    assert 72 <= hours[1] < 73


def test_settings_are_per_environment(settings_store: SettingsStore) -> None:
    with _client(settings_store) as client:
        production = client.put(
            "/api/v1/workbench/settings",
            headers={"Idempotency-Key": uuid4().hex},
            params={"environment": "production"},
            json={"expected_revision": 0, "values": {"retentionDays": 5}},
        )
        test_env = client.get("/api/v1/workbench/settings", params={"environment": "test"}).json()
        invalid = client.get("/api/v1/workbench/settings", params={"environment": "staging"})

    assert production.json()["revision"] == 1
    # One environment's settings must never leak into another's.
    assert test_env["revision"] == 0
    assert test_env["values"] == {}
    assert invalid.status_code == 422

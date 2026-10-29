import json
import sqlite3
from hashlib import sha256
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.storage.audit import AuditRepository
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.migrations import MigrationRunner

_MIGRATIONS_PATH = Path(__file__).resolve().parents[1] / "migrations"


def _audit_repository(
    settings_store: SettingsStore,
) -> tuple[AuditRepository, CaseRepository, SqliteDatabase]:
    database = SqliteDatabase.from_settings(settings_store.get_storage())
    MigrationRunner(database, _MIGRATIONS_PATH).apply_pending()
    return AuditRepository(database), CaseRepository(database), database


def test_audit_chain_appends_and_verifies(settings_store: SettingsStore) -> None:
    audit, cases, _ = _audit_repository(settings_store)
    case = cases.create(name="Audit", scope="CTF sample")

    first = audit.append(
        case_id=case.id,
        kind="case.first",
        actor="test",
        payload={"step": 1},
    )
    second = audit.append(
        case_id=case.id,
        kind="case.second",
        actor="test",
        payload={"step": 2},
    )
    verification = audit.verify(case.id)

    assert first.seq == 1
    assert first.prev_hash is None
    assert second.seq == 2
    assert second.prev_hash == first.event_hash
    assert verification.ok is True
    assert verification.event_count == 2
    assert verification.last_hash == second.event_hash


def test_audit_triggers_reject_update_and_delete(settings_store: SettingsStore) -> None:
    audit, cases, database = _audit_repository(settings_store)
    case = cases.create(name="Immutable", scope="CTF sample")
    audit.append(
        case_id=case.id,
        kind="case.created",
        actor="test",
        payload={"case_id": case.id},
    )

    with database.connect() as connection:
        with pytest.raises(sqlite3.DatabaseError):
            connection.execute(
                "UPDATE audit_events SET kind = 'changed' WHERE case_id = ?",
                (case.id,),
            )
        with pytest.raises(sqlite3.DatabaseError):
            connection.execute(
                "DELETE FROM audit_events WHERE case_id = ?",
                (case.id,),
            )


def test_audit_verification_detects_payload_tampering(
    settings_store: SettingsStore,
) -> None:
    audit, cases, database = _audit_repository(settings_store)
    case = cases.create(name="Tamper", scope="CTF sample")
    audit.append(
        case_id=case.id,
        kind="case.created",
        actor="test",
        payload={"safe": True},
    )
    with database.connect() as connection:
        connection.execute("DROP TRIGGER audit_events_reject_update")
        connection.execute(
            "UPDATE audit_events SET payload_json = '{\"safe\":false}' WHERE case_id = ?",
            (case.id,),
        )

    verification = audit.verify(case.id)

    assert verification.ok is False
    assert verification.first_bad_seq == 1
    assert verification.reason == "payload_hash_mismatch"


def test_audit_api_verifies_and_exports_bundle(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    storage = settings_store.get_storage()

    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "Export", "scope": "CTF sample"},
        ).json()
        verified = client.get(f"/api/v1/audit/cases/{case['id']}/verify")
        exported = client.post(f"/api/v1/audit/cases/{case['id']}/exports")

    assert verified.status_code == 200
    assert verified.json()["ok"] is True
    assert verified.json()["event_count"] == 1
    assert exported.status_code == 201
    export_body = exported.json()
    assert export_body["verification"]["ok"] is True
    export_directory = storage.data_root / export_body["relative_path"]
    events_path = export_directory / "events.jsonl"
    verify_path = export_directory / "verify-report.json"
    manifest_path = export_directory / "manifest.json"
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    assert manifest["case_id"] == case["id"]
    assert manifest["files"]["events.jsonl"] == sha256(events_path.read_bytes()).hexdigest()
    assert manifest["files"]["verify-report.json"] == sha256(verify_path.read_bytes()).hexdigest()
    assert len(events_path.read_text(encoding="utf-8").splitlines()) == 1
    assert export_body["manifest_sha256"] == sha256(manifest_path.read_bytes()).hexdigest()

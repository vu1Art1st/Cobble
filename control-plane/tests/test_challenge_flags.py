"""Phase 3C: the flag ledger is read from Cobble core, never re-owned."""

from __future__ import annotations

import json
import sqlite3
from collections.abc import Iterator
from pathlib import Path
from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.components.challenge_flags import ChallengeFlagService
from cobble.core.client import CoreProjectChallengeClient
from cobble.errors import StorageError
from cobble.settings import SettingsStore


def _ledger_stub_body(ledger: dict[str, object]) -> str:
    return "echo " + json.dumps(json.dumps(ledger)) + "\n"


def _service(
    settings_store: SettingsStore, core: CoreProjectChallengeClient
) -> ChallengeFlagService:
    from cobble.storage.database import SqliteDatabase
    from cobble.storage.migrations import MigrationRunner
    from cobble.storage.projects import ProjectChallengeRepository

    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    MigrationRunner(database, storage.migrations_path).apply_pending()
    return ChallengeFlagService(core=core, challenges=ProjectChallengeRepository(database))


def _one_candidate(*, derivations: object = None) -> dict[str, object]:
    if derivations is None:
        derivations = [
            {
                "id": 3,
                "challenge_id": "chal_1",
                "candidate_id": 9,
                "fact_id": 7,
                "intent_id": 2,
                "artifact_id": "art_1",
                "mode": "python_script",
                "script_sha256": "aa",
                "input_sha256": "bb",
                "output_sha256": "cc",
                "status": "verified",
                "detail": "replayed",
            }
        ]
    return {
        "challenge_id": "chal_1",
        "candidates": [
            {
                "id": 9,
                "challenge_id": "chal_1",
                "source_fact_id": 7,
                "flag": "flag{heap_notes}",
                "body": "derived",
                "status": "persisted",
                "direct_verified": False,
                "derivations": derivations,
            }
        ],
        "submissions": [],
    }


def _stub_core(tmp_path: Path, ledger: dict[str, object]) -> CoreProjectChallengeClient:
    path = tmp_path / "cobble-ledger-stub.sh"
    path.write_text("#!/bin/sh\n" + _ledger_stub_body(ledger), encoding="utf-8")
    path.chmod(0o755)
    return CoreProjectChallengeClient(binary=path, db_path=tmp_path / "core.db")


def _known_challenge(settings_store: SettingsStore) -> str:
    """Create a core-backed Challenge so the projection resolves the id."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        project = client.post(
            "/api/v1/workbench/projects",
            headers={"Idempotency-Key": uuid4().hex},
            json={"name": "Flags", "description": "d", "environment": "production"},
        ).json()
        challenge = client.post(
            "/api/v1/workbench/challenges",
            headers={"Idempotency-Key": uuid4().hex},
            json={
                "project_id": project["id"],
                "source": "local",
                "title": "Heap notes",
                "category": "pwn",
                "description": "d",
                "flag_format": "flag{...}",
                "submission_policy": {},
            },
        ).json()
    return str(challenge["id"])


def test_ledger_is_typed_and_survives_the_wire(
    settings_store: SettingsStore, tmp_path: Path
) -> None:
    challenge_id = _known_challenge(settings_store)
    ledger = _one_candidate()
    ledger["challenge_id"] = challenge_id
    candidates = ledger["candidates"]
    assert isinstance(candidates, list)
    candidates[0]["challenge_id"] = challenge_id
    service = _service(settings_store, _stub_core(tmp_path, ledger))

    detail = service.ledger(challenge_id)

    assert detail.challenge_id == challenge_id
    assert len(detail.candidates) == 1
    candidate = detail.candidates[0]
    assert candidate.flag == "flag{heap_notes}"
    assert candidate.direct_verified is False
    assert candidate.derivations[0].status == "verified"
    assert candidate.derivations[0].artifact_id == "art_1"
    assert detail.submissions == ()


def _complete_candidate(**overrides: object) -> dict[str, object]:
    candidate: dict[str, object] = {
        "id": 1,
        "challenge_id": "c",
        "source_fact_id": 7,
        "flag": "flag{x}",
        "body": "b",
        "status": "persisted",
        "direct_verified": False,
        "derivations": [],
    }
    candidate.update(overrides)
    return candidate


def _without(key: str) -> dict[str, object]:
    candidate = _complete_candidate()
    del candidate[key]
    return candidate


@pytest.mark.parametrize(
    ("ledger", "message"),
    [
        ({"challenge_id": "c", "submissions": []}, "candidate list"),
        ({"challenge_id": "c", "candidates": []}, "submission list"),
        (
            {"challenge_id": "c", "candidates": [_without("challenge_id")], "submissions": []},
            "omitted a string field",
        ),
        (
            {
                "challenge_id": "c",
                "candidates": [_complete_candidate(id="one")],
                "submissions": [],
            },
            "omitted an integer field",
        ),
        (
            {
                "challenge_id": "c",
                "candidates": [_complete_candidate(direct_verified="yes")],
                "submissions": [],
            },
            "omitted a boolean field",
        ),
        (
            {
                "challenge_id": "c",
                "candidates": [_without("derivations")],
                "submissions": [],
            },
            "without derivations",
        ),
    ],
)
def test_malformed_core_payloads_are_refused(
    settings_store: SettingsStore,
    tmp_path: Path,
    ledger: dict[str, object],
    message: str,
) -> None:
    challenge_id = _known_challenge(settings_store)
    ledger["challenge_id"] = challenge_id
    service = _service(settings_store, _stub_core(tmp_path, ledger))

    with pytest.raises(StorageError, match=message):
        service.ledger(challenge_id)


def test_unknown_challenge_is_refused_before_core_is_called(
    settings_store: SettingsStore, tmp_path: Path
) -> None:
    # A core that would answer must never be reached for an unknown Challenge.
    service = _service(settings_store, _stub_core(tmp_path, _one_candidate()))

    with pytest.raises(Exception) as error:
        service.ledger("chal_missing")

    assert "not found" in str(error.value).lower()


def test_a_candidate_without_derivations_is_not_an_error(
    settings_store: SettingsStore, tmp_path: Path
) -> None:
    challenge_id = _known_challenge(settings_store)
    ledger = _one_candidate(derivations=[])
    ledger["challenge_id"] = challenge_id
    candidates = ledger["candidates"]
    assert isinstance(candidates, list)
    candidates[0]["challenge_id"] = challenge_id
    service = _service(settings_store, _stub_core(tmp_path, ledger))

    detail = service.ledger(challenge_id)

    # Core returns [] for an ungrounded candidate; the projection keeps it empty.
    assert detail.candidates[0].derivations == ()


@pytest.fixture
def core_challenge(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> Iterator[tuple[str, Path]]:
    """A real core-backed Challenge plus its core database path."""

    del core_binary
    app = create_app(settings_store)
    with TestClient(app) as client:
        project = client.post(
            "/api/v1/workbench/projects",
            headers={"Idempotency-Key": uuid4().hex},
            json={"name": "Real core", "description": "d", "environment": "production"},
        ).json()
        challenge = client.post(
            "/api/v1/workbench/challenges",
            headers={"Idempotency-Key": uuid4().hex},
            json={
                "project_id": project["id"],
                "source": "local",
                "title": "Real heap notes",
                "category": "pwn",
                "description": "d",
                "flag_format": "flag{...}",
                "submission_policy": {},
            },
        ).json()
        yield str(challenge["id"]), core_database


def test_ledger_reads_the_real_core_database(
    settings_store: SettingsStore, core_challenge: tuple[str, Path]
) -> None:
    """End to end through the real core binary: BFF -> cobble wb-candidates -> DB."""

    challenge_id, core_db = core_challenge
    with sqlite3.connect(core_db) as connection:
        connection.execute(
            """
            INSERT INTO flag_candidates
                (challenge_id, source_fact_id, flag, body, status, direct_verified,
                 created_at, updated_at)
            VALUES (?, 7, 'flag{real_core}', 'derived by the worker', 'persisted', 1, 0, 0)
            """,
            (challenge_id,),
        )
        candidate_id = int(connection.execute("SELECT last_insert_rowid()").fetchone()[0])
        connection.execute(
            """
            INSERT INTO flag_derivations
                (challenge_id, candidate_id, fact_id, intent_id, artifact_id, mode,
                 script_sha256, input_sha256, output_sha256, status, detail,
                 created_at, updated_at)
            VALUES (?, ?, 7, 1, 'art_real', 'python_script', 'a', 'b', 'c',
                    'verified', 'replayed', 0, 0)
            """,
            (challenge_id, candidate_id),
        )
        connection.execute(
            """
            INSERT INTO submissions (challenge_id, flag, status, score, created_at)
            VALUES (?, 'flag{real_core}', 'accepted', 300, 0)
            """,
            (challenge_id,),
        )
        connection.commit()

    app = create_app(settings_store)
    with TestClient(app) as client:
        response = client.get(f"/api/v1/challenges/{challenge_id}/candidates")

    assert response.status_code == 200, response.text
    body = response.json()
    assert body["challenge_id"] == challenge_id
    assert len(body["candidates"]) == 1
    assert body["candidates"][0]["flag"] == "flag{real_core}"
    assert body["candidates"][0]["direct_verified"] is True
    assert body["candidates"][0]["derivations"][0]["status"] == "verified"
    assert body["submissions"][0]["status"] == "accepted"
    assert body["submissions"][0]["score"] == 300


def test_api_refuses_an_unknown_challenge(settings_store: SettingsStore, core_binary: Path) -> None:
    del core_binary
    app = create_app(settings_store)
    with TestClient(app) as client:
        response = client.get("/api/v1/challenges/chal_missing/candidates")

    assert response.status_code == 404

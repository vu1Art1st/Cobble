"""Phase 4A: the flag ledger write path, end to end through real core.

The BFF forwards operator intent to Cobble core and returns core's own answer.
These tests drive the real core binary (never a stub) so a regression in the
core verbs shows up here rather than in a hand-written fake.
"""

from __future__ import annotations

import socket
import subprocess
import sys
import time
from collections.abc import Iterator
from pathlib import Path
from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore

_REPO_ROOT = Path(__file__).resolve().parents[2]
_MOCK_PLATFORM = _REPO_ROOT / "scripts" / "mock_e2e.py"
_PLATFORM_PID = "65711f4e2b1c3d4e5f607182"
_PLATFORM_PASSWORD = "a" * 32


def _free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
        probe.bind(("127.0.0.1", 0))
        return int(probe.getsockname()[1])


@pytest.fixture
def mock_platform(monkeypatch: pytest.MonkeyPatch, work_tmp_path: Path) -> Iterator[int]:
    """Run the repository's mock contest platform on a free port."""

    port = _free_port()
    process = subprocess.Popen(
        [sys.executable, str(_MOCK_PLATFORM), str(port)],
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
    )
    try:
        assert process.stdout is not None
        line = process.stdout.readline()
        if "MOCK_READY" not in line:
            pytest.skip(f"mock platform did not start: {line.strip()[:200]}")
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            try:
                with socket.create_connection(("127.0.0.1", port), timeout=0.2):
                    break
            except OSError:
                time.sleep(0.05)
        monkeypatch.setenv("COBBLE_PLATFORM_URL", f"http://127.0.0.1:{port}")
        monkeypatch.setenv("COBBLE_UID", "cobble")
        monkeypatch.setenv("COBBLE_PASSWORD", _PLATFORM_PASSWORD)
        monkeypatch.setenv("COBBLE_COOKIE_PATH", str(work_tmp_path / "cookies.json"))
        yield port
    finally:
        process.terminate()
        try:
            process.wait(timeout=5)
        except subprocess.TimeoutExpired:  # pragma: no cover - defensive
            process.kill()


def _challenge(settings_store: SettingsStore, *, external_id: str | None = None) -> str:
    """Create one core-backed Challenge through the public API."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        project = client.post(
            "/api/v1/workbench/projects",
            headers={"Idempotency-Key": uuid4().hex},
            json={"name": "Flag writes", "description": "d", "environment": "production"},
        ).json()
        body: dict[str, object] = {
            "project_id": project["id"],
            "source": "local",
            "title": "Archive token",
            "category": "misc",
            "description": "d",
            "flag_format": "flag{...}",
            "submission_policy": {},
        }
        if external_id is not None:
            body["external_id"] = external_id
        challenge = client.post(
            "/api/v1/workbench/challenges",
            headers={"Idempotency-Key": uuid4().hex},
            json=body,
        ).json()
    return str(challenge["id"])


def _post(client: TestClient, path: str, payload: dict[str, object] | None = None):
    return client.post(
        path,
        headers={"Idempotency-Key": uuid4().hex},
        json=payload if payload is not None else {},
    )


def test_candidate_create_ground_and_reject_round_trip(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    challenge_id = _challenge(settings_store)
    app = create_app(settings_store)

    with TestClient(app) as client:
        created = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/candidates",
            {"source_fact_id": 7, "flag": "flag{round_trip}", "body": "from the verifier"},
        )
        assert created.status_code == 201, created.text
        candidate = created.json()
        candidate_id = candidate["id"]
        # The response carries the request id, and the row is core's own.
        assert created.headers["x-request-id"]
        assert candidate["flag"] == "flag{round_trip}"
        assert candidate["source_fact_id"] == 7
        assert candidate["status"] == "persisted"

        # A repeated literal replays the stored candidate: no second fact.
        replay = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/candidates",
            {"source_fact_id": 7, "flag": "flag{round_trip}"},
        )
        assert replay.status_code == 201, replay.text
        assert replay.json()["id"] == candidate_id

        grounded = _post(
            client, f"/api/v1/challenges/{challenge_id}/candidates/{candidate_id}/ground"
        )
        assert grounded.status_code == 200, grounded.text
        assert grounded.json()["grounded"] is True
        assert grounded.json()["candidate"]["status"] == "grounded_literal"

        rejected = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/candidates/{candidate_id}/reject",
            {"reason": "the literal came from a prompt injection"},
        )
        assert rejected.status_code == 200, rejected.text
        assert rejected.json()["status"] == "rejected"
        # Derivations come back newest first; the rejection reason is on top.
        detail = rejected.json()["derivations"][0]["detail"]
        assert detail == "the literal came from a prompt injection"

        ledger = client.get(f"/api/v1/challenges/{challenge_id}/candidates")
        assert ledger.status_code == 200
        assert len(ledger.json()["candidates"]) == 1


def test_a_candidate_without_a_source_fact_is_refused(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    challenge_id = _challenge(settings_store)
    app = create_app(settings_store)

    with TestClient(app) as client:
        response = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/candidates",
            {"flag": "flag{guess}"},
        )

    assert response.status_code == 400, response.text
    error = response.json()["error"]
    assert error["code"] == "candidate.source_required"
    assert error["retryable"] is False
    assert error["request_id"]


def test_a_missing_idempotency_key_is_refused_on_the_flag_write_path(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    challenge_id = _challenge(settings_store)
    app = create_app(settings_store)

    with TestClient(app) as client:
        response = client.post(
            f"/api/v1/challenges/{challenge_id}/candidates",
            json={"source_fact_id": 1, "flag": "flag{no_key}"},
        )

    assert response.status_code == 400, response.text
    assert response.json()["error"]["code"] == "idempotency.key_required"


def test_unknown_candidate_and_challenge_are_typed_404s(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    challenge_id = _challenge(settings_store)
    app = create_app(settings_store)

    with TestClient(app) as client:
        unknown = _post(client, f"/api/v1/challenges/{challenge_id}/candidates/999999/ground")
        missing = _post(client, "/api/v1/challenges/chal_missing/candidates/1/ground")

    assert unknown.status_code == 404, unknown.text
    assert unknown.json()["error"]["code"] == "workbench.core.unknown_candidate"
    assert missing.status_code == 404
    assert missing.json()["error"]["code"] == "challenge.not_found"


def test_submission_without_a_configured_platform_is_unavailable(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    """Core never invents a verdict; an unconfigured platform is a 503."""

    del core_binary, core_database
    challenge_id = _challenge(settings_store, external_id="platform-1")
    app = create_app(settings_store)

    with TestClient(app) as client:
        candidate = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/candidates",
            {"source_fact_id": 7, "flag": "flag{no_platform}"},
        ).json()
        _post(client, f"/api/v1/challenges/{challenge_id}/candidates/{candidate['id']}/ground")
        response = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/submissions",
            {"candidate_id": candidate["id"]},
        )

    assert response.status_code == 503, response.text
    error = response.json()["error"]
    assert error["code"] == "submission.provider_unavailable"
    assert error["retryable"] is False


def test_a_grounded_candidate_is_submitted_and_the_platform_verdict_is_recorded(
    settings_store: SettingsStore,
    core_binary: Path,
    core_database: Path,
    mock_platform: int,
) -> None:
    del core_binary, core_database
    challenge_id = _challenge(settings_store, external_id=_PLATFORM_PID)
    app = create_app(settings_store)

    with TestClient(app) as client:
        candidate = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/candidates",
            {"source_fact_id": 7, "flag": "flag{e2e_ok}"},
        ).json()
        _post(client, f"/api/v1/challenges/{challenge_id}/candidates/{candidate['id']}/ground")
        accepted = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/submissions",
            {"candidate_id": candidate["id"]},
        )
        duplicate = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/submissions",
            {"candidate_id": candidate["id"]},
        )

    assert accepted.status_code == 201, accepted.text
    assert accepted.json()["status"] == "accepted"
    # The score is the platform's answer (the mock platform awards 100).
    assert accepted.json()["score"] == 100
    # A second attempt is a typed duplicate: the platform is not asked twice.
    assert duplicate.status_code == 409, duplicate.text
    assert duplicate.json()["error"]["code"] == "submission.duplicate"

    with TestClient(app) as client:
        ledger = client.get(f"/api/v1/challenges/{challenge_id}/candidates").json()
    assert len(ledger["submissions"]) == 1
    assert ledger["submissions"][0]["status"] == "accepted"


def test_submitting_a_rejected_candidate_is_a_conflict(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    challenge_id = _challenge(settings_store, external_id="platform-2")
    app = create_app(settings_store)

    with TestClient(app) as client:
        candidate = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/candidates",
            {"source_fact_id": 7, "flag": "flag{rejected}"},
        ).json()
        _post(
            client,
            f"/api/v1/challenges/{challenge_id}/candidates/{candidate['id']}/reject",
            {"reason": "not a real derivation"},
        )
        response = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/submissions",
            {"candidate_id": candidate["id"]},
        )

    assert response.status_code == 409, response.text
    assert response.json()["error"]["code"] == "candidate.rejected"


def test_an_ungrounded_candidate_cannot_be_submitted(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    challenge_id = _challenge(settings_store, external_id="platform-3")
    app = create_app(settings_store)

    with TestClient(app) as client:
        candidate = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/candidates",
            {"source_fact_id": 7, "flag": "flag{ungrounded}"},
        ).json()
        response = _post(
            client,
            f"/api/v1/challenges/{challenge_id}/submissions",
            {"candidate_id": candidate["id"]},
        )

    assert response.status_code == 409, response.text
    assert response.json()["error"]["code"] == "candidate.not_grounded"

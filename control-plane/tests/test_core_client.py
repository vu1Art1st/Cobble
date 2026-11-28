"""Tests for the Cobble core Project/Challenge client (Phase 3A)."""

from __future__ import annotations

import json
import os
import stat
from pathlib import Path

import pytest

from cobble.core.client import CoreProjectChallengeClient
from cobble.errors import (
    ConflictError,
    InvalidRequestError,
    ResourceNotFoundError,
    StorageError,
)

REPO_ROOT = Path(__file__).resolve().parents[2]
CORE_BINARY = REPO_ROOT / "bin" / "cobble"


def write_stub(tmp_path: Path, body: str) -> Path:
    path = tmp_path / "cobble-stub.sh"
    path.write_text("#!/bin/sh\n" + body, encoding="utf-8")
    path.chmod(path.stat().st_mode | stat.S_IEXEC | stat.S_IXGRP | stat.S_IXOTH)
    return path


def client_for(tmp_path: Path, body: str) -> CoreProjectChallengeClient:
    return CoreProjectChallengeClient(
        binary=write_stub(tmp_path, body), db_path=tmp_path / "core.db"
    )


def test_status_parses_counts(tmp_path: Path) -> None:
    stub = write_stub(
        tmp_path, """echo '{"environment":"production","counts":{"projects":2,"challenges":3}}'\n"""
    )
    client = CoreProjectChallengeClient(binary=stub, db_path=tmp_path / "core.db")
    assert client.status("production") == {"projects": 2, "challenges": 3}


def test_status_rejects_non_integer_counts(tmp_path: Path) -> None:
    client = client_for(tmp_path, """echo '{"counts":{"projects":"two"}}'\n""")
    with pytest.raises(StorageError, match="non-integer count"):
        client.status("production")


def test_status_requires_counts_object(tmp_path: Path) -> None:
    client = client_for(tmp_path, """echo '{"environment":"production"}'\n""")
    with pytest.raises(StorageError, match="projection counts"):
        client.status("production")


@pytest.mark.parametrize(
    ("code", "expected"),
    [
        ("source_hash_conflict", ConflictError),
        ("identity_conflict", ConflictError),
        ("unknown_project", ResourceNotFoundError),
        ("unknown_challenge", ResourceNotFoundError),
        ("revision_conflict", ConflictError),
        ("invalid_input", InvalidRequestError),
    ],
)
def test_core_error_codes_map_onto_bff_errors(
    tmp_path: Path, code: str, expected: type[Exception]
) -> None:
    envelope = json.dumps({"error": {"code": code, "message": "rejected"}})
    client = client_for(tmp_path, f"echo '{envelope}' >&2\nexit 1\n")
    with pytest.raises(expected) as caught:
        client.status("production")
    assert code in str(getattr(caught.value, "code", ""))


def test_unknown_core_code_becomes_storage_error(tmp_path: Path) -> None:
    envelope = json.dumps({"error": {"code": "mystery", "message": "unknown"}})
    client = client_for(tmp_path, f"echo '{envelope}' >&2\nexit 1\n")
    with pytest.raises(StorageError):
        client.status("production")


def test_non_json_stderr_becomes_storage_error(tmp_path: Path) -> None:
    client = client_for(tmp_path, "echo 'boom' >&2\nexit 3\n")
    with pytest.raises(StorageError, match="exited with status 3"):
        client.status("production")


def test_malformed_stdout_becomes_storage_error(tmp_path: Path) -> None:
    client = client_for(tmp_path, "echo 'not json'\n")
    with pytest.raises(StorageError, match="malformed JSON"):
        client.status("production")


def test_missing_binary_is_reported(tmp_path: Path) -> None:
    client = CoreProjectChallengeClient(binary=tmp_path / "absent", db_path=tmp_path / "core.db")
    with pytest.raises(StorageError, match="binary not found"):
        client.status("production")


def test_import_writes_payload_to_file_and_removes_it(tmp_path: Path) -> None:
    snapshot = tmp_path / "payload.json"
    body = (
        "while [ $# -gt 0 ]; do\n"
        '  if [ "$1" = "--file" ]; then cp "$2" ' + str(snapshot) + "; fi\n"
        "  shift\n"
        "done\n"
        'echo \'{"created":2,"replayed":0}\'\n'
    )
    client = client_for(tmp_path, body)
    result = client.import_payload("production", {"project": {"id": "prj_x"}})

    assert result == {"created": 2, "replayed": 0}
    assert json.loads(snapshot.read_text(encoding="utf-8")) == {"project": {"id": "prj_x"}}


@pytest.mark.skipif(
    not (CORE_BINARY.exists() and os.access(CORE_BINARY, os.X_OK)),
    reason="bin/cobble is not built; run ./start.sh build",
)
def test_real_core_project_challenge_roundtrip(tmp_path: Path) -> None:
    client = CoreProjectChallengeClient(binary=CORE_BINARY, db_path=tmp_path / "core.db")
    bundle: dict[str, object] = {
        "project": {
            "id": "prj_client1",
            "name": "Client Project",
            "environment": "production",
            "source": "import",
            "source_id": "bundle-client-1",
            "revision": 1,
        },
        "challenge": {
            "id": "chal_client1",
            "project_id": "prj_client1",
            "environment": "production",
            "source": "import",
            "title": "Client challenge",
            "status": "active",
            "source_id": "chal-client-1",
            "revision": 1,
        },
    }
    first = client.import_payload("production", bundle)
    assert first["created"] == 2
    assert first["replayed"] == 0

    second = client.import_payload("production", bundle)
    assert second["created"] == 0
    assert second["replayed"] == 2

    assert client.status("production") == {
        "projects": 1,
        "challenges": 1,
        "attachments": 0,
        "case_scopes": 0,
    }

    export = client.export("production")
    rebuilt = client.rebuild("production", export)
    assert rebuilt["before"] == rebuilt["after"]
    assert rebuilt["created"] == 2

    conflicting = json.loads(json.dumps(bundle))
    project = conflicting["project"]
    assert isinstance(project, dict)
    project["name"] = "Client Project Renamed"
    with pytest.raises(ConflictError):
        client.import_payload("production", conflicting)
    assert client.status("production")["projects"] == 1


def test_apply_sends_operation_envelope(tmp_path: Path) -> None:
    snapshot = tmp_path / "ops.json"
    body = (
        "while [ $# -gt 0 ]; do\n"
        '  if [ "$1" = "--file" ]; then cp "$2" ' + str(snapshot) + "; fi\n"
        "  shift\n"
        "done\n"
        'echo \'{"environment":"production","results":[]}\'\n'
    )
    client = client_for(tmp_path, body)
    payload = {"operations": [{"op": "project.create", "project": {"name": "x"}}]}
    assert client.apply("production", payload["operations"]) == {
        "environment": "production",
        "results": [],
    }
    assert json.loads(snapshot.read_text(encoding="utf-8")) == payload


@pytest.mark.skipif(
    not (CORE_BINARY.exists() and os.access(CORE_BINARY, os.X_OK)),
    reason="bin/cobble is not built; run ./start.sh build",
)
def test_real_core_write_protocol_and_revision_conflict(tmp_path: Path) -> None:
    client = CoreProjectChallengeClient(binary=CORE_BINARY, db_path=tmp_path / "core.db")

    created = client.apply(
        "production",
        [{"op": "project.create", "project": {"name": "Protocol", "environment": "production"}}],
    )
    results = created["results"]
    assert isinstance(results, list)
    first = results[0]
    assert isinstance(first, dict)
    project_id = first["project_id"]
    assert isinstance(project_id, str)
    assert project_id.startswith("prj_")
    assert first["revision"] == 1

    updated = client.apply(
        "production",
        [
            {
                "op": "project.update",
                "id": project_id,
                "expected_revision": 1,
                "project_patch": {"name": "Protocol v2"},
            }
        ],
    )
    updated_results = updated["results"]
    assert isinstance(updated_results, list)
    assert updated_results[0]["revision"] == 2  # type: ignore[index]

    with pytest.raises(ConflictError):
        client.apply(
            "production",
            [
                {
                    "op": "project.update",
                    "id": project_id,
                    "expected_revision": 1,
                    "project_patch": {"name": "stale"},
                }
            ],
        )

    archived = client.apply(
        "production", [{"op": "project.archive", "id": project_id, "expected_revision": 2}]
    )
    archived_results = archived["results"]
    assert isinstance(archived_results, list)
    assert archived_results[0]["revision"] == 3  # type: ignore[index]

    export = client.export("production")
    projects = export["projects"]
    assert isinstance(projects, list)
    assert projects[0]["status"] == "archived"  # type: ignore[index]


def test_events_parses_the_cursor_and_rejects_malformed_payloads(tmp_path: Path) -> None:
    body = (
        'echo \'{"environment":"production","events":['
        '{"seq":3,"event_id":"evt_a","type":"project.created",'
        '"payload":{"revision":1}}],"next":3}\'\n'
    )
    client = client_for(tmp_path, body)
    events, next_cursor = client.events("production")
    assert next_cursor == 3
    assert events[0]["event_id"] == "evt_a"

    malformed_events = client_for(
        tmp_path,
        """echo '{"events":[{"seq":1},"nope"],"next":1}'\n""",
    )
    with pytest.raises(StorageError, match="malformed event list"):
        malformed_events.events("production")

    malformed_cursor = client_for(tmp_path, """echo '{"events":[],"next":"3"}'\n""")
    with pytest.raises(StorageError, match="malformed event cursor"):
        malformed_cursor.events("production")


def test_events_passes_the_since_and_limit_flags(tmp_path: Path) -> None:
    snapshot = tmp_path / "argv.txt"
    body = 'printf "%s\\n" "$@" > ' + str(snapshot) + '\necho \'{"events":[],"next":7}\'\n'
    client = client_for(tmp_path, body)
    assert client.events("test", after_seq=7, limit=25) == ([], 7)
    argv = snapshot.read_text(encoding="utf-8").split()
    assert argv[-1] == "25"
    assert "--limit" in argv and "--since" in argv
    assert argv[argv.index("--since") + 1] == "7"


@pytest.mark.skipif(
    not (CORE_BINARY.exists() and os.access(CORE_BINARY, os.X_OK)),
    reason="bin/cobble is not built; run ./start.sh build",
)
def test_real_core_events_are_nested_objects(tmp_path: Path) -> None:
    client = CoreProjectChallengeClient(binary=CORE_BINARY, db_path=tmp_path / "core.db")
    client.apply(
        "production",
        [{"op": "project.create", "project": {"name": "Events", "environment": "production"}}],
    )
    events, next_cursor = client.events("production")
    assert [event["type"] for event in events] == ["project.created"]
    payload = events[0]["payload"]
    assert isinstance(payload, dict)
    assert payload["status"] == "active"
    assert payload["revision"] == 1
    assert next_cursor == events[0]["seq"]

    again, same_cursor = client.events("production", after_seq=next_cursor)
    assert again == []
    assert same_cursor == next_cursor

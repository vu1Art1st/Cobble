"""Tests for the Cobble core secret client (Phase 3B)."""

from __future__ import annotations

import json
import os
import stat
from pathlib import Path

import pytest

from cobble.core.secrets import CoreSecretClient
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


def client_for(tmp_path: Path, body: str) -> CoreSecretClient:
    return CoreSecretClient(binary=write_stub(tmp_path, body), db_path=tmp_path / "core.db")


def core_client(tmp_path: Path, lines: list[str]) -> CoreSecretClient:
    return CoreSecretClient(
        binary=write_stub(tmp_path, "\n".join(lines) + "\n"), db_path=tmp_path / "core.db"
    )


def responding_client(
    tmp_path: Path, payload: object, *, capture: bool = False
) -> tuple[CoreSecretClient, Path, Path]:
    """Build a stub that prints one JSON payload, optionally recording the call.

    Returns the client, the captured argv file and the captured value-file mode.
    """

    response = tmp_path / "response.json"
    response.write_text(json.dumps(payload), encoding="utf-8")
    argv_path = tmp_path / "argv.txt"
    mode_path = tmp_path / "mode.txt"
    lines: list[str] = []
    if capture:
        lines += [
            'previous=""',
            'for token in "$@"; do',
            f'  printf "%s\\n" "$token" >> {argv_path}',
            '  if [ "$previous" = "--value-file" ]; then',
            f'    stat -c "%a" "$token" > {mode_path}',
            f'    cp "$token" {tmp_path / "captured.txt"}',
            "  fi",
            '  previous="$token"',
            "done",
        ]
    lines.append(f"cat {response}")
    return core_client(tmp_path, lines), argv_path, mode_path


def test_set_sends_the_value_through_a_private_file(tmp_path: Path) -> None:
    """The value must not appear in argv, and the file must be 0600 while it lives."""

    client, argv_path, mode_path = responding_client(
        tmp_path,
        {
            "name": "platform.api_key",
            "hint": "h",
            "scope": "platform",
            "status": "active",
            "current_version": 1,
            "key_fingerprint": "abcd",
            "created_at": "t0",
            "updated_at": "t1",
        },
        capture=True,
    )
    record = client.set_secret("platform.api_key", "do-not-log-me", hint="h")

    assert record.current_version == 1
    assert record.key_fingerprint == "abcd"
    argv = argv_path.read_text(encoding="utf-8")
    assert "do-not-log-me" not in argv
    assert "--value-file" in argv
    assert mode_path.read_text(encoding="utf-8").strip() == "600"
    assert (tmp_path / "captured.txt").read_text(encoding="utf-8") == "do-not-log-me"
    value_file = Path(argv.splitlines()[argv.splitlines().index("--value-file") + 1])
    assert not value_file.exists(), "the temporary value file must be removed"


def test_rotate_omits_scope_but_keeps_the_name(tmp_path: Path) -> None:
    snapshot = tmp_path / "argv.txt"
    body = (
        'for token in "$@"; do printf "%s\\n" "$token"; done > ' + str(snapshot) + "\n"
        'echo \'{"name":"n","hint":"","scope":"platform","status":"active",'
        '"current_version":2,"key_fingerprint":"k"}\'\n'
    )
    client = client_for(tmp_path, body)
    assert client.rotate_secret("n", "v").current_version == 2
    argv = snapshot.read_text(encoding="utf-8")
    assert "secret-rotate" in argv
    assert "--scope" not in argv


def test_get_returns_only_the_value(tmp_path: Path) -> None:
    client = client_for(
        tmp_path,
        """echo '{"name":"n","current_version":1,"key_fingerprint":"k","value":"top"}\'\n""",
    )
    assert client.get_secret("n") == "top"


def test_get_rejects_a_response_without_a_value(tmp_path: Path) -> None:
    client = client_for(tmp_path, """echo '{"name":"n","current_version":1}'\n""")
    with pytest.raises(StorageError, match="no value"):
        client.get_secret("n")


def test_list_and_check_parse_metadata_and_health(tmp_path: Path) -> None:
    listing, _, _ = responding_client(
        tmp_path,
        {
            "key_fingerprint": "fp",
            "secrets": [
                {
                    "name": "a",
                    "hint": "h",
                    "scope": "mcp",
                    "status": "active",
                    "current_version": 3,
                    "key_fingerprint": "fp",
                    "health": "ok",
                }
            ],
        },
    )
    fingerprint, secrets = listing.list_secrets()
    assert fingerprint == "fp"
    assert secrets[0].name == "a"
    assert secrets[0].scope == "mcp"
    assert secrets[0].current_version == 3
    assert secrets[0].health == "ok"

    health, _, _ = responding_client(
        tmp_path, {"key_fingerprint": "fp", "health": {"a": "ok", "b": "unreadable"}}
    )
    assert health.check_secrets() == ("fp", {"a": "ok", "b": "unreadable"})


def test_malformed_metadata_is_rejected(tmp_path: Path) -> None:
    client, _, _ = responding_client(
        tmp_path, {"key_fingerprint": "fp", "secrets": [{"name": "a", "current_version": "one"}]}
    )
    with pytest.raises(StorageError, match="malformed secret version"):
        client.list_secrets()

    broken, _, _ = responding_client(tmp_path, {"key_fingerprint": "fp"})
    with pytest.raises(StorageError, match="malformed secret list"):
        broken.list_secrets()


def test_delete_and_rollback_flags(tmp_path: Path) -> None:
    snapshot = tmp_path / "argv.txt"
    body = (
        'for token in "$@"; do printf "%s\\n" "$token"; done > ' + str(snapshot) + "\n"
        'echo \'{"name":"n","hint":"","scope":"platform","status":"active",'
        '"current_version":1,"key_fingerprint":"k"}\'\n'
    )
    client = client_for(tmp_path, body)
    client.delete_secret("n", force=True)
    assert "--force" in snapshot.read_text(encoding="utf-8")

    client.rollback_secret("n", 2)
    argv = snapshot.read_text(encoding="utf-8")
    assert "--version" in argv
    with pytest.raises(InvalidRequestError, match="positive integer"):
        client.rollback_secret("n", 0)


def test_references_round_trip(tmp_path: Path) -> None:
    snapshot = tmp_path / "argv.txt"
    body = (
        'for token in "$@"; do printf "%s\\n" "$token"; done > ' + str(snapshot) + "\n"
        """echo '{"name":"n","referenced_by":["configuration:cfg_1"]}'\n"""
    )
    client = client_for(tmp_path, body)
    client.add_reference("n", owner_kind="configuration", owner_id="cfg_1")
    argv = snapshot.read_text(encoding="utf-8")
    assert "--action" in argv and "add" in argv and "configuration" in argv
    assert client.references("n") == ("configuration:cfg_1",)


@pytest.mark.parametrize(
    ("code", "expected"),
    [
        ("unknown_secret", ResourceNotFoundError),
        ("secret_referenced", ConflictError),
        ("master_key_invalid", StorageError),
        ("secret_unreadable", StorageError),
        ("invalid_input", InvalidRequestError),
    ],
)
def test_core_error_codes_map_to_bff_errors(
    tmp_path: Path, code: str, expected: type[Exception]
) -> None:
    client = client_for(
        tmp_path,
        f"""echo '{{"error":{{"code":"{code}","message":"boom"}}}}' >&2; exit 1\n""",
    )
    with pytest.raises(expected):
        client.list_secrets()


def test_errors_never_echo_the_value(tmp_path: Path) -> None:
    """A failing call must not put the value into the message or the hint."""

    client = client_for(
        tmp_path,
        """echo '{"error":{"code":"master_key_invalid","message":"bad key"}}' >&2; exit 1\n""",
    )
    try:
        client.set_secret("n", "value-that-must-not-leak")
    except StorageError as error:
        assert "value-that-must-not-leak" not in error.message
        assert "value-that-must-not-leak" not in (error.hint or "")
    else:  # pragma: no cover - the stub always fails
        raise AssertionError("expected a StorageError")


@pytest.mark.skipif(
    not (CORE_BINARY.exists() and os.access(CORE_BINARY, os.X_OK)),
    reason="bin/cobble is not built; run ./start.sh build",
)
def test_real_core_secret_lifecycle(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("COBBLE_MASTER_KEY_FILE", str(tmp_path / "master.key"))
    client = CoreSecretClient(binary=CORE_BINARY, db_path=tmp_path / "core.db")

    record = client.set_secret("platform.api_key", "first-value", hint="first 4: firs")
    assert record.current_version == 1
    assert client.get_secret("platform.api_key") == "first-value"

    fingerprint, secrets = client.list_secrets()
    assert fingerprint == record.key_fingerprint
    assert [entry.name for entry in secrets] == ["platform.api_key"]

    client.rotate_secret("platform.api_key", "second-value")
    assert client.get_secret("platform.api_key") == "second-value"
    client.rollback_secret("platform.api_key", 1)
    assert client.get_secret("platform.api_key") == "first-value"

    client.add_reference("platform.api_key", owner_kind="configuration", owner_id="cfg_1")
    assert client.references("platform.api_key") == ("configuration:cfg_1",)
    with pytest.raises(ConflictError) as refusal:
        client.delete_secret("platform.api_key")
    assert "configuration:cfg_1" in refusal.value.message

    client.remove_reference("platform.api_key", owner_kind="configuration", owner_id="cfg_1")
    client.delete_secret("platform.api_key")
    with pytest.raises(ResourceNotFoundError):
        client.get_secret("platform.api_key")

    # No value reached the database or the key file.
    blob = (tmp_path / "core.db").read_bytes() + (tmp_path / "master.key").read_bytes()
    assert b"first-value" not in blob
    assert b"second-value" not in blob

    health_client = CoreSecretClient(binary=CORE_BINARY, db_path=tmp_path / "health.db")
    health_client.set_secret("mcp.api_key", "third-value")
    fingerprint, health = health_client.check_secrets()
    assert health == {"mcp.api_key": "ok"}
    assert len(fingerprint) == 16
    assert json.dumps(health).find("third-value") == -1

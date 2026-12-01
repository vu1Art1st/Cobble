"""Phase 4B: MCP tools walk pending -> approved and then really execute.

Every test here runs the real core binary against a real stdio MCP server
(`tests/fixtures/mcp_stdio_server.py`), so a regression in `internal/mcp` or in the
core verb shows up as a broken workbench call rather than a mock mismatch.
"""

from __future__ import annotations

import json
import sqlite3
import sys
from pathlib import Path
from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore


def _database_path(settings_store: SettingsStore) -> str:
    return str(settings_store.get_app().storage.sqlite_path)


_FIXTURE = Path(__file__).resolve().parent / "fixtures" / "mcp_stdio_server.py"
_PYTHON = sys.executable


def _headers(**extra: str) -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex, **extra}


def _mcp_server(
    client: TestClient,
    *,
    command: list[str] | None = None,
    environment: str = "production",
) -> str:
    response = client.post(
        "/api/v1/workbench/mcp-servers",
        headers=_headers(),
        json={
            "name": "Fixture MCP",
            "transport": "stdio",
            "command": command or [_PYTHON, str(_FIXTURE)],
            "timeout_seconds": 20,
            "environment": environment,
            "enabled": True,
        },
    )
    assert response.status_code in (200, 201), response.text
    return str(response.json()["id"])


def _discover(client: TestClient, server_id: str) -> None:
    response = client.post(
        f"/api/v1/workbench/mcp-servers/{server_id}/discover", headers=_headers()
    )
    assert response.status_code == 200, response.text
    body = response.json()
    assert body["valid"] is True, body


def _definition(client: TestClient, server_id: str) -> dict[str, object]:
    listed = client.get(
        "/api/v1/tool-definitions", params={"source": "mcp", "server_id": server_id}
    )
    assert listed.status_code == 200, listed.text
    definitions = listed.json()["tool_definitions"]
    assert len(definitions) == 1, definitions
    detail = client.get(f"/api/v1/workbench/mcp-tools/{definitions[0]['id']}")
    assert detail.status_code == 200, detail.text
    payload = detail.json()
    return {"definition": payload["definition"], "etag": payload["etag"]}


def _case_and_task(client: TestClient) -> tuple[str, str]:
    case = client.post(
        "/api/v1/cases", json={"name": "MCP case", "scope": "Local", "environment": "production"}
    ).json()
    task = client.post(f"/api/v1/cases/{case['id']}/tasks", json={"goal": "Use MCP"}).json()
    return str(case["id"]), str(task["id"])


def _call(
    client: TestClient,
    *,
    case_id: str,
    task_id: str,
    definition_id: str,
    tool_name: str = "echo",
    arguments: dict[str, object] | None = None,
) -> dict[str, object]:
    response = client.post(
        "/api/v1/workbench/mcp-tool-calls",
        headers=_headers(),
        json={
            "case_id": case_id,
            "task_id": task_id,
            "definition_id": definition_id,
            "tool_name": tool_name,
            "arguments": {"text": "hello"} if arguments is None else arguments,
        },
    )
    assert response.status_code == 200, response.text
    return response.json()


def _decide(
    client: TestClient, definition_id: str, *, decision: str, etag: str | None, reason: str = ""
) -> object:
    headers = _headers()
    if etag is not None:
        headers["If-Match"] = etag
    return client.post(
        f"/api/v1/workbench/mcp-tools/{definition_id}/decision",
        headers=headers,
        json={"decision": decision, "reason": reason},
    )


def test_discovered_tool_is_pending_until_a_reviewer_approves_it(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        server_id = _mcp_server(client)
        _discover(client, server_id)
        found = _definition(client, server_id)
        definition = found["definition"]
        assert definition["allowlist_status"] == "pending"
        assert definition["execution_allowed"] is False
        definition_id = str(definition["id"])

        case_id, task_id = _case_and_task(client)

        # Discovery never grants execution: the call is refused with a reason.
        refused = client.post(
            "/api/v1/workbench/mcp-tool-calls",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "definition_id": definition_id,
                "tool_name": "echo",
                "arguments": {"text": "hello"},
            },
        )
        assert refused.status_code == 409, refused.text
        assert refused.json()["error"]["code"] == "mcp_tool.not_approved"

        approved = _decide(client, definition_id, decision="approved", etag=found["etag"])
        assert approved.status_code == 200, approved.text
        body = approved.json()
        assert body["changed"] is True
        assert body["definition"]["allowlist_status"] == "approved"
        assert body["definition"]["execution_allowed"] is True
        assert body["definition"]["approved_by"] == "local_reviewer"

        result = _call(client, case_id=case_id, task_id=task_id, definition_id=definition_id)
        assert result["ok"] is True, result
        assert result["summary"] == "echo:hello"
        assert result["tool"] == "mcp"
        # The run is a first-class tool run, with the reviewed schema recorded.
        run = client.get(f"/api/v1/tool-runs/{result['run_id']}")
        assert run.status_code == 200, run.text
        assert run.json()["status"] == "completed"

        events = {
            event.event_type
            for event in app.state.workbench_event_log.list_after(scope_kind="global", after_seq=0)
        }
        assert "mcp_tool.approved" in events


def test_a_rejected_tool_cannot_execute_and_needs_a_reason(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        server_id = _mcp_server(client)
        _discover(client, server_id)
        found = _definition(client, server_id)
        definition_id = str(found["definition"]["id"])
        case_id, task_id = _case_and_task(client)

        missing_reason = _decide(client, definition_id, decision="rejected", etag=found["etag"])
        assert missing_reason.status_code == 400, missing_reason.text
        assert missing_reason.json()["error"]["code"] == "mcp_tool.reason_required"

        rejected = _decide(
            client,
            definition_id,
            decision="rejected",
            etag=found["etag"],
            reason="its schema accepts arbitrary paths",
        )
        assert rejected.status_code == 200, rejected.text
        assert rejected.json()["definition"]["allowlist_status"] == "rejected"
        assert rejected.json()["definition"]["rejection_reason"] == (
            "its schema accepts arbitrary paths"
        )

        refused = client.post(
            "/api/v1/workbench/mcp-tool-calls",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "definition_id": definition_id,
                "tool_name": "echo",
                "arguments": {"text": "hello"},
            },
        )
        assert refused.status_code == 409, refused.text
        assert refused.json()["error"]["code"] == "mcp_tool.rejected"


def test_the_decision_is_bound_to_the_schema_by_if_match(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        server_id = _mcp_server(client)
        _discover(client, server_id)
        found = _definition(client, server_id)
        definition_id = str(found["definition"]["id"])

        missing = _decide(client, definition_id, decision="approved", etag=None)
        assert missing.status_code == 400, missing.text
        assert missing.json()["error"]["code"] == "mcp_tool.if_match_required"

        stale = _decide(client, definition_id, decision="approved", etag='"mtool-stale"')
        assert stale.status_code == 409, stale.text
        assert stale.json()["error"]["code"] == "mcp_tool.revision_mismatch"

        first = _decide(client, definition_id, decision="approved", etag=found["etag"])
        assert first.status_code == 200, first.text
        # Repeating the same decision is an idempotent no-op.
        again = _decide(client, definition_id, decision="approved", etag=first.json()["etag"])
        assert again.status_code == 200, again.text
        assert again.json()["changed"] is False
        # Reversing it is a conflict, not a quiet flip.
        flip = _decide(client, definition_id, decision="rejected", etag=found["etag"], reason="no")
        assert flip.status_code == 409, flip.text
        assert flip.json()["error"]["code"] == "mcp_tool.already_decided"


def test_a_changed_schema_sends_the_tool_back_to_pending(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        server_id = _mcp_server(client)
        _discover(client, server_id)
        found = _definition(client, server_id)
        definition_id = str(found["definition"]["id"])
        approved = _decide(client, definition_id, decision="approved", etag=found["etag"])
        assert approved.status_code == 200, approved.text

        # Simulate a server that changed the reviewed schema between discoveries.
        database = settings_store.get_app().storage.sqlite_path
        with sqlite3.connect(database) as connection:
            connection.execute(
                "UPDATE mcp_tool_definitions SET schema_sha256 = ? WHERE id = ?",
                ("0" * 64, definition_id),
            )

        _discover(client, server_id)
        after = _definition(client, server_id)["definition"]
        assert after["allowlist_status"] == "pending"
        assert after["execution_allowed"] is False
        assert after["approved_by"] is None


def test_arguments_and_tool_identity_are_bound_to_the_approved_schema(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        server_id = _mcp_server(client)
        _discover(client, server_id)
        found = _definition(client, server_id)
        definition_id = str(found["definition"]["id"])
        case_id, task_id = _case_and_task(client)
        _decide(client, definition_id, decision="approved", etag=found["etag"])

        # Arguments outside the reviewed schema never reach the server.
        invalid = _call(
            client,
            case_id=case_id,
            task_id=task_id,
            definition_id=definition_id,
            arguments={"text": ""},
        )
        assert invalid["ok"] is False
        assert invalid["error"]["code"] == "mcp_tool.arguments_invalid"

        unknown_argument = _call(
            client,
            case_id=case_id,
            task_id=task_id,
            definition_id=definition_id,
            arguments={"text": "ok", "extra": "nope"},
        )
        assert unknown_argument["ok"] is False
        assert unknown_argument["error"]["code"] == "mcp_tool.arguments_invalid"

        mismatch = _call(
            client,
            case_id=case_id,
            task_id=task_id,
            definition_id=definition_id,
            tool_name="rm_rf",
        )
        assert mismatch["ok"] is False
        assert mismatch["error"]["code"] == "mcp_tool.identity_mismatch"


def test_an_unreachable_peer_is_a_stable_code_not_a_hang(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        server_id = _mcp_server(client)
        _discover(client, server_id)
        found = _definition(client, server_id)
        definition_id = str(found["definition"]["id"])
        case_id, task_id = _case_and_task(client)
        _decide(client, definition_id, decision="approved", etag=found["etag"])

        # Discovery proved the server works. Now it stops answering: the call must
        # fail fast with a typed, retryable-looking code instead of hanging.
        database = settings_store.get_app().storage.sqlite_path
        with sqlite3.connect(database) as connection:
            connection.execute(
                "UPDATE configuration_resources SET config_json = ? WHERE id = ?",
                ('{"transport":"stdio","command":["/bin/false"],"timeout_seconds":20}', server_id),
            )

        result = _call(client, case_id=case_id, task_id=task_id, definition_id=definition_id)
        assert result["ok"] is False, result
        assert result["error"]["code"] == "mcp.unreachable"
        assert result["error"]["message"]
        # The failure is a persisted run with the raw peer output kept.
        run = client.get(f"/api/v1/tool-runs/{result['run_id']}")
        assert run.status_code == 200, run.text
        assert run.json()["status"] == "failed"


def test_an_incompatible_protocol_is_reported_as_such(
    settings_store: SettingsStore,
    core_binary: Path,
    core_database: Path,
    work_tmp_path: Path,
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        server_id = _mcp_server(client)
        _discover(client, server_id)
        found = _definition(client, server_id)
        definition_id = str(found["definition"]["id"])
        case_id, task_id = _case_and_task(client)
        _decide(client, definition_id, decision="approved", etag=found["etag"])

        # Point the approved definition at a server speaking another revision.
        database = settings_store.get_app().storage.sqlite_path
        with sqlite3.connect(database) as connection:
            connection.execute(
                "UPDATE configuration_resources SET config_json = ? WHERE id = ?",
                (
                    json.dumps(
                        {
                            "transport": "stdio",
                            "command": [_PYTHON, str(_FIXTURE)],
                            "timeout_seconds": 20,
                        }
                    ),
                    server_id,
                ),
            )
        # The old-protocol server is a different fixture invocation, delivered
        # through the environment the server config cannot express: bump the
        # definition's server command to a wrapper that sets the variable.
        wrapper = work_tmp_path / "old_protocol_server.sh"
        wrapper.write_text(
            f"#!/bin/sh\nexport MCP_FIXTURE_PROTOCOL=1999-01-01\nexec '{_PYTHON}' '{_FIXTURE}'\n",
            encoding="utf-8",
        )
        wrapper.chmod(0o755)
        with sqlite3.connect(database) as connection:
            connection.execute(
                "UPDATE configuration_resources SET config_json = ? WHERE id = ?",
                (
                    json.dumps(
                        {"transport": "stdio", "command": [str(wrapper)], "timeout_seconds": 20}
                    ),
                    server_id,
                ),
            )

        result = _call(client, case_id=case_id, task_id=task_id, definition_id=definition_id)
        assert result["ok"] is False, result
        assert result["error"]["code"] == "mcp.protocol_incompatible"
        assert "protocol" in result["error"]["message"].lower()


def test_a_decision_is_recorded_in_the_global_audit_chain(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        server_id = _mcp_server(client)
        _discover(client, server_id)
        found = _definition(client, server_id)
        definition_id = str(found["definition"]["id"])
        approved = client.post(
            f"/api/v1/workbench/mcp-tools/{definition_id}/decision",
            headers={"If-Match": str(found["etag"]), "Idempotency-Key": "audit-1"},
            json={"decision": "approved", "reason": "reviewed the schema"},
        )
        assert approved.status_code == 200, approved.text
        # A second server contributes a second pending definition, so the reject
        # path is audited too: approval is one-way until the schema changes.
        other_server = _mcp_server(client)
        _discover(client, other_server)
        other = _definition(client, other_server)
        rejected = client.post(
            f"/api/v1/workbench/mcp-tools/{other['definition']['id']}/decision",
            headers={"If-Match": str(other["etag"]), "Idempotency-Key": "audit-2"},
            json={"decision": "rejected", "reason": "not this one"},
        )
        assert rejected.status_code == 200, rejected.text
        assert (
            client.get(f"/api/v1/workbench/mcp-tools/{definition_id}").json()["definition"][
                "allowlist_status"
            ]
            == "approved"
        )
        chain = client.get("/api/v1/audit/global")

    assert chain.status_code == 200, chain.text
    body = chain.json()
    assert body["verification"]["ok"] is True
    kinds = [item["kind"] for item in body["events"]]
    assert kinds == ["mcp_tool.approved", "mcp_tool.rejected"]
    first = body["events"][0]
    assert first["payload"]["definition_id"] == definition_id
    assert first["payload"]["tool_name"] == "echo"
    assert first["actor"] == "local_reviewer"
    # A chain that can be edited is not an audit trail.
    with sqlite3.connect(_database_path(settings_store)) as connection:
        with pytest.raises(sqlite3.DatabaseError):
            connection.execute("UPDATE audit_global_events SET kind = 'tampered'")
        with pytest.raises(sqlite3.DatabaseError):
            connection.execute("DELETE FROM audit_global_events")


def test_both_mcp_mutations_require_an_idempotency_key(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        server_id = _mcp_server(client)
        _discover(client, server_id)
        found = _definition(client, server_id)
        definition_id = str(found["definition"]["id"])
        case_id, task_id = _case_and_task(client)

        undecided = client.post(
            f"/api/v1/workbench/mcp-tools/{definition_id}/decision",
            headers={"If-Match": str(found["etag"])},
            json={"decision": "approved"},
        )
        uncalled = client.post(
            "/api/v1/workbench/mcp-tool-calls",
            json={
                "case_id": case_id,
                "task_id": task_id,
                "definition_id": definition_id,
                "tool_name": "echo",
                "arguments": {"text": "hello"},
            },
        )
        # Nothing was written by either refusal.
        still_pending = _definition(client, server_id)["definition"]

    for response in (undecided, uncalled):
        assert response.status_code == 400, response.text
        assert response.json()["error"]["code"] == "idempotency.key_required"
    assert still_pending["allowlist_status"] == "pending"

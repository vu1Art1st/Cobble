"""Legacy BFF MCP configuration -> core agent_mcp_servers migration tests."""

from __future__ import annotations

import json
import sqlite3
from pathlib import Path
from typing import Any

import httpx
import pytest

from cobble.legacy_mcp_migrate import migrate


def _legacy_db(path: Path, rows: list[dict[str, Any]]) -> Path:
    connection = sqlite3.connect(path)
    connection.execute(
        """
        CREATE TABLE configuration_resources (
            id TEXT PRIMARY KEY, kind TEXT, name TEXT, scope TEXT, project_id TEXT,
            environment TEXT, enabled INTEGER, config_json TEXT, secret_refs_json TEXT
        )
        """
    )
    for row in rows:
        connection.execute(
            "INSERT INTO configuration_resources VALUES (?, 'mcp_server', ?, 'global', NULL, ?, ?, ?, ?)",
            (
                row["id"],
                row["name"],
                row.get("environment", "production"),
                row.get("enabled", 1),
                json.dumps(row["config"]),
                json.dumps(row.get("secrets", {})),
            ),
        )
    connection.commit()
    connection.close()
    return path


class FakeCore:
    def __init__(self, existing_servers: set[str], secrets: set[str]) -> None:
        self.servers: dict[str, dict[str, Any]] = {name: {"name": name} for name in existing_servers}
        self.secrets = secrets
        self.calls: list[tuple[str, str, Any]] = []

    def handler(self, request: httpx.Request) -> httpx.Response:
        self.calls.append((request.method, request.url.path, None))
        if request.method == "GET" and request.url.path == "/api/v1/agent/mcp/servers":
            return httpx.Response(200, json={"servers": list(self.servers.values())})
        if request.method == "GET" and request.url.path == "/api/v1/agent/secrets":
            return httpx.Response(200, json={"secrets": [{"name": name} for name in sorted(self.secrets)]})
        if request.method == "POST" and request.url.path == "/api/v1/agent/mcp/servers":
            payload = json.loads(request.content)
            self.calls[-1] = ("POST", request.url.path, payload)
            if payload["name"] in self.servers:
                return httpx.Response(409, json={"error": {"code": "agent.mcp_server_exists"}})
            self.servers[payload["name"]] = payload
            return httpx.Response(201, json={"server": payload})
        if request.method == "DELETE" and request.url.path.startswith("/api/v1/agent/mcp/servers/"):
            name = request.url.path.rsplit("/", 1)[-1]
            self.servers.pop(name, None)
            return httpx.Response(200, json={"deleted": True})
        return httpx.Response(404, json={"error": {"code": "not_found"}})

    def client(self) -> httpx.Client:
        return httpx.Client(
            base_url="http://core.test",
            transport=httpx.MockTransport(self.handler),
            trust_env=False,
        )


def _rows() -> list[dict[str, Any]]:
    return [
        {
            "id": "res_stdio",
            "name": "Local Tools",
            "config": {
                "transport": "stdio",
                "command": ["node", "server.js", "--stdio"],
                "timeout_seconds": 45,
            },
            "enabled": 1,
            "secrets": {
                "environment": {
                    "API_TOKEN": {"name": "configuration.res_stdio.environment.API_TOKEN", "hint": "xxxx", "version": 1}
                }
            },
        },
        {
            "id": "res_http",
            "name": "Remote MCP",
            "config": {"transport": "http", "url": "https://mcp.example.test/rpc", "timeout_seconds": 900},
            "enabled": 0,
            "secrets": {
                "headers": {
                    "Authorization": {"name": "configuration.res_http.headers.Authorization", "hint": "xxxx", "version": 1}
                }
            },
        },
    ]


def test_dry_run_plans_without_writing(work_tmp_path: Path) -> None:
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", _rows())
    core = FakeCore(
        existing_servers=set(),
        secrets={"configuration.res_stdio.environment.API_TOKEN", "configuration.res_http.headers.Authorization"},
    )
    report = migrate(
        control_plane_db=db, core_url="http://core.test", apply=False, client=core.client()
    )
    assert report["ok"] is True
    assert report["dry_run"] is True
    assert report["legacy_rows"] == 2
    assert len(report["planned"]) == 2
    assert report["created"] == []
    assert core.servers == {}
    assert not any(method == "POST" for method, _, _ in core.calls)


def test_apply_maps_transports_and_secret_references(work_tmp_path: Path) -> None:
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", _rows())
    core = FakeCore(
        existing_servers=set(),
        secrets={"configuration.res_stdio.environment.API_TOKEN", "configuration.res_http.headers.Authorization"},
    )
    with core.client() as client:
        report = migrate(control_plane_db=db, core_url="http://core.test", apply=True, client=client)
    assert report["ok"] is True
    assert len(report["created"]) == 2
    created = {item["name"]: item for item in core.servers.values()}
    assert "local_tools" in created
    stdio = created["local_tools"]
    assert stdio["transport"] == "stdio"
    assert stdio["command"] == "node"
    assert stdio["args"] == ["server.js", "--stdio"]
    assert stdio["timeout_seconds"] == 45
    assert stdio["env"] == {"API_TOKEN": "secret:configuration.res_stdio.environment.API_TOKEN"}
    assert "headers" not in stdio
    assert stdio["enabled"] is True
    http = created["remote_mcp"]
    assert http["transport"] == "http"
    assert http["url"] == "https://mcp.example.test/rpc"
    assert http["timeout_seconds"] == 600  # clamped to the core limit
    assert http["headers"] == {"Authorization": "secret:configuration.res_http.headers.Authorization"}
    assert http["enabled"] is False
    # The report never contains a plaintext credential or secret name.
    serialized = json.dumps(report)
    assert "secret:configuration" not in serialized
    assert "configuration.res_" not in serialized
    assert "hint" not in serialized


def test_migration_is_idempotent_and_skips_existing(work_tmp_path: Path) -> None:
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", _rows())
    core = FakeCore(
        existing_servers={"local_tools"},
        secrets={"configuration.res_stdio.environment.API_TOKEN", "configuration.res_http.headers.Authorization"},
    )
    with core.client() as client:
        first = migrate(control_plane_db=db, core_url="http://core.test", apply=True, client=client)
        second = migrate(control_plane_db=db, core_url="http://core.test", apply=True, client=client)
    assert first["ok"] is True
    assert [item["name"] for item in first["created"]] == ["remote_mcp"]
    assert any(item["name"] == "local_tools" for item in first["skipped"])
    assert second["ok"] is True
    assert second["created"] == []
    assert any(item["name"] == "remote_mcp" for item in second["skipped"])
    post_calls = [call for call in core.calls if call[0] == "POST"]
    assert len(post_calls) == 1


def test_missing_secret_and_invalid_transport_are_reported(work_tmp_path: Path) -> None:
    rows = _rows() + [
        {
            "id": "res_bad",
            "name": "Bad Transport",
            "config": {"transport": "websocket", "url": "ws://x"},
        },
        {
            "id": "res_missing",
            "name": "Missing Secret",
            "config": {"transport": "stdio", "command": ["echo"]},
            "secrets": {
                "environment": {"TOKEN": {"name": "configuration.res_missing.environment.TOKEN", "hint": "", "version": 1}}
            },
        },
    ]
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", rows)
    core = FakeCore(
        existing_servers=set(),
        secrets={"configuration.res_stdio.environment.API_TOKEN", "configuration.res_http.headers.Authorization"},
    )
    with core.client() as client:
        report = migrate(control_plane_db=db, core_url="http://core.test", apply=True, client=client)
    assert report["ok"] is False
    reasons = {(item["name"], item["reason"]) for item in report["failures"]}
    assert ("Bad Transport", "unsupported_transport") in reasons
    assert ("Missing Secret", "missing_secret") in reasons
    # The valid rows still migrate; failures do not abort the batch.
    assert {item["name"] for item in report["created"]} == {"local_tools", "remote_mcp"}
    assert all(server["name"] not in {"res_missing", "res_bad"} for server in core.servers.values())


def test_name_normalisation_and_environment_collision(work_tmp_path: Path) -> None:
    rows = [
        {"id": "a", "name": "My Server!", "environment": "production", "config": {"transport": "http", "url": "https://a.test"}},
        {"id": "b", "name": "My Server!", "environment": "test", "config": {"transport": "http", "url": "https://b.test"}},
        {"id": "c", "name": "my_server", "environment": "production", "config": {"transport": "http", "url": "https://c.test"}},
    ]
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", rows)
    core = FakeCore(existing_servers=set(), secrets=set())
    with core.client() as client:
        report = migrate(control_plane_db=db, core_url="http://core.test", apply=True, client=client)
    names = [item["name"] for item in report["created"]]
    assert set(names) == {"my_server", "my_server_test", "my_server_2"}
    assert report["ok"] is True


def test_rollback_report_deletes_only_created(work_tmp_path: Path) -> None:
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", _rows())
    core = FakeCore(
        existing_servers={"keep_me"},
        secrets={"configuration.res_stdio.environment.API_TOKEN", "configuration.res_http.headers.Authorization"},
    )
    with core.client() as client:
        report = migrate(control_plane_db=db, core_url="http://core.test", apply=True, client=client)
    report_path = work_tmp_path / "report.json"
    report_path.write_text(json.dumps(report), encoding="utf-8")
    with core.client() as client:
        rolled_back = migrate(
            control_plane_db=db,
            core_url="http://core.test",
            apply=True,
            client=client,
            rollback_report=report_path,
        )
    assert rolled_back["ok"] is True
    assert set(rolled_back["deleted"]) == {"local_tools", "remote_mcp"}
    assert set(core.servers) == {"keep_me"}

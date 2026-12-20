"""Legacy BFF ModelProfile -> core agent_model_profiles migration tests."""

from __future__ import annotations

import json
import sqlite3
from pathlib import Path
from typing import Any

import httpx

from cobble.legacy_model_migrate import migrate


def _legacy_db(path: Path, rows: list[dict[str, Any]]) -> Path:
    connection = sqlite3.connect(path)
    connection.execute(
        """
        CREATE TABLE configuration_resources (
            id TEXT PRIMARY KEY, kind TEXT, name TEXT, scope TEXT, project_id TEXT,
            environment TEXT, enabled INTEGER, is_default INTEGER,
            config_json TEXT, secret_refs_json TEXT
        )
        """
    )
    for row in rows:
        connection.execute(
            "INSERT INTO configuration_resources VALUES (?, 'model_profile', ?, 'global', NULL, ?, ?, ?, ?, ?)",
            (
                row["id"],
                row["name"],
                row.get("environment", "production"),
                row.get("enabled", 1),
                row.get("is_default", 0),
                json.dumps(row["config"]),
                json.dumps(row.get("secrets", {})),
            ),
        )
    connection.commit()
    connection.close()
    return path


class FakeCore:
    def __init__(self, existing_ids: set[str], secrets: set[str]) -> None:
        self.profiles: dict[str, dict[str, Any]] = {
            profile_id: {"id": profile_id} for profile_id in existing_ids
        }
        self.secrets = secrets
        self.calls: list[tuple[str, str, Any]] = []

    def handler(self, request: httpx.Request) -> httpx.Response:
        self.calls.append((request.method, request.url.path, None))
        if request.method == "GET" and request.url.path == "/api/v1/agent/model-profiles":
            return httpx.Response(200, json={"profiles": list(self.profiles.values())})
        if request.method == "GET" and request.url.path == "/api/v1/agent/secrets":
            return httpx.Response(200, json={"secrets": [{"name": name} for name in sorted(self.secrets)]})
        if request.method == "POST" and request.url.path == "/api/v1/agent/model-profiles":
            payload = json.loads(request.content)
            self.calls[-1] = ("POST", request.url.path, payload)
            if payload["id"] in self.profiles:
                return httpx.Response(409, json={"error": {"code": "agent.model_profile_exists"}})
            self.profiles[payload["id"]] = payload
            return httpx.Response(201, json={"profile": payload})
        if request.method == "DELETE" and request.url.path.startswith("/api/v1/agent/model-profiles/"):
            profile_id = request.url.path.rsplit("/", 1)[-1]
            self.profiles.pop(profile_id, None)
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
            "id": "mdp_primary",
            "name": "Primary",
            "is_default": 1,
            "config": {
                "provider": "openai-compatible",
                "format": "openai",
                "base_url": "https://api.example/v1",
                "model": "model-a",
                "context_window": 64000,
                "max_tokens": 4096,
                "reasoning_effort": "high",
                "thinking_type": "enabled",
                "request_timeout_seconds": 300,
                "max_retries": 2,
                "rate_per_second": 2,
                "rate_limit_per_minute": 60,
                "proxy": "http://127.0.0.1:8080",
            },
            "secrets": {
                "api_key": {"name": "configuration.mdp_primary.api_key", "hint": "1234", "version": 3}
            },
        },
        {
            "id": "mdp_secondary",
            "name": "Secondary",
            "environment": "test",
            "is_default": 0,
            "config": {
                "provider": "anthropic",
                "format": "anthropic",
                "base_url": "https://anthropic.example",
                "model": "claude-x",
                "max_tokens": 1024,
                "request_timeout_seconds": 60,
                "reasoning_effort": "unsupported-value",
            },
            "secrets": {},
        },
    ]


def test_dry_run_plans_without_writing(work_tmp_path: Path) -> None:
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", _rows())
    core = FakeCore(set(), {"configuration.mdp_primary.api_key"})
    report = migrate(control_plane_db=db, core_url="http://core.test", apply=False, client=core.client())
    assert report["ok"] is True
    assert report["dry_run"] is True
    assert report["legacy_rows"] == 2
    assert len(report["planned"]) == 2
    assert report["created"] == []
    assert core.profiles == {}
    assert not any(method == "POST" for method, _, _ in core.calls)


def test_apply_maps_fields_to_secret_references(work_tmp_path: Path) -> None:
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", _rows())
    core = FakeCore(set(), {"configuration.mdp_primary.api_key"})
    with core.client() as client:
        report = migrate(control_plane_db=db, core_url="http://core.test", apply=True, client=client)
    assert report["ok"] is True
    assert len(report["created"]) == 2
    primary = core.profiles["mp-mdp_primary"]
    assert primary["format"] == "openai"
    assert primary["model"] == "model-a"
    assert primary["context_window"] == 64000
    assert primary["max_tokens"] == 4096
    assert primary["reasoning_effort"] == "high"
    assert primary["thinking_type"] == "enabled"
    assert primary["request_timeout_ms"] == 300000
    assert primary["max_retries"] == 2
    assert primary["rate_limit_per_sec"] == 2
    assert primary["rate_limit_per_min"] == 60
    assert primary["proxy"] == "http://127.0.0.1:8080"
    assert primary["secret_name"] == "secret:configuration.mdp_primary.api_key"
    assert primary["is_default"] is True
    assert primary["enabled"] is True
    secondary = core.profiles["mp-mdp_secondary"]
    assert secondary["format"] == "anthropic"
    assert secondary["reasoning_effort"] == ""  # unsupported value dropped to model default
    assert "secret_name" not in secondary
    assert "is_default" not in secondary
    serialized = json.dumps(report)
    assert "configuration.mdp_primary.api_key" not in serialized
    assert "secret:configuration" not in serialized
    assert "http://127.0.0.1:8080" not in serialized


def test_migration_is_idempotent_and_skips_existing(work_tmp_path: Path) -> None:
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", _rows())
    core = FakeCore({"mp-mdp_primary"}, {"configuration.mdp_primary.api_key"})
    with core.client() as client:
        first = migrate(control_plane_db=db, core_url="http://core.test", apply=True, client=client)
        second = migrate(control_plane_db=db, core_url="http://core.test", apply=True, client=client)
    assert first["ok"] is True
    assert [item["name"] for item in first["created"]] == ["Secondary"]
    assert any(item["reason"] == "already_exists_in_core" for item in first["skipped"])
    assert second["ok"] is True
    assert second["created"] == []
    assert len([call for call in core.calls if call[0] == "POST"]) == 1


def test_missing_secret_and_unsupported_format_are_reported(work_tmp_path: Path) -> None:
    rows = _rows() + [
        {
            "id": "mdp_missing_secret",
            "name": "Missing Secret",
            "config": {"format": "openai", "base_url": "https://x.example/v1", "model": "m"},
            "secrets": {"api_key": {"name": "configuration.missing.api_key", "hint": "", "version": 1}},
        },
        {
            "id": "mdp_bad_format",
            "name": "Bad Format",
            "config": {"format": "grpc", "base_url": "https://x.example", "model": "m"},
            "secrets": {},
        },
    ]
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", rows)
    core = FakeCore(set(), {"configuration.mdp_primary.api_key"})
    with core.client() as client:
        report = migrate(control_plane_db=db, core_url="http://core.test", apply=True, client=client)
    assert report["ok"] is False
    reasons = {(item["name"], item["reason"]) for item in report["failures"]}
    assert ("Missing Secret", "missing_secret") in reasons
    assert ("Bad Format", "unsupported_format") in reasons
    assert {item["name"] for item in report["created"]} == {"Primary", "Secondary"}
    serialized = json.dumps(report)
    assert "configuration.missing.api_key" not in serialized


def test_rollback_report_deletes_only_created(work_tmp_path: Path) -> None:
    db = _legacy_db(work_tmp_path / "legacy.sqlite3", _rows())
    core = FakeCore({"mp-keep_me"}, {"configuration.mdp_primary.api_key"})
    core.profiles["mp-keep_me"] = {"id": "mp-keep_me"}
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
    assert set(rolled_back["deleted"]) == {"mp-mdp_primary", "mp-mdp_secondary"}
    assert set(core.profiles) == {"mp-keep_me"}

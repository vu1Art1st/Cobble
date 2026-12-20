"""One-shot, idempotent migration of legacy BFF MCP servers into Cobble core.

The control-plane's legacy ``configuration_resources`` rows of kind
``mcp_server`` keep only secret *references* (the secret values already live in
the core secret store). This command transforms those rows into core
``agent_mcp_servers`` entries through the core management API:

* transport/command/url/timeout/enabled are carried over (the legacy command
  list becomes core ``command`` + ``args``);
* header/environment secret references become ``secret:<name>`` values, so no
  plaintext ever leaves the database or reaches logs;
* names that do not match core's server-name pattern are normalised and
  collisions are suffixed;
* re-running is idempotent: existing core servers are skipped and reported.

By default it performs a dry run and prints the plan. Pass ``--apply`` to create
the servers. ``--report PATH`` writes a JSON report (no secret values). A report
from an apply run can be used with ``--rollback-report PATH --apply`` to delete
only the servers that run created.

Usage:
  python -m cobble.legacy_mcp_migrate --control-plane-db data/cobble.sqlite3 \
      --core-url http://127.0.0.1:8766 [--apply] [--report var/evidence/mcp-migration.json]
"""

from __future__ import annotations

import argparse
import json
import re
import sqlite3
import sys
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

import httpx

from cobble.components.configuration_secrets import refs_from_json

_CORE_NAME_RE = re.compile(r"^[a-z0-9][a-z0-9_-]{0,63}$")
_SENSITIVE = re.compile(r"(?i)(authorization|cookie|token|secret|password|api[-_]?key|auth)")


@dataclass(frozen=True, slots=True)
class LegacyMcpServer:
    resource_id: str
    name: str
    environment: str
    scope: str
    project_id: str | None
    enabled: bool
    config: dict[str, Any]
    secret_refs: dict[str, Any]


@dataclass(slots=True)
class PlannedServer:
    resource_id: str
    original_name: str
    name: str
    environment: str
    payload: dict[str, Any]
    notes: list[str] = field(default_factory=list)
    status: str = "planned"


@dataclass(slots=True)
class MigrationPlan:
    servers: list[PlannedServer] = field(default_factory=list)
    skipped: list[dict[str, Any]] = field(default_factory=list)
    failures: list[dict[str, Any]] = field(default_factory=list)


def _connect(db_path: Path) -> sqlite3.Connection:
    connection = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True)
    connection.row_factory = sqlite3.Row
    return connection


def load_legacy_servers(db_path: Path) -> list[LegacyMcpServer]:
    """Read legacy MCP configuration rows (read-only) without touching secrets."""

    with _connect(db_path) as connection:
        rows = connection.execute(
            "SELECT id, name, scope, project_id, environment, enabled, config_json, "
            "secret_refs_json FROM configuration_resources "
            "WHERE kind = 'mcp_server' ORDER BY environment, name, id"
        ).fetchall()
    servers: list[LegacyMcpServer] = []
    for row in rows:
        try:
            config = json.loads(str(row["config_json"]))
            refs = refs_from_json(json.loads(str(row["secret_refs_json"])))
        except (ValueError, TypeError):
            config = {}
            refs = {}
        simplified_refs: dict[str, str] = {}
        for path, reference in refs.items():
            simplified_refs[path] = reference.name
        servers.append(
            LegacyMcpServer(
                resource_id=str(row["id"]),
                name=str(row["name"]),
                environment=str(row["environment"]),
                scope=str(row["scope"]),
                project_id=row["project_id"],
                enabled=bool(row["enabled"]),
                config=config if isinstance(config, dict) else {},
                secret_refs=simplified_refs,
            )
        )
    return servers


def normalize_core_name(name: str, environment: str, taken: set[str]) -> str:
    """Map a legacy display name onto core's server-name contract."""

    base = re.sub(r"[^a-z0-9_-]+", "_", name.strip().lower()).strip("_-")
    if not base:
        base = "legacy_mcp"
    if environment != "production" and not base.endswith(f"_{environment}"):
        base = f"{base}_{environment}"
    if len(base) > 64:
        base = base[:64].rstrip("_-")
    if not re.match(r"^[a-z0-9]", base):
        base = f"legacy_{base}"
    candidate = base
    index = 2
    while candidate in taken:
        suffix = f"_{index}"
        candidate = f"{base[: 64 - len(suffix)]}{suffix}"
        index += 1
    return candidate


def build_plan(
    servers: list[LegacyMcpServer],
    *,
    existing_names: set[str],
    existing_secrets: set[str],
) -> MigrationPlan:
    """Build a deterministic migration plan; performs no writes."""

    plan = MigrationPlan()
    claimed: set[str] = set()
    for server in servers:
        entry_id = {"resource_id": server.resource_id, "environment": server.environment}
        try:
            config = server.config
            legacy_transport = str(config.get("transport", "stdio")).lower()
            transport = {"stdio": "stdio", "http": "http", "sse": "sse"}.get(legacy_transport)
            if transport is None:
                plan.failures.append({**entry_id, "name": server.name, "reason": "unsupported_transport"})
                continue
            payload: dict[str, Any] = {
                "transport": transport,
                "enabled": server.enabled,
                "timeout_seconds": max(1, min(600, int(float(config.get("timeout_seconds", 30) or 30)))),
                "roles": [],
            }
            notes: list[str] = []
            if transport == "stdio":
                command = config.get("command")
                if not isinstance(command, list) or not command or not all(isinstance(i, str) and i for i in command):
                    plan.failures.append({**entry_id, "name": server.name, "reason": "invalid_command"})
                    continue
                payload["command"] = command[0]
                payload["args"] = command[1:]
            else:
                url = config.get("url")
                if not isinstance(url, str) or not url.strip():
                    plan.failures.append({**entry_id, "name": server.name, "reason": "missing_url"})
                    continue
                payload["url"] = url.strip()
            # Map stored secret references to core ``secret:`` references. Only
            # header/env references exist on legacy MCP rows.
            headers: dict[str, str] = {}
            env: dict[str, str] = {}
            missing = False
            for path, reference in server.secret_refs.items():
                prefix, _, key = path.partition(".")
                if not key:
                    continue
                if prefix == "headers" and transport != "stdio":
                    target = headers
                elif prefix == "environment":
                    target = env
                else:
                    continue
                if reference not in existing_secrets:
                    plan.failures.append(
                        {
                            **entry_id,
                            "name": server.name,
                            "reason": "missing_secret",
                            "secret": reference,
                            "field": path,
                        }
                    )
                    missing = True
                    break
                target[key] = f"secret:{reference}"
            if missing:
                continue
            if headers:
                payload["headers"] = headers
            if env:
                payload["env"] = env
            if headers or env:
                notes.append("headers/env mapped to core secret references")
            name = normalize_core_name(server.name, server.environment, claimed)
            if name != server.name:
                notes.append(f"server name normalised from {server.name!r}")
            payload["name"] = name
            if name in existing_names:
                plan.skipped.append(
                    {
                        **entry_id,
                        "name": name,
                        "reason": "already_exists_in_core",
                    }
                )
                continue
            claimed.add(name)
            plan.servers.append(
                PlannedServer(
                    resource_id=server.resource_id,
                    original_name=server.name,
                    name=name,
                    environment=server.environment,
                    payload=payload,
                    notes=notes,
                )
            )
        except Exception as exc:  # noqa: BLE001 - report the row, continue others
            plan.failures.append(
                {**entry_id, "name": server.name, "reason": "transform_failed", "detail": type(exc).__name__}
            )
    return plan


class CoreMcpClient:
    """Minimal core management API client used by the migration."""

    def __init__(self, base_url: str, client: httpx.Client | None = None) -> None:
        self._client = client or httpx.Client(
            base_url=base_url.rstrip("/"), timeout=15.0, trust_env=False
        )
        self._owns_client = client is None

    def close(self) -> None:
        if self._owns_client:
            self._client.close()

    def __enter__(self) -> CoreMcpClient:
        return self

    def __exit__(self, *exc: object) -> None:
        self.close()

    def _get_json(self, path: str) -> Any:
        response = self._client.get(path)
        response.raise_for_status()
        return response.json()

    def server_names(self) -> set[str]:
        data = self._get_json("/api/v1/agent/mcp/servers")
        return {str(item.get("name")) for item in data.get("servers", [])}

    def secret_names(self) -> set[str]:
        data = self._get_json("/api/v1/agent/secrets")
        return {str(item.get("name")) for item in data.get("secrets", [])}

    def create_server(self, payload: dict[str, Any]) -> None:
        response = self._client.post("/api/v1/agent/mcp/servers", json=payload)
        if response.status_code == 409:
            raise _AlreadyExists
        response.raise_for_status()

    def delete_server(self, name: str) -> None:
        response = self._client.delete(f"/api/v1/agent/mcp/servers/{name}")
        if response.status_code == 404:
            return
        response.raise_for_status()


class _AlreadyExists(Exception):
    """Concurrent creation between plan and apply."""


def migrate(
    *,
    control_plane_db: Path,
    core_url: str,
    apply: bool = False,
    client: httpx.Client | None = None,
    rollback_report: Path | None = None,
) -> dict[str, Any]:
    """Run the migration (dry run unless apply=True) and return a report."""

    if rollback_report is not None:
        if not apply:
            return {
                "ok": False,
                "dry_run": True,
                "error": "rollback requires --apply",
                "created": [],
            }
        report = json.loads(rollback_report.read_text(encoding="utf-8"))
        names = [item["name"] for item in report.get("created", []) if item.get("name")]
        deleted: list[str] = []
        failures: list[dict[str, Any]] = []
        with CoreMcpClient(core_url, client) as core:
            for name in names:
                try:
                    core.delete_server(name)
                    deleted.append(name)
                except httpx.HTTPError as exc:
                    failures.append({"name": name, "reason": type(exc).__name__})
        return {
            "ok": not failures,
            "dry_run": False,
            "rollback": True,
            "deleted": deleted,
            "failures": failures,
            "created": [],
            "skipped": [],
        }
    servers = load_legacy_servers(control_plane_db)
    with CoreMcpClient(core_url, client) as core:
        existing_names = core.server_names()
        existing_secrets = core.secret_names()
        plan = build_plan(
            servers,
            existing_names=existing_names,
            existing_secrets=existing_secrets,
        )
        created: list[dict[str, Any]] = []
        failures = list(plan.failures)
        if apply:
            for item in plan.servers:
                try:
                    core.create_server(dict(item.payload))
                except _AlreadyExists:
                    plan.skipped.append(
                        {
                            "resource_id": item.resource_id,
                            "environment": item.environment,
                            "name": item.name,
                            "reason": "already_exists_in_core",
                        }
                    )
                    continue
                except httpx.HTTPStatusError as exc:
                    failures.append(
                        {
                            "resource_id": item.resource_id,
                            "environment": item.environment,
                            "name": item.name,
                            "reason": f"core_http_{exc.response.status_code}",
                            "detail": _safe_detail(exc.response),
                        }
                    )
                    continue
                except httpx.HTTPError as exc:
                    failures.append(
                        {
                            "resource_id": item.resource_id,
                            "environment": item.environment,
                            "name": item.name,
                            "reason": f"core_transport_{type(exc).__name__}",
                        }
                    )
                    continue
                item.status = "created"
                created.append(
                    {
                        "name": item.name,
                        "original_name": item.original_name,
                        "environment": item.environment,
                        "resource_id": item.resource_id,
                        "notes": item.notes,
                    }
                )
        planned = [
            {
                "name": item.name,
                "original_name": item.original_name,
                "environment": item.environment,
                "resource_id": item.resource_id,
                "status": item.status,
                "transport": item.payload.get("transport"),
                "notes": item.notes,
            }
            for item in plan.servers
        ]
    return {
        "ok": not failures,
        "dry_run": not apply,
        "control_plane_db": str(control_plane_db),
        "legacy_rows": len(servers),
        "planned": planned,
        "created": created,
        "skipped": [item for item in plan.skipped],
        "failures": failures,
        "rollback": "delete the servers listed in 'created' through DELETE /api/v1/agent/mcp/servers/{name} or rerun with --rollback-report <report> --apply",
    }


def _safe_detail(response: httpx.Response) -> str:
    """Return only the core error code, never a body that could echo a secret."""

    try:
        payload = response.json()
        error = payload.get("error")
        if isinstance(error, dict) and isinstance(error.get("code"), str):
            return str(error["code"])
    except ValueError:
        pass
    return f"http_{response.status_code}"


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Migrate legacy BFF MCP servers into Cobble core")
    parser.add_argument(
        "--control-plane-db",
        type=Path,
        default=Path("control-plane/data/cobble.sqlite3"),
        help="legacy control-plane SQLite database (default: control-plane/data/cobble.sqlite3)",
    )
    parser.add_argument("--core-url", default="http://127.0.0.1:8766")
    parser.add_argument("--apply", action="store_true", help="write to core (default is a dry run)")
    parser.add_argument("--report", type=Path, default=None, help="write the JSON report here")
    parser.add_argument("--rollback-report", type=Path, default=None)
    args = parser.parse_args(argv)
    db_path = args.control_plane_db
    if not db_path.is_file():
        print(json.dumps({"ok": False, "error": f"legacy database not found: {db_path}"}), file=sys.stderr)
        return 2
    result = migrate(
        control_plane_db=db_path,
        core_url=args.core_url,
        apply=args.apply,
        rollback_report=args.rollback_report,
    )
    if args.report is not None:
        args.report.parent.mkdir(parents=True, exist_ok=True)
        args.report.write_text(json.dumps(result, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(json.dumps(result, indent=2, ensure_ascii=False))
    return 0 if result.get("ok") else 1


if __name__ == "__main__":
    raise SystemExit(main())

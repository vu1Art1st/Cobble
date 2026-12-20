"""One-shot idempotent migration of legacy BFF ModelProfiles into Cobble core.

The legacy control plane stores ModelProfile rows in ``configuration_resources``
and keeps only secret *references* (values already live in the core secret
store). This command reads those rows read-only and creates core-owned
``agent_model_profiles`` through the core management API. Credentials are
mapped to ``secret:<name>`` references; when the BFF row has no credential the
core profile falls back to the environment key. Plaintext is never read from or
written to logs/reports.

By default it is a dry run. ``--apply`` writes; ``--report`` saves a JSON report
(no secret names/values); ``--rollback-report --apply`` deletes only profiles
created by that run. Re-running is idempotent (deterministic core ids + skip).

Usage:
  python -m cobble.legacy_model_migrate --control-plane-db data/cobble.sqlite3 \
      --core-url http://127.0.0.1:8766 [--apply] [--report var/evidence/model-migration.json]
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

_ALLOWED_EFFORTS = {"", "low", "medium", "high", "max"}


@dataclass(frozen=True, slots=True)
class LegacyModelProfile:
    resource_id: str
    name: str
    environment: str
    scope: str
    project_id: str | None
    enabled: bool
    is_default: bool
    config: dict[str, Any]
    secret_refs: dict[str, str]


@dataclass(slots=True)
class PlannedProfile:
    resource_id: str
    original_name: str
    core_id: str
    name: str
    environment: str
    payload: dict[str, Any]
    notes: list[str] = field(default_factory=list)
    status: str = "planned"


@dataclass(slots=True)
class ModelMigrationPlan:
    profiles: list[PlannedProfile] = field(default_factory=list)
    skipped: list[dict[str, Any]] = field(default_factory=list)
    failures: list[dict[str, Any]] = field(default_factory=list)


def _connect(db_path: Path) -> sqlite3.Connection:
    connection = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True)
    connection.row_factory = sqlite3.Row
    return connection


def load_legacy_model_profiles(db_path: Path) -> list[LegacyModelProfile]:
    with _connect(db_path) as connection:
        rows = connection.execute(
            "SELECT id, name, scope, project_id, environment, enabled, is_default, "
            "config_json, secret_refs_json FROM configuration_resources "
            "WHERE kind = 'model_profile' ORDER BY environment, name, id"
        ).fetchall()
    profiles: list[LegacyModelProfile] = []
    for row in rows:
        try:
            config = json.loads(str(row["config_json"]))
            refs = refs_from_json(json.loads(str(row["secret_refs_json"])))
        except (ValueError, TypeError):
            config = {}
            refs = {}
        simplified = {path: reference.name for path, reference in refs.items()}
        profiles.append(
            LegacyModelProfile(
                resource_id=str(row["id"]),
                name=str(row["name"]),
                environment=str(row["environment"]),
                scope=str(row["scope"]),
                project_id=row["project_id"],
                enabled=bool(row["enabled"]),
                is_default=bool(row["is_default"]) if "is_default" in row.keys() else False,
                config=config if isinstance(config, dict) else {},
                secret_refs=simplified,
            )
        )
    return profiles


def _core_profile_id(resource_id: str) -> str:
    cleaned = re.sub(r"[^A-Za-z0-9._-]+", "-", resource_id).strip("-.")
    if not cleaned:
        cleaned = "legacy"
    candidate = f"mp-{cleaned}"
    return candidate[:64]


def _clamp(value: Any, low: int, high: int, default: int) -> int:
    try:
        number = int(float(value))
    except (TypeError, ValueError):
        return default
    return max(low, min(high, number))


def build_plan(
    profiles: list[LegacyModelProfile],
    *,
    existing_ids: set[str],
    existing_secrets: set[str],
) -> ModelMigrationPlan:
    plan = ModelMigrationPlan()
    claimed: set[str] = set()
    default_used = False
    for profile in profiles:
        entry_id = {"resource_id": profile.resource_id, "environment": profile.environment}
        try:
            config = profile.config
            name = profile.name.strip()
            base_url = str(config.get("base_url", "")).strip()
            model = str(config.get("model", "")).strip()
            if not name or not base_url or not model:
                plan.failures.append({**entry_id, "name": profile.name, "reason": "missing_required_field"})
                continue
            core_id = _core_profile_id(profile.resource_id)
            if core_id in existing_ids or core_id in claimed:
                plan.skipped.append(
                    {**entry_id, "name": name, "core_id": core_id, "reason": "already_exists_in_core"}
                )
                continue
            notes: list[str] = []
            secret_ref = profile.secret_refs.get("api_key")
            secret_name = ""
            if secret_ref:
                if secret_ref not in existing_secrets:
                    plan.failures.append(
                        {
                            **entry_id,
                            "name": name,
                            "reason": "missing_secret",
                            "field": "api_key",
                        }
                    )
                    continue
                secret_name = f"secret:{secret_ref}"
            else:
                notes.append("no legacy api_key reference; core will use COBBLE_MODEL_API_KEY fallback")
            format_value = str(config.get("format", "openai") or "openai").lower()
            if format_value not in {"openai", "anthropic", "openai-responses"}:
                plan.failures.append(
                    {**entry_id, "name": name, "reason": "unsupported_format", "format": format_value}
                )
                continue
            effort = str(config.get("reasoning_effort") or "").lower()
            if effort not in _ALLOWED_EFFORTS:
                notes.append("legacy reasoning_effort not supported by core; leaving model default")
                effort = ""
            thinking = str(config.get("thinking_type") or "").lower()
            if thinking not in {"", "enabled", "disabled"}:
                thinking = ""
            timeout_ms = _clamp(
                float(config.get("request_timeout_seconds", 600) or 600) * 1000,
                1000,
                3_600_000,
                120_000,
            )
            payload: dict[str, Any] = {
                "id": core_id,
                "name": name,
                "format": format_value,
                "base_url": base_url,
                "model": model,
                "context_window": _clamp(config.get("context_window", 131072), 1024, 10_000_000, 131072),
                "max_tokens": _clamp(config.get("max_tokens", 8192), 1, 1_000_000, 8192),
                "reasoning_effort": effort,
                "thinking_type": thinking,
                "request_timeout_ms": timeout_ms,
                "max_retries": _clamp(config.get("max_retries", 3), 0, 10, 3),
                "retry_interval_ms": 0,
                "proxy": str(config.get("proxy") or "").strip(),
                "priority": 100,
                "pool_enabled": True,
                "enabled": profile.enabled,
                "rate_limit_per_sec": _clamp(config.get("rate_per_second", 0) or 0, 0, 10_000, 0),
                "rate_limit_per_min": _clamp(config.get("rate_limit_per_minute", 0) or 0, 0, 100_000, 0),
                "cache_enabled": True,
            }
            if secret_name:
                payload["secret_name"] = secret_name
            # Core has a single default profile. Preserve a production default
            # only; non-production defaults are reported and left non-default.
            want_default = profile.is_default and profile.environment == "production"
            if profile.is_default and profile.environment != "production":
                notes.append("non-production default not applied; core has a single global default")
            if want_default and default_used:
                notes.append("additional default not applied; a production default is already planned")
                want_default = False
            if want_default:
                payload["is_default"] = True
                default_used = True
            if profile.environment != "production":
                notes.append(f"legacy environment={profile.environment} folded into core profile")
            claimed.add(core_id)
            plan.profiles.append(
                PlannedProfile(
                    resource_id=profile.resource_id,
                    original_name=profile.name,
                    core_id=core_id,
                    name=name,
                    environment=profile.environment,
                    payload=payload,
                    notes=notes,
                )
            )
        except Exception as exc:  # noqa: BLE001 - report row, continue others
            plan.failures.append(
                {**entry_id, "name": profile.name, "reason": "transform_failed", "detail": type(exc).__name__}
            )
    return plan


class CoreModelClient:
    def __init__(self, base_url: str, client: httpx.Client | None = None) -> None:
        self._client = client or httpx.Client(
            base_url=base_url.rstrip("/"), timeout=15.0, trust_env=False
        )
        self._owns_client = client is None

    def close(self) -> None:
        if self._owns_client:
            self._client.close()

    def __enter__(self) -> CoreModelClient:
        return self

    def __exit__(self, *exc: object) -> None:
        self.close()

    def _get_json(self, path: str) -> Any:
        response = self._client.get(path)
        response.raise_for_status()
        return response.json()

    def profile_ids(self) -> set[str]:
        data = self._get_json("/api/v1/agent/model-profiles")
        return {str(item.get("id")) for item in data.get("profiles", [])}

    def secret_names(self) -> set[str]:
        data = self._get_json("/api/v1/agent/secrets")
        return {str(item.get("name")) for item in data.get("secrets", [])}

    def create_profile(self, payload: dict[str, Any]) -> None:
        response = self._client.post("/api/v1/agent/model-profiles", json=payload)
        if response.status_code == 409:
            raise _AlreadyExists
        response.raise_for_status()

    def delete_profile(self, profile_id: str) -> None:
        response = self._client.delete(f"/api/v1/agent/model-profiles/{profile_id}")
        if response.status_code == 404:
            return
        response.raise_for_status()


class _AlreadyExists(Exception):
    pass


def migrate(
    *,
    control_plane_db: Path,
    core_url: str,
    apply: bool = False,
    client: httpx.Client | None = None,
    rollback_report: Path | None = None,
) -> dict[str, Any]:
    if rollback_report is not None:
        if not apply:
            return {"ok": False, "dry_run": True, "error": "rollback requires --apply", "created": []}
        report = json.loads(rollback_report.read_text(encoding="utf-8"))
        ids = [item["core_id"] for item in report.get("created", []) if item.get("core_id")]
        deleted: list[str] = []
        failures: list[dict[str, Any]] = []
        with CoreModelClient(core_url, client) as core:
            for profile_id in ids:
                try:
                    core.delete_profile(profile_id)
                    deleted.append(profile_id)
                except httpx.HTTPError as exc:
                    failures.append({"core_id": profile_id, "reason": type(exc).__name__})
        return {
            "ok": not failures,
            "dry_run": False,
            "rollback": True,
            "deleted": deleted,
            "failures": failures,
            "created": [],
            "skipped": [],
        }
    profiles = load_legacy_model_profiles(control_plane_db)
    with CoreModelClient(core_url, client) as core:
        plan = build_plan(
            profiles,
            existing_ids=core.profile_ids(),
            existing_secrets=core.secret_names(),
        )
        created: list[dict[str, Any]] = []
        failures = list(plan.failures)
        if apply:
            for item in plan.profiles:
                try:
                    core.create_profile(dict(item.payload))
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
                        "core_id": item.core_id,
                        "name": item.name,
                        "original_name": item.original_name,
                        "environment": item.environment,
                        "resource_id": item.resource_id,
                        "notes": item.notes,
                    }
                )
        planned = [
            {
                "core_id": item.core_id,
                "name": item.name,
                "original_name": item.original_name,
                "environment": item.environment,
                "resource_id": item.resource_id,
                "status": item.status,
                "format": item.payload.get("format"),
                "model": item.payload.get("model"),
                "has_credential": bool(item.payload.get("secret_name")),
                "notes": item.notes,
            }
            for item in plan.profiles
        ]
    return {
        "ok": not failures,
        "dry_run": not apply,
        "control_plane_db": str(control_plane_db),
        "legacy_rows": len(profiles),
        "planned": planned,
        "created": created,
        "skipped": [item for item in plan.skipped],
        "failures": failures,
        "rollback": "delete the profiles listed in 'created' through DELETE /api/v1/agent/model-profiles/{id} or rerun with --rollback-report <report> --apply",
    }


def _safe_detail(response: httpx.Response) -> str:
    try:
        payload = response.json()
        error = payload.get("error")
        if isinstance(error, dict) and isinstance(error.get("code"), str):
            return str(error["code"])
    except ValueError:
        pass
    return f"http_{response.status_code}"


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Migrate legacy BFF ModelProfiles into Cobble core")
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

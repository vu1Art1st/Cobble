"""Versioned backend resources for models, MCP servers, and agents."""

import json
import logging
import sqlite3
from dataclasses import dataclass, replace
from datetime import UTC, datetime, timedelta
from hashlib import sha256
from time import perf_counter
from typing import TYPE_CHECKING, cast
from uuid import uuid4

from pydantic import JsonValue

from cobble.components.configuration_secrets import (
    SecretReference,
    assemble_secrets,
    flatten_secrets,
    hint_for,
    refs_from_json,
    refs_to_json,
    secret_name,
)
from cobble.components.probes import McpProbe, ModelProfileProbe, ProbeFailure, ProbeResult
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.core.secrets import CoreSecretClient
from cobble.errors import (
    CobbleError,
    ConflictError,
    InvalidRequestError,
    ResourceNotFoundError,
    StorageError,
)
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import utc_now_text

if TYPE_CHECKING:
    from cobble.components.audit_log import AuditLog

_LOGGER = logging.getLogger(__name__)

_VERSION_IMMUTABILITY_TRIGGER = """
CREATE TRIGGER configuration_versions_reject_update
BEFORE UPDATE ON configuration_versions
BEGIN
    SELECT RAISE(ABORT, 'configuration versions are immutable');
END;
"""

_RESOURCE_PREFIX = {
    "model_profile": "mdp",
    "mcp_server": "mcp",
    "agent_profile": "agt",
}


@dataclass(frozen=True, slots=True)
class McpToolDefinition:
    """One discovered MCP tool definition awaiting review."""

    id: str
    server_id: str
    revision: int
    tool_name: str
    description: str
    schema_sha256: str
    schema: JsonObject
    allowlist_status: str
    execution_allowed: bool
    approved_by: str | None
    approved_at: str | None
    rejection_reason: str | None
    updated_at: str


@dataclass(frozen=True, slots=True)
class McpToolTarget:
    """An approved MCP tool resolved into something core can execute."""

    definition_id: str
    server_id: str
    server_name: str
    environment: str
    tool_name: str
    description: str
    schema: JsonObject
    schema_sha256: str
    command: tuple[str, ...]
    timeout_seconds: float
    environment_variables: dict[str, str]


@dataclass(frozen=True, slots=True)
class ConfigurationRecord:
    id: str
    kind: str
    name: str
    scope: str
    project_id: str | None
    environment: str
    enabled: bool
    is_default: bool
    revision: int
    config: JsonObject
    secrets: JsonObject
    secret_refs: JsonObject
    created_at: str
    updated_at: str


@dataclass(frozen=True, slots=True)
class ConfigurationVersionRecord:
    resource_id: str
    kind: str
    revision: int
    validation: JsonObject
    created_at: str


@dataclass(frozen=True, slots=True)
class ConfigurationValidation:
    valid: bool
    healthy: bool
    tools: tuple[JsonObject, ...]
    errors: tuple[str, ...]
    details: JsonObject


_TRANSIENT_HEALTH_CODES = frozenset(
    {
        "model.validation_connection_failed",
        "model.validation_timeout",
        "model.validation_dns_failed",
        "model.validation_tls_failed",
        "model.validation_rate_limited",
        "model.validation_upstream_failed",
        "mcp.timeout",
        "mcp.unreachable",
        "mcp.transport_failed",
        "mcp.rate_limited",
        "mcp.upstream_failed",
    }
)


@dataclass(frozen=True, slots=True)
class ConfigurationHealth:
    """Latest probe result in the four-state health vocabulary."""

    status: str
    last_error: str | None
    latency_ms: int | None
    checked_at: str | None
    check_kind: str | None
    cooldown_until: str | None = None


class ConfigurationService:
    """Persist validated versions without exposing write-only secrets."""

    def __init__(
        self,
        database: SqliteDatabase,
        *,
        model_probe: ModelProfileProbe | None = None,
        mcp_probe: McpProbe | None = None,
        events: WorkbenchEventLog | None = None,
        core_secrets: CoreSecretClient | None = None,
        audit: AuditLog | None = None,
    ) -> None:
        self._database = database
        self._model_probe = model_probe or ModelProfileProbe()
        self._mcp_probe = mcp_probe or McpProbe()
        self._events = events
        self._core_secrets = core_secrets
        self._audit = audit

    def create(
        self,
        *,
        kind: str,
        name: str,
        config: JsonObject,
        secrets: JsonObject,
        scope: str,
        project_id: str | None,
        environment: str,
        enabled: bool,
        is_default: bool = False,
        actor: str = "local_admin",
    ) -> ConfigurationRecord:
        resource_id = f"{_prefix(kind)}_{uuid4().hex}"
        now = utc_now_text()
        config_json, _ = encode_json_object(config)
        secret_refs = self._store_secrets(resource_id, secrets, current={})
        secret_json, _ = encode_json_object({})
        secret_refs_json, _ = encode_json_object(secret_refs)
        try:
            with self._database.transaction() as connection:
                if kind == "model_profile" and is_default:
                    connection.execute(
                        """
                        UPDATE configuration_resources SET is_default = 0
                        WHERE kind = 'model_profile' AND environment = ? AND is_default = 1
                        """,
                        (environment,),
                    )
                connection.execute(
                    """
                    INSERT INTO configuration_resources (
                        id, schema_version, kind, name, scope, project_id, environment,
                        enabled, is_default, revision, config_json, secret_json, secret_refs_json,
                        created_at, updated_at
                    )
                    VALUES (?, '1.0', ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?)
                    """,
                    (
                        resource_id,
                        kind,
                        name,
                        scope,
                        project_id,
                        environment,
                        int(enabled),
                        int(is_default) if kind == "model_profile" else 0,
                        config_json,
                        secret_json,
                        secret_refs_json,
                        now,
                        now,
                    ),
                )
                self._write_version(
                    connection,
                    resource_id=resource_id,
                    kind=kind,
                    revision=1,
                    config_json=config_json,
                    secret_json=secret_json,
                    secret_refs_json=secret_refs_json,
                    validation={"valid": True},
                    created_at=now,
                )
                self._append_audit(
                    connection,
                    resource_id=resource_id,
                    kind=f"{kind}.created",
                    actor=actor,
                    payload={
                        "resource_id": resource_id,
                        "kind": kind,
                        "name": name,
                        "revision": 1,
                        "environment": environment,
                        "scope": scope,
                        "project_id": project_id,
                    },
                    created_at=now,
                )
        except sqlite3.Error as exc:
            raise StorageError("Configuration resource could not be created") from exc
        record = self.get(resource_id)
        self._publish_activation(record, event_type="config.activated")
        self._publish_secret_refs(record, "config.secret_ref_set", sorted(flatten_secrets(secrets)))
        return record

    def get(self, resource_id: str) -> ConfigurationRecord:
        with self._database.connect() as connection:
            return _read_resource(connection, resource_id)

    def list_for_kind(
        self,
        *,
        kind: str,
        environment: str = "production",
        limit: int = 50,
    ) -> tuple[ConfigurationRecord, ...]:
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT id FROM configuration_resources
                WHERE kind = ? AND environment = ?
                ORDER BY updated_at DESC, id DESC
                LIMIT ?
                """,
                (kind, environment, max(1, min(limit, 200))),
            ).fetchall()
            return tuple(_read_resource(connection, str(row["id"])) for row in rows)

    def update(
        self,
        *,
        resource_id: str,
        expected_revision: int,
        config_patch: JsonObject,
        secrets_patch: JsonObject,
        name: str | None,
        enabled: bool | None,
        is_default: bool | None = None,
        actor: str = "local_admin",
    ) -> ConfigurationRecord:
        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                current = _read_resource(connection, resource_id)
                if current.revision != expected_revision:
                    raise _revision_conflict()
                merged = dict(current.config)
                merged.update(config_patch)
                secret_paths = sorted(flatten_secrets(secrets_patch))
                merged_refs = self._store_secrets(
                    resource_id, secrets_patch, current=current.secret_refs
                )
                next_revision = current.revision + 1
                next_default = current.is_default if is_default is None else is_default
                if current.kind == "model_profile":
                    if next_default and not current.is_default:
                        connection.execute(
                            """
                            UPDATE configuration_resources SET is_default = 0
                            WHERE kind = 'model_profile' AND environment = ?
                              AND id <> ? AND is_default = 1
                            """,
                            (current.environment, resource_id),
                        )
                    if current.is_default and not next_default:
                        other = connection.execute(
                            """
                            SELECT 1 FROM configuration_resources
                            WHERE kind = 'model_profile' AND environment = ?
                              AND is_default = 1 AND id <> ?
                            LIMIT 1
                            """,
                            (current.environment, resource_id),
                        ).fetchone()
                        if other is None:
                            raise ConflictError(
                                code="model.default_required",
                                message=(
                                    "At least one ModelProfile should remain the "
                                    "environment default"
                                ),
                                hint="Set another ModelProfile as default before clearing this one",
                            )
                config_json, _ = encode_json_object(merged)
                secret_json, _ = encode_json_object({})
                secret_refs_json, _ = encode_json_object(merged_refs)
                connection.execute(
                    """
                    UPDATE configuration_resources
                    SET name = ?, enabled = ?, is_default = ?, revision = ?, config_json = ?,
                        secret_json = ?, secret_refs_json = ?, updated_at = ?
                    WHERE id = ?
                    """,
                    (
                        name or current.name,
                        int(current.enabled if enabled is None else enabled),
                        int(next_default) if current.kind == "model_profile" else 0,
                        next_revision,
                        config_json,
                        secret_json,
                        secret_refs_json,
                        now,
                        resource_id,
                    ),
                )
                self._write_version(
                    connection,
                    resource_id=resource_id,
                    kind=current.kind,
                    revision=next_revision,
                    config_json=config_json,
                    secret_json=secret_json,
                    secret_refs_json=secret_refs_json,
                    validation={"valid": True},
                    created_at=now,
                )
                self._append_audit(
                    connection,
                    resource_id=resource_id,
                    kind=f"{current.kind}.updated",
                    actor=actor,
                    payload={
                        "resource_id": resource_id,
                        "kind": current.kind,
                        "revision": next_revision,
                        "previous_revision": current.revision,
                        "config_sha256": sha256(config_json.encode()).hexdigest(),
                    },
                    created_at=now,
                )
        except sqlite3.Error as exc:
            raise StorageError("Configuration resource could not be updated") from exc
        record = self.get(resource_id)
        self._publish_activation(record, event_type="config.activated")
        if secret_paths:
            self._publish_secret_refs(record, "config.secret_ref_set", secret_paths)
        return record

    def versions(self, resource_id: str) -> tuple[ConfigurationVersionRecord, ...]:
        self.get(resource_id)
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT resource_id, kind, revision, validation_json, created_at
                FROM configuration_versions
                WHERE resource_id = ?
                ORDER BY revision DESC
                """,
                (resource_id,),
            ).fetchall()
        return tuple(
            ConfigurationVersionRecord(
                resource_id=str(row["resource_id"]),
                kind=str(row["kind"]),
                revision=int(row["revision"]),
                validation=decode_json_object(str(row["validation_json"])),
                created_at=str(row["created_at"]),
            )
            for row in rows
        )

    def validate(
        self,
        resource_id: str,
        *,
        check_kind: str = "validate",
        discover: bool = False,
    ) -> ConfigurationValidation:
        record = self.get(resource_id)
        self._publish_validation_event(record, "config.validation_started", check_kind)
        started = perf_counter()
        result = self._run_validation(record, discover=discover)
        elapsed_ms = max(0, round((perf_counter() - started) * 1000))
        details = dict(result.details)
        details.setdefault("latency_ms", elapsed_ms)
        self._record_health(
            record=record,
            check_kind=check_kind,
            result=result,
            elapsed_ms=elapsed_ms,
        )
        self._publish_validation_event(
            record,
            "config.validation_succeeded" if result.valid else "config.validation_failed",
            check_kind,
            error_codes=list(result.errors),
        )
        return ConfigurationValidation(
            valid=result.valid,
            healthy=result.healthy,
            tools=result.tools,
            errors=result.errors,
            details=details,
        )

    def health(self, resource_id: str) -> ConfigurationHealth:
        """Return the latest persisted probe result, or unknown when never checked."""
        record = self.get(resource_id)
        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT status, error_codes_json, latency_ms, checked_at, check_kind
                FROM configuration_health_checks
                WHERE resource_id = ?
                ORDER BY checked_at DESC, rowid DESC
                LIMIT 1
                """,
                (record.id,),
            ).fetchone()
            recent = connection.execute(
                """
                SELECT status FROM configuration_health_checks
                WHERE resource_id = ?
                ORDER BY checked_at DESC, rowid DESC
                LIMIT 10
                """,
                (record.id,),
            ).fetchall()
        if row is None:
            return ConfigurationHealth(
                status="unknown",
                last_error=None,
                latency_ms=None,
                checked_at=None,
                check_kind=None,
                cooldown_until=None,
            )
        decoded = decode_json_object(str(row["error_codes_json"]))
        items = decoded.get("items")
        codes = tuple(str(item) for item in items) if isinstance(items, list) else ()
        if str(row["status"]) == "succeeded":
            status = "healthy"
        elif any(code in _TRANSIENT_HEALTH_CODES for code in codes):
            status = "degraded"
        else:
            status = "failing"
        return ConfigurationHealth(
            status=status,
            last_error=codes[0] if codes else None,
            latency_ms=int(row["latency_ms"]),
            checked_at=str(row["checked_at"]),
            check_kind=str(row["check_kind"]),
            cooldown_until=_cooldown_until(
                str(row["status"]), tuple(recent), str(row["checked_at"])
            ),
        )

    def default_model_profile(self, environment: str) -> ConfigurationRecord | None:
        """Return the environment's single default ModelProfile, if any."""

        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT id FROM configuration_resources
                WHERE kind = 'model_profile' AND environment = ? AND is_default = 1
                LIMIT 1
                """,
                (environment,),
            ).fetchone()
            if row is None:
                return None
            return _read_resource(connection, str(row["id"]))

    def list_models(self, resource_id: str) -> tuple[str, ...]:
        record = self.get(resource_id)
        if record.kind != "model_profile":
            raise InvalidRequestError(
                code="model.profile_required",
                message="Model listing requires a ModelProfile",
            )
        try:
            return self._model_probe.list_models(self.with_resolved_secrets(record))
        except ProbeFailure as exc:
            raise exc

    def rollback(
        self,
        *,
        resource_id: str,
        expected_revision: int,
        target_revision: int,
        actor: str = "local_admin",
    ) -> ConfigurationRecord:
        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                current = _read_resource(connection, resource_id)
                if current.revision != expected_revision:
                    raise _revision_conflict()
                target = connection.execute(
                    """
                    SELECT config_json, secret_refs_json, validation_json
                    FROM configuration_versions
                    WHERE resource_id = ? AND revision = ?
                    """,
                    (resource_id, target_revision),
                ).fetchone()
                if target is None:
                    raise ResourceNotFoundError(
                        code="configuration.version_not_found",
                        message="Configuration version was not found",
                    )
                next_revision = current.revision + 1
                config_json = str(target["config_json"])
                secret_refs_json = str(target["secret_refs_json"])
                validation_json = str(target["validation_json"])
                self._rollback_secrets(refs_from_json(decode_json_object(secret_refs_json)))
                connection.execute(
                    """
                    UPDATE configuration_resources
                    SET revision = ?, config_json = ?, secret_refs_json = ?, updated_at = ?
                    WHERE id = ?
                    """,
                    (next_revision, config_json, secret_refs_json, now, resource_id),
                )
                connection.execute(
                    """
                    INSERT INTO configuration_versions (
                        id, resource_id, schema_version, kind, revision, config_json,
                        secret_refs_json, validation_json, created_at
                    )
                    VALUES (?, ?, '1.0', ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        f"cfgv_{uuid4().hex}",
                        resource_id,
                        current.kind,
                        next_revision,
                        config_json,
                        secret_refs_json,
                        validation_json,
                        now,
                    ),
                )
                self._append_audit(
                    connection,
                    resource_id=resource_id,
                    kind=f"{current.kind}.rolled_back",
                    actor=actor,
                    payload={
                        "resource_id": resource_id,
                        "revision": next_revision,
                        "target_revision": target_revision,
                    },
                    created_at=now,
                )
        except sqlite3.Error as exc:
            raise StorageError("Configuration rollback could not be stored") from exc
        record = self.get(resource_id)
        self._publish_activation(record, event_type="config.rolled_back")
        self._publish_activation(record, event_type="config.activated")
        return record

    def _run_validation(self, record: ConfigurationRecord, *, discover: bool) -> ProbeResult:
        record = self.with_resolved_secrets(record)
        errors = self._structural_errors(record)
        if errors:
            return ProbeResult(
                valid=False,
                healthy=False,
                tools=(),
                errors=errors,
                details={},
            )
        if record.kind == "model_profile":
            return self._model_probe.probe(record)
        if record.kind == "mcp_server":
            return self._mcp_probe.probe(record, discover=discover)
        return ProbeResult(valid=True, healthy=True, tools=(), errors=(), details={})

    def _structural_errors(self, record: ConfigurationRecord) -> tuple[str, ...]:
        errors: list[str] = []
        if record.kind == "agent_profile":
            model_id = record.config.get("model_profile_id")
            if not isinstance(model_id, str):
                errors.append("agent.model_profile_required")
            else:
                try:
                    model = self.get(model_id)
                except ResourceNotFoundError:
                    errors.append("agent.model_profile_missing")
                else:
                    if model.kind != "model_profile":
                        errors.append("agent.model_profile_invalid")
            allowlist = record.config.get("tool_allowlist")
            if record.config.get("permission_mode") == "read_only" and allowlist:
                errors.append("agent.read_only_tools_forbidden")
        if record.kind == "mcp_server":
            transport = record.config.get("transport")
            if transport == "stdio" and not record.config.get("command"):
                errors.append("mcp.stdio_command_required")
            if transport in {"http", "sse"} and not record.config.get("url"):
                errors.append("mcp.url_required")
        if record.kind == "model_profile":
            if not record.config.get("base_url"):
                errors.append("model.base_url_required")
            if not record.config.get("model"):
                errors.append("model.name_required")
        return tuple(errors)

    def _record_health(
        self,
        *,
        record: ConfigurationRecord,
        check_kind: str,
        result: ProbeResult,
        elapsed_ms: int,
    ) -> None:
        errors_json, _ = encode_json_object({"items": list(result.errors)})
        details_json, _ = encode_json_object(result.details)
        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO configuration_health_checks (
                        id, schema_version, resource_id, revision, check_kind, status,
                        error_codes_json, latency_ms, details_json, checked_at
                    )
                    VALUES (?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        f"cfgh_{uuid4().hex}",
                        record.id,
                        record.revision,
                        check_kind,
                        "succeeded" if result.valid else "failed",
                        errors_json,
                        elapsed_ms,
                        details_json,
                        now,
                    ),
                )
                if record.kind == "mcp_server" and check_kind == "discover":
                    self._replace_mcp_tools(connection, record=record, tools=result.tools, now=now)
                self._append_audit(
                    connection,
                    resource_id=record.id,
                    kind=f"{record.kind}.{check_kind}",
                    actor="local_admin",
                    payload={
                        "resource_id": record.id,
                        "revision": record.revision,
                        "valid": result.valid,
                        "healthy": result.healthy,
                        "error_codes": list(result.errors),
                        "latency_ms": elapsed_ms,
                    },
                    created_at=now,
                )
        except sqlite3.Error as exc:
            raise StorageError("Configuration health could not be stored") from exc

    def _replace_mcp_tools(
        self,
        connection: sqlite3.Connection,
        *,
        record: ConfigurationRecord,
        tools: tuple[JsonObject, ...],
        now: str,
    ) -> None:
        names: list[str] = []
        for tool in tools:
            name = str(tool["name"])
            names.append(name)
            schema = tool.get("input_schema")
            if not isinstance(schema, dict):
                raise InvalidRequestError(
                    code="mcp.tool_schema_invalid",
                    message="MCP tool input schema is invalid",
                )
            schema_json, schema_sha256 = encode_json_object(schema)
            description = str(tool.get("description", ""))
            connection.execute(
                """
                INSERT INTO mcp_tool_definitions (
                    id, schema_version, server_id, revision, tool_name, schema_json,
                    schema_sha256, description, allowlist_status, execution_allowed,
                    created_at, updated_at
                )
                VALUES (?, '1.0', ?, ?, ?, ?, ?, ?, 'pending', 0, ?, ?)
                ON CONFLICT (server_id, tool_name) DO UPDATE SET
                    revision = excluded.revision,
                    schema_json = excluded.schema_json,
                    schema_sha256 = excluded.schema_sha256,
                    description = excluded.description,
                    -- Approval is bound to the schema a reviewer actually read.
                    -- An unchanged schema keeps its decision; a drifted one goes
                    -- back to pending and loses its approver.
                    allowlist_status = CASE
                        WHEN mcp_tool_definitions.schema_sha256 = excluded.schema_sha256
                        THEN mcp_tool_definitions.allowlist_status
                        ELSE 'pending'
                    END,
                    execution_allowed = CASE
                        WHEN mcp_tool_definitions.schema_sha256 = excluded.schema_sha256
                        THEN mcp_tool_definitions.execution_allowed
                        ELSE 0
                    END,
                    approved_by = CASE
                        WHEN mcp_tool_definitions.schema_sha256 = excluded.schema_sha256
                        THEN mcp_tool_definitions.approved_by
                        ELSE NULL
                    END,
                    approved_at = CASE
                        WHEN mcp_tool_definitions.schema_sha256 = excluded.schema_sha256
                        THEN mcp_tool_definitions.approved_at
                        ELSE NULL
                    END,
                    rejection_reason = CASE
                        WHEN mcp_tool_definitions.schema_sha256 = excluded.schema_sha256
                        THEN mcp_tool_definitions.rejection_reason
                        ELSE NULL
                    END,
                    updated_at = excluded.updated_at
                """,
                (
                    f"mtool_{uuid4().hex}",
                    record.id,
                    record.revision,
                    name,
                    schema_json,
                    schema_sha256,
                    description,
                    now,
                    now,
                ),
            )
        if names:
            placeholders = ", ".join("?" for _ in names)
            connection.execute(
                f"""
                UPDATE mcp_tool_definitions
                SET allowlist_status = 'rejected', execution_allowed = 0, updated_at = ?
                WHERE server_id = ? AND tool_name NOT IN ({placeholders})
                """,
                (now, record.id, *names),
            )

    def _publish_activation(
        self,
        record: ConfigurationRecord,
        *,
        event_type: str,
    ) -> None:
        if not record.enabled or self._events is None:
            return
        self._events.publish(
            event_type=event_type,
            subject_type=record.kind,
            subject_id=record.id,
            scope_kind="project" if record.project_id else "global",
            project_id=record.project_id,
            data={
                "resource_id": record.id,
                "kind": record.kind,
                "revision": record.revision,
                "environment": record.environment,
            },
        )

    def _publish_validation_event(
        self,
        record: ConfigurationRecord,
        event_type: str,
        check_kind: str,
        *,
        error_codes: list[str] | None = None,
    ) -> None:
        if self._events is None:
            return
        data: JsonObject = {
            "resource_id": record.id,
            "kind": record.kind,
            "revision": record.revision,
            "check_kind": check_kind,
        }
        if error_codes:
            data["error_codes"] = cast("JsonValue", error_codes)
        self._events.publish(
            event_type=event_type,
            subject_type=record.kind,
            subject_id=record.id,
            scope_kind="project" if record.project_id else "global",
            project_id=record.project_id,
            data=data,
        )

    def migrate_plaintext_secrets(self) -> dict[str, int]:
        """Move legacy plaintext secrets into core and empty the legacy columns.

        One-shot maintenance for databases written before Phase 3B. Values go to
        core, the reference replaces them, and `secret_json` is emptied so no
        credential survives in the control-plane database. Version rows are
        append-only, so the immutability trigger is recreated around the update.
        """

        self._require_secret_store()
        resources = 0
        leaves = 0

        with self._database.connect() as connection:
            versions = connection.execute(
                """
                SELECT id, resource_id, revision, secret_json, secret_refs_json
                FROM configuration_versions
                ORDER BY resource_id, revision
                """
            ).fetchall()
        latest_refs: dict[str, str] = {}
        for row in versions:
            plaintext = decode_json_object(str(row["secret_json"]))
            if not plaintext:
                continue
            refs = self._store_secrets(
                str(row["resource_id"]),
                plaintext,
                current=decode_json_object(str(row["secret_refs_json"])),
            )
            encoded, _ = encode_json_object(refs)
            self._rewrite_version_secrets(str(row["id"]), encoded)
            latest_refs[str(row["resource_id"])] = encoded
            leaves += len(flatten_secrets(plaintext))

        with self._database.connect() as connection:
            rows = connection.execute(
                "SELECT id, secret_json, secret_refs_json FROM configuration_resources"
            ).fetchall()
        for row in rows:
            resource_id = str(row["id"])
            plaintext = decode_json_object(str(row["secret_json"]))
            if plaintext:
                refs = self._store_secrets(
                    resource_id,
                    plaintext,
                    current=decode_json_object(str(row["secret_refs_json"])),
                )
                encoded, _ = encode_json_object(refs)
                leaves += len(flatten_secrets(plaintext))
            elif resource_id in latest_refs:
                encoded = latest_refs[resource_id]
            else:
                continue
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    UPDATE configuration_resources
                    SET secret_json = '{}', secret_refs_json = ?
                    WHERE id = ?
                    """,
                    (encoded, resource_id),
                )
            resources += 1

        self._record_plaintext_migration(resources=resources, leaves=leaves, status="migrated")
        return {"resources": resources, "leaves": leaves}

    def restore_plaintext_secrets(self) -> dict[str, int]:
        """Down path: write the values back into `secret_json` from core.

        Used when a database has to be opened by a build that predates the core
        secret store. Version rows stay reference-only because they are
        append-only; the live resource row is what the old code reads.
        """

        store = self._require_secret_store()
        with self._database.connect() as connection:
            rows = connection.execute(
                "SELECT id, secret_refs_json FROM configuration_resources"
            ).fetchall()
        restored = 0
        leaves = 0
        for row in rows:
            refs = refs_from_json(decode_json_object(str(row["secret_refs_json"])))
            if not refs:
                continue
            leaves_by_path = {
                path: store.get_secret(reference.name) for path, reference in refs.items()
            }
            encoded, _ = encode_json_object(assemble_secrets(leaves_by_path))
            with self._database.transaction() as connection:
                connection.execute(
                    "UPDATE configuration_resources SET secret_json = ? WHERE id = ?",
                    (encoded, str(row["id"])),
                )
            restored += 1
            leaves += len(leaves_by_path)
        self._record_plaintext_migration(resources=restored, leaves=leaves, status="restored")
        return {"resources": restored, "leaves": leaves}

    def plaintext_secret_state(self) -> dict[str, object]:
        """Report whether any plaintext secret is still stored."""

        with self._database.connect() as connection:
            resources = connection.execute(
                "SELECT count(*) AS n FROM configuration_resources WHERE secret_json != '{}'"
            ).fetchone()
            versions = connection.execute(
                "SELECT count(*) AS n FROM configuration_versions WHERE secret_json != '{}'"
            ).fetchone()
        return {
            "resources_with_plaintext": int(resources["n"]) if resources is not None else 0,
            "versions_with_plaintext": int(versions["n"]) if versions is not None else 0,
        }

    def _rewrite_version_secrets(self, version_id: str, secret_refs_json: str) -> None:
        try:
            with self._database.transaction() as connection:
                connection.execute("DROP TRIGGER IF EXISTS configuration_versions_reject_update")
                connection.execute(
                    """
                    UPDATE configuration_versions
                    SET secret_json = '{}', secret_refs_json = ?
                    WHERE id = ?
                    """,
                    (secret_refs_json, version_id),
                )
                connection.execute(_VERSION_IMMUTABILITY_TRIGGER)
        except sqlite3.Error as exc:
            raise StorageError("Configuration version secret migration failed") from exc

    def _record_plaintext_migration(self, *, resources: int, leaves: int, status: str) -> None:
        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO secret_plaintext_migrations (
                        id, schema_version, environment, status, resources, leaves,
                        started_at, finished_at
                    )
                    VALUES ('secret-plaintext-v1', '1.0', 'production', ?, ?, ?, ?, ?)
                    ON CONFLICT (id) DO UPDATE SET
                        status = excluded.status,
                        resources = excluded.resources,
                        leaves = excluded.leaves,
                        finished_at = excluded.finished_at
                    """,
                    (status, resources, leaves, now, now),
                )
        except sqlite3.Error as exc:
            raise StorageError("Secret migration state could not be stored") from exc

    def with_resolved_secrets(self, record: ConfigurationRecord) -> ConfigurationRecord:
        """Return a copy of the record with its secret values fetched for one use.

        The copy is local: nothing here is written back, so a probe can present a
        credential without the BFF ever storing one.
        """

        if not record.secret_refs:
            return record
        return replace(record, secrets=self.resolve_secrets(record))

    def resolve_secrets(self, record: ConfigurationRecord) -> JsonObject:
        """Fetch and assemble the record's secret values from Cobble core."""

        store = self._require_secret_store()
        leaves: dict[str, str] = {}
        for path, reference in refs_from_json(record.secret_refs).items():
            leaves[path] = store.get_secret(reference.name)
        return assemble_secrets(leaves)

    def _store_secrets(
        self,
        resource_id: str,
        secrets: JsonObject,
        *,
        current: JsonObject,
    ) -> JsonObject:
        """Push new secret values into core and return the merged reference object."""

        leaves = flatten_secrets(secrets)
        if not leaves:
            return dict(current)
        store = self._require_secret_store()
        refs = refs_from_json(current)
        for path, value in leaves.items():
            name = secret_name(resource_id, path)
            existing = refs.get(path)
            if existing is None:
                record = store.set_secret(name, value, hint=hint_for(value))
            else:
                record = store.rotate_secret(name, value, hint=hint_for(value))
            # Register the owner so a later delete is refused with the owner's
            # name instead of silently breaking this configuration.
            store.add_reference(record.name, owner_kind="configuration", owner_id=resource_id)
            refs[path] = SecretReference(
                name=record.name, hint=record.hint, version=record.current_version
            )
        return refs_to_json(refs)

    def _rollback_secrets(self, refs: dict[str, SecretReference]) -> None:
        """Move each referenced core secret back to the version this revision used."""

        store = self._require_secret_store()
        for path, reference in refs.items():
            if reference.version <= 0:
                continue
            try:
                store.rollback_secret(reference.name, reference.version)
            except ResourceNotFoundError as exc:
                raise StorageError(
                    f"Secret {reference.name} for {path} is gone; "
                    "the earlier revision cannot be restored",
                    hint="Set the credential again before rolling back.",
                ) from exc

    def _require_secret_store(self) -> CoreSecretClient:
        if self._core_secrets is None:
            raise StorageError(
                "Cobble core secret store is not configured",
                hint="Build the core binary and set COBBLE_BINARY/COBBLE_DB.",
            )
        return self._core_secrets

    def credential_hint(self, record: ConfigurationRecord) -> str | None:
        reference = refs_from_json(record.secret_refs).get("api_key")
        return None if reference is None else reference.hint

    def credential_configured(self, record: ConfigurationRecord) -> bool:
        return bool(refs_from_json(record.secret_refs))

    def list_tool_definitions(
        self,
        *,
        server_id: str | None = None,
        allowlist_status: str | None = None,
    ) -> list[McpToolDefinition]:
        """List discovered MCP tool definitions, newest revision per tool."""

        conditions: list[str] = []
        parameters: list[object] = []
        if server_id is not None:
            conditions.append("server_id = ?")
            parameters.append(server_id)
        if allowlist_status is not None:
            conditions.append("allowlist_status = ?")
            parameters.append(allowlist_status)
        where = f"WHERE {' AND '.join(conditions)}" if conditions else ""
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT id, server_id, revision, tool_name, description, schema_sha256,
                       schema_json, allowlist_status, execution_allowed, approved_by, approved_at,
                       rejection_reason, updated_at
                FROM mcp_tool_definitions
                {where}
                ORDER BY server_id, tool_name
                """,
                tuple(parameters),
            ).fetchall()
        return [_tool_definition_from_row(row) for row in rows]

    # --- MCP tool approval (Phase 4B) ---------------------------------------

    def get_tool_definition(self, definition_id: str) -> McpToolDefinition:
        """Read one discovered MCP tool definition."""

        with self._database.connect() as connection:
            row = _read_tool_definition(connection, definition_id)
        if row is None:
            raise ResourceNotFoundError(
                code="mcp_tool.not_found",
                message="MCP tool definition was not found",
            )
        return row

    def tool_definition_etag(self, definition: McpToolDefinition) -> str:
        """Return the reviewer's concurrency token for one definition.

        It is bound to the server revision and the reviewed schema, so a
        rediscovery that changes neither leaves a reviewer's If-Match valid while a
        changed schema invalidates it.
        """

        digest = sha256(
            f"{definition.id}:{definition.revision}:{definition.schema_sha256}".encode()
        ).hexdigest()
        return f'"mtool-{digest[:32]}"'

    def decide_tool_definition(
        self,
        *,
        definition_id: str,
        decision: str,
        reason: str,
        expected_etag: str,
        actor: str = "local_reviewer",
    ) -> tuple[McpToolDefinition, bool]:
        """Approve or reject one MCP tool definition.

        Returns ``(definition, changed)``. The state machine is
        ``pending -> approved | rejected``; repeating the same decision is an
        idempotent no-op, and reversing it is a conflict that needs a rediscovery
        to reset the schema binding.
        """

        if decision not in {"approved", "rejected"}:
            raise InvalidRequestError(
                code="mcp_tool.decision_invalid",
                message="MCP tool decision must be approved or rejected",
            )
        if decision == "rejected" and not reason.strip():
            raise InvalidRequestError(
                code="mcp_tool.reason_required",
                message="Rejecting an MCP tool requires a reason",
            )
        now = utc_now_text()
        changed = False
        with self._database.transaction() as connection:
            current = _read_tool_definition(connection, definition_id)
            if current is None:
                raise ResourceNotFoundError(
                    code="mcp_tool.not_found",
                    message="MCP tool definition was not found",
                )
            actual_etag = self.tool_definition_etag(current)
            if expected_etag != actual_etag:
                raise ConflictError(
                    code="mcp_tool.revision_mismatch",
                    message="The MCP tool definition changed since it was reviewed",
                    hint=f"If-Match must equal {actual_etag}",
                )
            if current.allowlist_status != "pending":
                if current.allowlist_status == decision:
                    return current, False
                raise ConflictError(
                    code="mcp_tool.already_decided",
                    message=f"This tool was already {current.allowlist_status}",
                    hint="Rediscover the server to review it again",
                )
            server = connection.execute(
                "SELECT enabled FROM configuration_resources WHERE id = ?",
                (current.server_id,),
            ).fetchone()
            if decision == "approved" and (server is None or not int(server["enabled"])):
                raise InvalidRequestError(
                    code="mcp_tool.server_disabled",
                    message="An MCP server must be enabled before its tools are approved",
                )
            approved_by = actor if decision == "approved" else None
            approved_at = now if decision == "approved" else None
            connection.execute(
                """
                UPDATE mcp_tool_definitions
                SET allowlist_status = ?, execution_allowed = ?, approved_by = ?,
                    approved_at = ?, rejection_reason = ?, updated_at = ?
                WHERE id = ?
                """,
                (
                    decision,
                    1 if decision == "approved" else 0,
                    approved_by,
                    approved_at,
                    None if decision == "approved" else reason.strip()[:2000],
                    now,
                    definition_id,
                ),
            )
            self._append_audit(
                connection,
                resource_id=current.server_id,
                kind=f"mcp_tool.{decision}",
                actor=actor,
                payload={
                    "definition_id": definition_id,
                    "server_id": current.server_id,
                    "tool_name": current.tool_name,
                    "schema_sha256": current.schema_sha256,
                    "revision": current.revision,
                    "decision": decision,
                    "reason": reason.strip()[:2000] if decision == "rejected" else None,
                },
                created_at=now,
            )
            updated = _read_tool_definition(connection, definition_id)
            changed = True
        if updated is not None:
            self._publish_tool_decision(updated, decision=decision, actor=actor)
        return updated if updated is not None else current, changed

    def mcp_tool_target(
        self,
        *,
        definition_id: str | None = None,
        tool_name: str | None = None,
        server_id: str | None = None,
    ) -> McpToolTarget:
        """Resolve an approved MCP tool into something executable.

        Anything short of an approved definition bound to an enabled, stdio MCP
        server fails closed with a stable code; nothing here silently downgrades.
        """

        with self._database.connect() as connection:
            if definition_id is not None:
                definition = _read_tool_definition(connection, definition_id)
            elif tool_name is not None:
                definition = _read_tool_definition_by_name(
                    connection, tool_name=tool_name, server_id=server_id
                )
            else:
                raise InvalidRequestError(
                    code="mcp_tool.selector_required",
                    message="An MCP tool definition_id or tool_name is required",
                )
        if definition is None:
            raise ResourceNotFoundError(
                code="mcp_tool.not_found",
                message="MCP tool definition was not found",
            )
        if definition.allowlist_status == "rejected":
            raise ConflictError(
                code="mcp_tool.rejected",
                message=f"MCP tool {definition.tool_name} was rejected by a reviewer",
            )
        if definition.allowlist_status != "approved" or not definition.execution_allowed:
            raise ConflictError(
                code="mcp_tool.not_approved",
                message=f"MCP tool {definition.tool_name} is not approved for execution",
                hint="A reviewer must approve the tool before it can run",
            )
        server = self.get(definition.server_id)
        if not server.enabled:
            raise ConflictError(
                code="mcp_tool.server_disabled",
                message="The MCP server is disabled",
            )
        transport = str(server.config.get("transport", ""))
        if transport != "stdio":
            raise InvalidRequestError(
                code="mcp_tool.transport_unsupported",
                message=f"MCP execution supports stdio servers; this one uses {transport}",
                hint="Decorate the server with a stdio bridge to run its tools from core",
            )
        command = server.config.get("command")
        if (
            not isinstance(command, list)
            or not command
            or not all(isinstance(item, str) and item for item in command)
        ):
            raise InvalidRequestError(
                code="mcp.stdio_command_invalid",
                message="stdio MCP command must be a non-empty string list",
            )
        schema_sha256 = definition.schema_sha256
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT schema_json FROM mcp_tool_definitions WHERE id = ?",
                (definition.id,),
            ).fetchone()
        schema: JsonObject = {}
        if row is not None:
            decoded = json.loads(str(row["schema_json"]))
            if isinstance(decoded, dict):
                schema = cast("JsonObject", decoded)
        timeout_seconds = server.config.get("timeout_seconds")
        timeout = (
            float(timeout_seconds)
            if isinstance(timeout_seconds, (int, float)) and not isinstance(timeout_seconds, bool)
            else 30.0
        )
        environment = self._mcp_environment(server)
        return McpToolTarget(
            definition_id=definition.id,
            server_id=server.id,
            server_name=server.name,
            environment=server.environment,
            tool_name=definition.tool_name,
            description=definition.description,
            schema=schema,
            schema_sha256=schema_sha256,
            command=tuple(str(item) for item in command),
            timeout_seconds=max(1.0, min(timeout, 300.0)),
            environment_variables=environment,
        )

    def mcp_server_timeout(self, target: McpToolTarget) -> float:
        """Return the bounded call timeout for one resolved target."""

        return max(1.0, min(target.timeout_seconds, 300.0))

    def _mcp_environment(self, server: ConfigurationRecord) -> dict[str, str]:
        """Resolve the server's environment secrets for its child process."""

        if self._core_secrets is None:
            return {}
        values: dict[str, str] = {}
        for path, reference in refs_from_json(server.secret_refs).items():
            if not path.startswith("environment."):
                continue
            name = path.split(".", 1)[1]
            try:
                values[name] = self._core_secrets.get_secret(reference.name)
            except CobbleError:
                continue
        return values

    def _publish_tool_decision(
        self, definition: McpToolDefinition, *, decision: str, actor: str
    ) -> None:
        """Record the decision after the write commits: global audit chain + stream.

        An MCP tool definition belongs to no case, so the decision goes to the
        global chain rather than a case chain. Both records are best-effort: the
        decision is already durable, and a failed append must not undo it.
        """

        payload: JsonObject = {
            "definition_id": definition.id,
            "server_id": definition.server_id,
            "tool_name": definition.tool_name,
            "schema_sha256": definition.schema_sha256,
            "decision": decision,
            "actor": actor,
        }
        if self._audit is not None:
            try:
                self._audit.append_global(kind=f"mcp_tool.{decision}", actor=actor, payload=payload)
            except CobbleError:
                _LOGGER.exception(
                    "MCP tool decision could not be audited definition_id=%s",
                    definition.id,
                )
        if self._events is None:
            return
        self._events.publish(
            event_type=f"mcp_tool.{decision}",
            subject_type="mcp_tool_definition",
            subject_id=definition.id,
            scope_kind="global",
            data=payload,
        )

    def delete(self, resource_id: str, *, expected_revision: int) -> None:
        """Delete a configuration and release its secret references.

        Refused while a project uses the resource as its default, so a project
        cannot be left pointing at something that no longer exists.
        """

        record = self.get(resource_id)
        if record.is_default:
            raise ConflictError(
                code="configuration.in_use",
                message="This ModelProfile is the environment default",
                hint="Set another ModelProfile as default before deleting this one",
            )
        if record.revision != expected_revision:
            raise _revision_conflict()
        dependents = self._project_dependents(record)
        if dependents:
            names = ", ".join(f"{name} ({project_id})" for project_id, name in dependents)
            raise ConflictError(
                code="configuration.in_use",
                message=f"This configuration is the default for project {names}",
                hint="Change the project default before deleting the configuration",
            )
        try:
            with self._database.transaction() as connection:
                cursor = connection.execute(
                    "DELETE FROM configuration_resources WHERE id = ? AND revision = ?",
                    (resource_id, expected_revision),
                )
                if cursor.rowcount != 1:
                    raise _revision_conflict()
        except sqlite3.Error as exc:
            raise StorageError("Configuration could not be deleted") from exc
        # Ordered after the delete: a stale reference only prevents the secret
        # from being deleted, while a stale resource row would still serve.
        self._release_secret_references(record)
        self._publish_secret_refs(
            record,
            "config.secret_ref_removed",
            sorted(refs_from_json(record.secret_refs)),
        )
        if self._events is not None:
            self._events.publish(
                event_type="config.deleted",
                subject_type=record.kind,
                subject_id=record.id,
                scope_kind="project" if record.project_id else "global",
                project_id=record.project_id,
                data={
                    "resource_id": record.id,
                    "kind": record.kind,
                    "name": record.name,
                    "revision": record.revision,
                    "environment": record.environment,
                },
            )

    def _project_dependents(self, record: ConfigurationRecord) -> list[tuple[str, str]]:
        """List projects that use this configuration as their default."""

        query = {
            "model_profile": "SELECT id, name FROM projects WHERE default_model_id = ?",
            "agent_profile": "SELECT id, name FROM projects WHERE default_agent_id = ?",
        }.get(record.kind)
        if query is None:
            return []
        with self._database.connect() as connection:
            rows = connection.execute(query, (record.id,)).fetchall()
        return [(str(row["id"]), str(row["name"])) for row in rows]

    def _publish_secret_refs(
        self,
        record: ConfigurationRecord,
        event_type: str,
        paths: list[str],
    ) -> None:
        """Publish that references changed: the paths, never the values."""

        if self._events is None or not paths:
            return
        self._events.publish(
            event_type=event_type,
            subject_type=record.kind,
            subject_id=record.id,
            scope_kind="project" if record.project_id else "global",
            project_id=record.project_id,
            data={
                "resource_id": record.id,
                "kind": record.kind,
                "revision": record.revision,
                "paths": cast("JsonValue", paths),
            },
        )

    def _release_secret_references(self, record: ConfigurationRecord) -> None:
        """Tell core this configuration no longer owns its secrets."""

        if self._core_secrets is None:
            return
        for reference in refs_from_json(record.secret_refs).values():
            try:
                self._core_secrets.remove_reference(
                    reference.name,
                    owner_kind="configuration",
                    owner_id=record.id,
                )
            except ResourceNotFoundError:
                # The secret is already gone; the reference went with it.
                continue

    def secret_key_names(self, record: ConfigurationRecord, field: str) -> list[str]:
        """List stored key names for a nested secret field, never its values."""

        nested = record.secret_refs.get(field)
        if not isinstance(nested, dict):
            return []
        names = [str(key) for key, value in nested.items() if isinstance(value, dict)]
        return sorted(names)

    def _write_version(
        self,
        connection: sqlite3.Connection,
        *,
        resource_id: str,
        kind: str,
        revision: int,
        config_json: str,
        secret_json: str,
        secret_refs_json: str,
        validation: JsonObject,
        created_at: str,
    ) -> None:
        validation_json, _ = encode_json_object(validation)
        connection.execute(
            """
            INSERT INTO configuration_versions (
                id, resource_id, schema_version, kind, revision, config_json,
                secret_json, secret_refs_json, validation_json, created_at
            )
            VALUES (?, ?, '1.0', ?, ?, ?, ?, ?, ?, ?)
            """,
            (
                f"cfgv_{uuid4().hex}",
                resource_id,
                kind,
                revision,
                config_json,
                secret_json,
                secret_refs_json,
                validation_json,
                created_at,
            ),
        )

    def _append_audit(
        self,
        connection: sqlite3.Connection,
        *,
        resource_id: str,
        kind: str,
        actor: str,
        payload: JsonObject,
        created_at: str,
    ) -> None:
        row = connection.execute(
            "SELECT COALESCE(MAX(seq), 0) + 1 AS seq FROM configuration_audit_events "
            "WHERE resource_id = ?",
            (resource_id,),
        ).fetchone()
        seq = 1 if row is None else int(row["seq"])
        payload_json, _ = encode_json_object(payload)
        connection.execute(
            """
            INSERT INTO configuration_audit_events (
                id, resource_id, schema_version, seq, kind, actor,
                payload_json, payload_sha256, created_at
            )
            VALUES (?, ?, '1.0', ?, ?, ?, ?, ?, ?)
            """,
            (
                f"cfga_{uuid4().hex}",
                resource_id,
                seq,
                kind,
                actor,
                payload_json,
                sha256(payload_json.encode()).hexdigest(),
                created_at,
            ),
        )


def _prefix(kind: str) -> str:
    try:
        return _RESOURCE_PREFIX[kind]
    except KeyError as exc:
        raise InvalidRequestError(
            code="configuration.kind_invalid",
            message="Configuration resource kind is invalid",
        ) from exc


def _tool_definition_from_row(row: sqlite3.Row) -> McpToolDefinition:
    return McpToolDefinition(
        id=str(row["id"]),
        server_id=str(row["server_id"]),
        revision=int(row["revision"]),
        tool_name=str(row["tool_name"]),
        description=str(row["description"]),
        schema_sha256=str(row["schema_sha256"]),
        schema=_decode_schema_json(str(row["schema_json"])),
        allowlist_status=str(row["allowlist_status"]),
        execution_allowed=bool(row["execution_allowed"]),
        approved_by=None if row["approved_by"] is None else str(row["approved_by"]),
        approved_at=None if row["approved_at"] is None else str(row["approved_at"]),
        rejection_reason=(
            None if row["rejection_reason"] is None else str(row["rejection_reason"])
        ),
        updated_at=str(row["updated_at"]),
    )


_TOOL_DEFINITION_COLUMNS = (
    "id, server_id, revision, tool_name, description, schema_sha256, schema_json, "
    "allowlist_status, execution_allowed, approved_by, approved_at, rejection_reason, updated_at"
)


def _decode_schema_json(value: str) -> JsonObject:
    try:
        decoded: object = json.loads(value)
    except json.JSONDecodeError:
        return {}
    if not isinstance(decoded, dict):
        return {}
    return cast("JsonObject", decoded)


def _read_tool_definition(
    connection: sqlite3.Connection, definition_id: str
) -> McpToolDefinition | None:
    row = connection.execute(
        f"SELECT {_TOOL_DEFINITION_COLUMNS} FROM mcp_tool_definitions WHERE id = ?",
        (definition_id,),
    ).fetchone()
    return None if row is None else _tool_definition_from_row(row)


def _read_tool_definition_by_name(
    connection: sqlite3.Connection, *, tool_name: str, server_id: str | None
) -> McpToolDefinition | None:
    if server_id is None:
        rows = connection.execute(
            f"SELECT {_TOOL_DEFINITION_COLUMNS} FROM mcp_tool_definitions "
            "WHERE tool_name = ? ORDER BY server_id LIMIT 2",
            (tool_name,),
        ).fetchall()
        if len(rows) > 1:
            raise InvalidRequestError(
                code="mcp_tool.ambiguous",
                message=f"Tool {tool_name} exists on more than one MCP server",
                hint="Pass server_id to choose one",
            )
        return None if not rows else _tool_definition_from_row(rows[0])
    row = connection.execute(
        f"SELECT {_TOOL_DEFINITION_COLUMNS} FROM mcp_tool_definitions "
        "WHERE tool_name = ? AND server_id = ?",
        (tool_name, server_id),
    ).fetchone()
    return None if row is None else _tool_definition_from_row(row)


def _read_resource(
    connection: sqlite3.Connection,
    resource_id: str,
) -> ConfigurationRecord:
    row = connection.execute(
        """
        SELECT id, kind, name, scope, project_id, environment, enabled, is_default, revision,
               config_json, secret_refs_json, created_at, updated_at
        FROM configuration_resources
        WHERE id = ?
        """,
        (resource_id,),
    ).fetchone()
    if row is None:
        raise ResourceNotFoundError(
            code="configuration.resource_not_found",
            message="Configuration resource was not found",
        )
    project_id = row["project_id"]
    return ConfigurationRecord(
        id=str(row["id"]),
        kind=str(row["kind"]),
        name=str(row["name"]),
        scope=str(row["scope"]),
        project_id=None if project_id is None else str(project_id),
        environment=str(row["environment"]),
        enabled=bool(row["enabled"]),
        is_default=bool(row["is_default"]),
        revision=int(row["revision"]),
        config=decode_json_object(str(row["config_json"])),
        # Never served from the database: secrets are resolved on demand.
        secrets={},
        secret_refs=decode_json_object(str(row["secret_refs_json"])),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
    )


def _cooldown_until(
    latest_status: str,
    recent_rows: tuple[sqlite3.Row, ...],
    checked_at: str,
) -> str | None:
    if latest_status == "succeeded":
        return None
    failures = 0
    for item in recent_rows:
        if str(item["status"]) == "succeeded":
            break
        failures += 1
    schedule = (60, 300, 1800)
    seconds = schedule[min(max(failures - 1, 0), len(schedule) - 1)]
    try:
        checked = datetime.fromisoformat(checked_at.replace("Z", "+00:00"))
    except ValueError:
        return None
    return (checked + timedelta(seconds=seconds)).astimezone(UTC).isoformat().replace("+00:00", "Z")


def _revision_conflict() -> ConflictError:
    return ConflictError(
        code="resource.revision_conflict",
        message="Configuration resource revision does not match If-Match",
    )

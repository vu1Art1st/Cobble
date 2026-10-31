"""Versioned backend resources for models, MCP servers, and agents."""

import sqlite3
from dataclasses import dataclass
from hashlib import sha256
from time import perf_counter
from typing import cast
from uuid import uuid4

from pydantic import JsonValue

from cobble.components.probes import McpProbe, ModelProfileProbe, ProbeFailure, ProbeResult
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.errors import ConflictError, InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import utc_now_text

_RESOURCE_PREFIX = {
    "model_profile": "mdp",
    "mcp_server": "mcp",
    "agent_profile": "agt",
}


@dataclass(frozen=True, slots=True)
class ConfigurationRecord:
    id: str
    kind: str
    name: str
    scope: str
    project_id: str | None
    environment: str
    enabled: bool
    revision: int
    config: JsonObject
    secrets: JsonObject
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


class ConfigurationService:
    """Persist validated versions without exposing write-only secrets."""

    def __init__(
        self,
        database: SqliteDatabase,
        *,
        model_probe: ModelProfileProbe | None = None,
        mcp_probe: McpProbe | None = None,
        events: WorkbenchEventLog | None = None,
    ) -> None:
        self._database = database
        self._model_probe = model_probe or ModelProfileProbe()
        self._mcp_probe = mcp_probe or McpProbe()
        self._events = events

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
        actor: str = "local_admin",
    ) -> ConfigurationRecord:
        resource_id = f"{_prefix(kind)}_{uuid4().hex}"
        now = utc_now_text()
        config_json, _ = encode_json_object(config)
        secret_json, _ = encode_json_object(secrets)
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO configuration_resources (
                        id, schema_version, kind, name, scope, project_id, environment,
                        enabled, revision, config_json, secret_json, created_at, updated_at
                    )
                    VALUES (?, '1.0', ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?)
                    """,
                    (
                        resource_id,
                        kind,
                        name,
                        scope,
                        project_id,
                        environment,
                        int(enabled),
                        config_json,
                        secret_json,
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
                merged_secrets = dict(current.secrets)
                merged_secrets.update(secrets_patch)
                next_revision = current.revision + 1
                config_json, _ = encode_json_object(merged)
                secret_json, _ = encode_json_object(merged_secrets)
                connection.execute(
                    """
                    UPDATE configuration_resources
                    SET name = ?, enabled = ?, revision = ?, config_json = ?,
                        secret_json = ?, updated_at = ?
                    WHERE id = ?
                    """,
                    (
                        name or current.name,
                        int(current.enabled if enabled is None else enabled),
                        next_revision,
                        config_json,
                        secret_json,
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
            details=result.details,
        )

    def list_models(self, resource_id: str) -> tuple[str, ...]:
        record = self.get(resource_id)
        if record.kind != "model_profile":
            raise InvalidRequestError(
                code="model.profile_required",
                message="Model listing requires a ModelProfile",
            )
        try:
            return self._model_probe.list_models(record)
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
                    SELECT config_json, secret_json, validation_json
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
                secret_json = str(target["secret_json"])
                validation_json = str(target["validation_json"])
                connection.execute(
                    """
                    UPDATE configuration_resources
                    SET revision = ?, config_json = ?, secret_json = ?, updated_at = ?
                    WHERE id = ?
                    """,
                    (next_revision, config_json, secret_json, now, resource_id),
                )
                connection.execute(
                    """
                    INSERT INTO configuration_versions (
                        id, resource_id, schema_version, kind, revision, config_json,
                        secret_json, validation_json, created_at
                    )
                    VALUES (?, ?, '1.0', ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        f"cfgv_{uuid4().hex}",
                        resource_id,
                        current.kind,
                        next_revision,
                        config_json,
                        secret_json,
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
                    allowlist_status = 'pending',
                    execution_allowed = 0,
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

    def credential_hint(self, record: ConfigurationRecord) -> str | None:
        value = record.secrets.get("api_key")
        if not isinstance(value, str) or len(value) < 8:
            return None
        return value[-4:]

    def credential_configured(self, record: ConfigurationRecord) -> bool:
        return any(isinstance(value, str) and bool(value) for value in record.secrets.values())

    def _write_version(
        self,
        connection: sqlite3.Connection,
        *,
        resource_id: str,
        kind: str,
        revision: int,
        config_json: str,
        secret_json: str,
        validation: JsonObject,
        created_at: str,
    ) -> None:
        validation_json, _ = encode_json_object(validation)
        connection.execute(
            """
            INSERT INTO configuration_versions (
                id, resource_id, schema_version, kind, revision, config_json,
                secret_json, validation_json, created_at
            )
            VALUES (?, ?, '1.0', ?, ?, ?, ?, ?, ?)
            """,
            (
                f"cfgv_{uuid4().hex}",
                resource_id,
                kind,
                revision,
                config_json,
                secret_json,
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


def _read_resource(
    connection: sqlite3.Connection,
    resource_id: str,
) -> ConfigurationRecord:
    row = connection.execute(
        """
        SELECT id, kind, name, scope, project_id, environment, enabled, revision,
               config_json, secret_json, created_at, updated_at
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
        revision=int(row["revision"]),
        config=decode_json_object(str(row["config_json"])),
        secrets=decode_json_object(str(row["secret_json"])),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
    )


def _revision_conflict() -> ConflictError:
    return ConflictError(
        code="resource.revision_conflict",
        message="Configuration resource revision does not match If-Match",
    )

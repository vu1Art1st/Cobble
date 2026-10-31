"""Versioned backend resources for models, MCP servers, and agents."""

import sqlite3
from dataclasses import dataclass
from hashlib import sha256
from uuid import uuid4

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


class ConfigurationService:
    """Persist validated versions without exposing write-only secrets."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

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
        return self.get(resource_id)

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
        return self.get(resource_id)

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

    def validate(self, resource_id: str) -> ConfigurationValidation:
        record = self.get(resource_id)
        errors: list[str] = []
        if record.kind == "agent_profile":
            model_id = record.config.get("model_profile_id")
            if not isinstance(model_id, str):
                errors.append("AgentProfile requires model_profile_id")
            else:
                try:
                    model = self.get(model_id)
                except ResourceNotFoundError:
                    errors.append("AgentProfile references a missing ModelProfile")
                else:
                    if model.kind != "model_profile":
                        errors.append("AgentProfile model_profile_id is not a ModelProfile")
            allowlist = record.config.get("tool_allowlist")
            if record.config.get("permission_mode") == "read_only" and allowlist:
                errors.append("read_only AgentProfile cannot expose execution tools")
        if record.kind == "mcp_server":
            transport = record.config.get("transport")
            if transport == "stdio" and not record.config.get("command"):
                errors.append("stdio McpServer requires command")
            if transport in {"http", "sse"} and not record.config.get("url"):
                errors.append("http/sse McpServer requires url")
        if record.kind == "model_profile":
            if not record.config.get("base_url"):
                errors.append("ModelProfile requires base_url")
            if not record.config.get("model"):
                errors.append("ModelProfile requires model")
        return ConfigurationValidation(
            valid=not errors,
            healthy=not errors,
            tools=(),
            errors=tuple(errors),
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

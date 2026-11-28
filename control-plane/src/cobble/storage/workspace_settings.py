"""Durable workspace settings with an explicit revision and version history."""

import sqlite3
from dataclasses import dataclass

from cobble.errors import ConflictError, InvalidRequestError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import require_text, utc_now_text

_ENVIRONMENTS = frozenset({"production", "test"})


@dataclass(frozen=True, slots=True)
class WorkspaceSettingsRecord:
    """The enforced settings of one environment at one revision."""

    id: str
    environment: str
    schema_version: str
    revision: int
    values: JsonObject
    created_at: str
    updated_at: str


@dataclass(frozen=True, slots=True)
class WorkspaceSettingsVersionRecord:
    """One historical revision of a settings row."""

    id: str
    settings_id: str
    revision: int
    values: JsonObject
    actor: str
    created_at: str


def settings_id(environment: str) -> str:
    """Return the stable id of one environment's settings row."""

    return f"wset_{_require_environment(environment)}"


def _require_environment(environment: str) -> str:
    value = require_text(environment, field="settings_environment", max_length=64)
    if value not in _ENVIRONMENTS:
        raise InvalidRequestError(
            code="settings.environment_invalid",
            message="Workspace settings environment must be production or test",
        )
    return value


class WorkspaceSettingsRepository:
    """Read and version the enforced workspace settings."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def get(self, environment: str) -> WorkspaceSettingsRecord:
        """Return the stored settings, defaulting to an empty first revision."""

        normalized = _require_environment(environment)
        try:
            with self._database.connect() as connection:
                row = connection.execute(
                    "SELECT * FROM workspace_settings WHERE environment = ?",
                    (normalized,),
                ).fetchone()
                if row is not None:
                    return _record(row)
                # Nothing was ever written: report revision 0 with no values, so
                # the caller can still make an optimistic-concurrency write.
                now = utc_now_text()
                return WorkspaceSettingsRecord(
                    id=settings_id(normalized),
                    environment=normalized,
                    schema_version="1.0",
                    revision=0,
                    values={},
                    created_at=now,
                    updated_at=now,
                )
        except sqlite3.Error as exc:
            raise StorageError("Workspace settings could not be read") from exc

    def write(
        self,
        *,
        environment: str,
        values: JsonObject,
        expected_revision: int,
        actor: str,
    ) -> WorkspaceSettingsRecord:
        """Persist one new revision, refusing a stale `expected_revision`."""

        normalized = _require_environment(environment)
        normalized_actor = require_text(actor, field="settings_actor", max_length=128)
        resource_id = settings_id(normalized)
        now = utc_now_text()
        encoded, _ = encode_json_object(values)
        try:
            with self._database.transaction() as connection:
                row = connection.execute(
                    "SELECT revision FROM workspace_settings WHERE environment = ?",
                    (normalized,),
                ).fetchone()
                current = 0 if row is None else int(row["revision"])
                if current != expected_revision:
                    raise ConflictError(
                        code="settings.revision_conflict",
                        message="Workspace settings were changed by another writer",
                        hint=f"expected revision {expected_revision}, current revision {current}",
                    )
                revision = current + 1
                if row is None:
                    connection.execute(
                        """
                        INSERT INTO workspace_settings (
                            id, schema_version, environment, revision, values_json,
                            created_at, updated_at
                        ) VALUES (?, '1.0', ?, ?, ?, ?, ?)
                        """,
                        (resource_id, normalized, revision, encoded, now, now),
                    )
                else:
                    connection.execute(
                        """
                        UPDATE workspace_settings
                        SET revision = ?, values_json = ?, updated_at = ?
                        WHERE environment = ?
                        """,
                        (revision, encoded, now, normalized),
                    )
                connection.execute(
                    """
                    INSERT INTO workspace_settings_versions (
                        id, settings_id, schema_version, revision, values_json,
                        actor, created_at
                    ) VALUES (?, ?, '1.0', ?, ?, ?, ?)
                    """,
                    (
                        f"wsv_{resource_id}_{revision}",
                        resource_id,
                        revision,
                        encoded,
                        normalized_actor,
                        now,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Workspace settings could not be written") from exc
        return self.get(normalized)

    def versions(
        self, environment: str, *, limit: int = 50
    ) -> list[WorkspaceSettingsVersionRecord]:
        """Return the revision history, newest first."""

        normalized = _require_environment(environment)
        if limit < 1 or limit > 200:
            raise StorageError("Workspace settings version limit is invalid")
        try:
            with self._database.connect() as connection:
                rows = connection.execute(
                    """
                    SELECT * FROM workspace_settings_versions
                    WHERE settings_id = ?
                    ORDER BY revision DESC
                    LIMIT ?
                    """,
                    (settings_id(normalized), limit),
                ).fetchall()
        except sqlite3.Error as exc:
            raise StorageError("Workspace settings versions could not be read") from exc
        return [_version(row) for row in rows]


def _record(row: sqlite3.Row) -> WorkspaceSettingsRecord:
    return WorkspaceSettingsRecord(
        id=str(row["id"]),
        environment=str(row["environment"]),
        schema_version=str(row["schema_version"]),
        revision=int(row["revision"]),
        values=decode_json_object(row["values_json"]),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
    )


def _version(row: sqlite3.Row) -> WorkspaceSettingsVersionRecord:
    return WorkspaceSettingsVersionRecord(
        id=str(row["id"]),
        settings_id=str(row["settings_id"]),
        revision=int(row["revision"]),
        values=decode_json_object(row["values_json"]),
        actor=str(row["actor"]),
        created_at=str(row["created_at"]),
    )

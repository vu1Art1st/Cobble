"""Append-only Context Policy revision persistence."""

import sqlite3
from dataclasses import dataclass
from hashlib import sha256
from typing import cast

from cobble.errors import ConfigurationError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import utc_now_text


@dataclass(frozen=True, slots=True)
class ContextPolicyRecord:
    """One immutable Context Policy revision."""

    id: str
    schema_version: str
    policy_id: str
    version: int
    policy: JsonObject
    policy_sha256: str
    created_by: str
    created_at: str


class ContextPolicyRepository:
    """Create and read immutable Context Policy revisions."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def ensure_version(
        self,
        *,
        policy_id: str,
        version: int,
        policy_values: JsonObject,
        created_by: str,
    ) -> ContextPolicyRecord:
        """Ensure one configured seed revision exists without changing it."""

        policy = _policy_document(policy_id, version, policy_values)
        policy_json, policy_sha256 = encode_json_object(policy)
        try:
            with self._database.transaction() as connection:
                row = _select_version(connection, policy_id, version)
                if row is not None:
                    existing = _row_to_context_policy(row)
                    if existing.policy_sha256 != policy_sha256:
                        raise ConfigurationError(
                            "Context Policy seed conflicts with an existing revision",
                        )
                    return existing
                return _insert_revision(
                    connection,
                    policy_id=policy_id,
                    version=version,
                    policy=policy,
                    policy_json=policy_json,
                    policy_sha256=policy_sha256,
                    created_by=created_by,
                )
        except sqlite3.Error as exc:
            raise StorageError("Context Policy revision could not be stored") from exc

    def append_next(
        self,
        *,
        policy_id: str,
        policy_values: JsonObject,
        created_by: str,
    ) -> ContextPolicyRecord:
        """Append a new revision with the next policy version."""

        try:
            with self._database.transaction() as connection:
                row = connection.execute(
                    """
                    SELECT version
                    FROM context_policies
                    WHERE policy_id = ?
                    ORDER BY version DESC
                    LIMIT 1
                    """,
                    (policy_id,),
                ).fetchone()
                version = 1 if row is None else int(row["version"]) + 1
                policy = _policy_document(policy_id, version, policy_values)
                policy_json, policy_sha256 = encode_json_object(policy)
                return _insert_revision(
                    connection,
                    policy_id=policy_id,
                    version=version,
                    policy=policy,
                    policy_json=policy_json,
                    policy_sha256=policy_sha256,
                    created_by=created_by,
                )
        except sqlite3.Error as exc:
            raise StorageError("Context Policy revision could not be appended") from exc

    def get_latest(self, policy_id: str) -> ContextPolicyRecord | None:
        """Return the active revision for one policy ID."""

        with self._database.connect() as connection:
            row = connection.execute(
                f"{_SELECT_CONTEXT_POLICY} WHERE policy_id = ? ORDER BY version DESC LIMIT 1",
                (policy_id,),
            ).fetchone()
        return None if row is None else _row_to_context_policy(row)


def _select_version(
    connection: sqlite3.Connection,
    policy_id: str,
    version: int,
) -> sqlite3.Row | None:
    return cast(
        "sqlite3.Row | None",
        connection.execute(
            f"{_SELECT_CONTEXT_POLICY} WHERE policy_id = ? AND version = ?",
            (policy_id, version),
        ).fetchone(),
    )


def _insert_revision(
    connection: sqlite3.Connection,
    *,
    policy_id: str,
    version: int,
    policy: JsonObject,
    policy_json: str,
    policy_sha256: str,
    created_by: str,
) -> ContextPolicyRecord:
    revision_id = _context_policy_id(policy_id, version, policy_sha256)
    created_at = utc_now_text()
    connection.execute(
        """
        INSERT INTO context_policies (
            id,
            schema_version,
            policy_id,
            version,
            policy_json,
            policy_sha256,
            created_by,
            created_at
        )
        VALUES (?, '1.0', ?, ?, ?, ?, ?, ?)
        """,
        (
            revision_id,
            policy_id,
            version,
            policy_json,
            policy_sha256,
            created_by,
            created_at,
        ),
    )
    return ContextPolicyRecord(
        id=revision_id,
        schema_version="1.0",
        policy_id=policy_id,
        version=version,
        policy=policy,
        policy_sha256=policy_sha256,
        created_by=created_by,
        created_at=created_at,
    )


def _policy_document(
    policy_id: str,
    version: int,
    policy_values: JsonObject,
) -> JsonObject:
    reserved = {"schema_version", "policy_id", "version"}
    if reserved.intersection(policy_values):
        raise ConfigurationError("Context Policy values contain reserved metadata")
    return {
        "schema_version": "1.0",
        "policy_id": policy_id,
        "version": version,
        **policy_values,
    }


def _context_policy_id(policy_id: str, version: int, policy_sha256: str) -> str:
    material = f"{policy_id}\x00{version}\x00{policy_sha256}"
    return f"ctxp_{sha256(material.encode('utf-8')).hexdigest()}"


_SELECT_CONTEXT_POLICY = """
SELECT
    id,
    schema_version,
    policy_id,
    version,
    policy_json,
    policy_sha256,
    created_by,
    created_at
FROM context_policies
"""


def _row_to_context_policy(row: sqlite3.Row) -> ContextPolicyRecord:
    policy = _decode_policy(str(row["policy_json"]))
    return ContextPolicyRecord(
        id=str(row["id"]),
        schema_version=str(row["schema_version"]),
        policy_id=str(row["policy_id"]),
        version=int(row["version"]),
        policy=policy,
        policy_sha256=str(row["policy_sha256"]),
        created_by=str(row["created_by"]),
        created_at=str(row["created_at"]),
    )


def _decode_policy(value: str) -> JsonObject:
    try:
        return decode_json_object(value)
    except (TypeError, ValueError) as exc:
        raise StorageError("Stored Context Policy revision is invalid") from exc

"""Immutable Prompt version registration and lookup."""

import sqlite3
from dataclasses import dataclass
from hashlib import sha256

from cobble.errors import ConfigurationError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.values import utc_now_text


@dataclass(frozen=True, slots=True)
class PromptVersionInput:
    """One verified Prompt template awaiting registration."""

    schema_version: str
    template_id: str
    role: str
    version: str
    template_sha256: str
    template_json: str


@dataclass(frozen=True, slots=True)
class PromptVersionRecord:
    """One immutable registered Prompt version."""

    id: str
    schema_version: str
    template_id: str
    role: str
    version: str
    template_sha256: str
    template_json: str
    status: str
    created_at: str


class PromptVersionRepository:
    """Register immutable Prompt versions exactly once."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def register_many(
        self,
        versions: tuple[PromptVersionInput, ...],
    ) -> tuple[PromptVersionRecord, ...]:
        """Insert verified versions atomically and preserve existing rows."""

        keys = {(item.role, item.version) for item in versions}
        if len(keys) != len(versions):
            raise ConfigurationError("Prompt lock contains a duplicate role version")
        records: list[PromptVersionRecord] = []
        try:
            with self._database.transaction() as connection:
                for item in versions:
                    record = self._register_one(connection, item)
                    records.append(record)
        except sqlite3.Error as exc:
            raise StorageError("Prompt versions could not be registered") from exc
        return tuple(records)

    def list_all(self) -> tuple[PromptVersionRecord, ...]:
        """List every registered Prompt version."""

        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT
                    id,
                    schema_version,
                    template_id,
                    role,
                    version,
                    template_sha256,
                    template_json,
                    status,
                    created_at
                FROM prompt_versions
                ORDER BY created_at, role, version
                """
            ).fetchall()
        return tuple(_row_to_prompt_version(row) for row in rows)

    def _register_one(
        self,
        connection: sqlite3.Connection,
        item: PromptVersionInput,
    ) -> PromptVersionRecord:
        row = connection.execute(
            """
            SELECT
                id,
                schema_version,
                template_id,
                role,
                version,
                template_sha256,
                template_json,
                status,
                created_at
            FROM prompt_versions
            WHERE role = ? AND version = ?
            """,
            (item.role, item.version),
        ).fetchone()
        if row is not None:
            existing = _row_to_prompt_version(row)
            if (
                existing.template_id != item.template_id
                or existing.template_sha256 != item.template_sha256
                or existing.template_json != item.template_json
            ):
                raise ConfigurationError(
                    "Registered Prompt version conflicts with the checked-in template",
                    hint="Publish a new Prompt version instead of changing an existing one",
                )
            return existing
        prompt_version_id = _prompt_version_id(item)
        created_at = utc_now_text()
        connection.execute(
            """
            INSERT INTO prompt_versions (
                id,
                schema_version,
                template_id,
                role,
                version,
                template_sha256,
                template_json,
                status,
                created_at
            )
            VALUES (?, ?, ?, ?, ?, ?, ?, 'active', ?)
            """,
            (
                prompt_version_id,
                item.schema_version,
                item.template_id,
                item.role,
                item.version,
                item.template_sha256,
                item.template_json,
                created_at,
            ),
        )
        return PromptVersionRecord(
            id=prompt_version_id,
            schema_version=item.schema_version,
            template_id=item.template_id,
            role=item.role,
            version=item.version,
            template_sha256=item.template_sha256,
            template_json=item.template_json,
            status="active",
            created_at=created_at,
        )


def _prompt_version_id(item: PromptVersionInput) -> str:
    material = f"{item.role}\x00{item.version}\x00{item.template_sha256}"
    return f"pv_{sha256(material.encode('utf-8')).hexdigest()}"


def _row_to_prompt_version(row: sqlite3.Row) -> PromptVersionRecord:
    return PromptVersionRecord(
        id=str(row["id"]),
        schema_version=str(row["schema_version"]),
        template_id=str(row["template_id"]),
        role=str(row["role"]),
        version=str(row["version"]),
        template_sha256=str(row["template_sha256"]),
        template_json=str(row["template_json"]),
        status=str(row["status"]),
        created_at=str(row["created_at"]),
    )

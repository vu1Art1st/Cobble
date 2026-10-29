"""Checksummed SQL migration application and rollback."""

import re
import sqlite3
from dataclasses import dataclass
from datetime import UTC, datetime
from hashlib import sha256
from pathlib import Path

from cobble.errors import MigrationError
from cobble.storage.database import SqliteDatabase

_MIGRATION_PATTERN = re.compile(r"^(?P<version>\d{4})_(?P<name>[a-z0-9_]+)\.sql$")


@dataclass(frozen=True, slots=True)
class MigrationStatus:
    """One applied or pending migration."""

    version: int
    name: str
    checksum: str
    applied_at: str | None


@dataclass(frozen=True, slots=True)
class _MigrationDefinition:
    version: int
    name: str
    checksum: str
    up_sql: str
    down_sql: str


class MigrationRunner:
    """Apply ordered migration files and verify their checksums."""

    def __init__(self, database: SqliteDatabase, migrations_path: Path) -> None:
        self._database = database
        self._migrations_path = migrations_path

    def apply_pending(self) -> tuple[MigrationStatus, ...]:
        """Apply all pending migrations in order."""

        definitions = self._load_definitions()
        self._ensure_metadata_table()
        with self._database.transaction() as connection:
            applied = self._read_applied(connection)
            self._verify_checksums(definitions, applied)
            for definition in definitions:
                if definition.version not in applied:
                    self._apply_definition(connection, definition)
        return self.status()

    def status(self) -> tuple[MigrationStatus, ...]:
        """Return every known migration with its applied state."""

        definitions = self._load_definitions()
        self._ensure_metadata_table()
        with self._database.connect() as connection:
            applied = self._read_applied(connection)
        self._verify_checksums(definitions, applied)
        return tuple(
            MigrationStatus(
                version=definition.version,
                name=definition.name,
                checksum=definition.checksum,
                applied_at=applied.get(definition.version),
            )
            for definition in definitions
        )

    def verify(self) -> tuple[MigrationStatus, ...]:
        """Reject missing or edited applied migrations."""

        return self.status()

    def rollback_latest(self) -> MigrationStatus | None:
        """Roll back the latest applied migration through its down script."""

        definitions = self._load_definitions()
        applied = [item for item in self.verify() if item.applied_at is not None]
        if not applied:
            return None
        latest = applied[-1]
        definition = next(item for item in definitions if item.version == latest.version)
        with self._database.transaction() as connection:
            self._execute_script(connection, definition.down_sql)
            connection.execute(
                "DELETE FROM schema_migrations WHERE version = ?",
                (definition.version,),
            )
        return MigrationStatus(
            version=latest.version,
            name=latest.name,
            checksum=latest.checksum,
            applied_at=None,
        )

    def _load_definitions(self) -> tuple[_MigrationDefinition, ...]:
        if not self._migrations_path.is_dir():
            raise MigrationError(
                "Migration directory was not found",
                hint="Check storage.migrations_path",
            )
        definitions: list[_MigrationDefinition] = []
        for up_path in sorted(self._migrations_path.glob("*.sql")):
            if up_path.name.endswith(".down.sql"):
                continue
            match = _MIGRATION_PATTERN.match(up_path.name)
            if match is None:
                raise MigrationError(
                    "Migration filename is invalid",
                    hint="Use NNNN_name.sql and NNNN_name.down.sql",
                )
            definitions.append(self._read_definition(up_path, match))
        if not definitions:
            raise MigrationError("No schema migrations were found")
        versions = [item.version for item in definitions]
        if versions != list(range(1, len(definitions) + 1)):
            raise MigrationError(
                "Schema migration versions must start at 0001 and be contiguous",
            )
        return tuple(definitions)

    def _read_definition(
        self,
        up_path: Path,
        match: re.Match[str],
    ) -> _MigrationDefinition:
        down_path = up_path.with_name(f"{up_path.stem}.down.sql")
        if not down_path.is_file():
            raise MigrationError(
                "Migration rollback script was not found",
                hint=f"Add {down_path.name}",
            )
        try:
            up_bytes = up_path.read_bytes()
            down_sql = down_path.read_text(encoding="utf-8")
            up_sql = up_bytes.decode("utf-8")
        except (OSError, UnicodeDecodeError) as exc:
            raise MigrationError("Migration file could not be read") from exc
        return _MigrationDefinition(
            version=int(match.group("version")),
            name=match.group("name"),
            checksum=sha256(up_bytes).hexdigest(),
            up_sql=up_sql,
            down_sql=down_sql,
        )

    def _ensure_metadata_table(self) -> None:
        with self._database.transaction() as connection:
            connection.execute(
                """
                CREATE TABLE IF NOT EXISTS schema_migrations (
                    version INTEGER PRIMARY KEY,
                    name TEXT NOT NULL,
                    checksum TEXT NOT NULL,
                    applied_at TEXT NOT NULL
                ) STRICT
                """
            )

    def _read_applied(self, connection: sqlite3.Connection) -> dict[int, str]:
        rows = connection.execute(
            """
            SELECT version, applied_at
            FROM schema_migrations
            ORDER BY version
            """
        ).fetchall()
        return {int(row["version"]): str(row["applied_at"]) for row in rows}

    def _verify_checksums(
        self,
        definitions: tuple[_MigrationDefinition, ...],
        applied: dict[int, str],
    ) -> None:
        definition_by_version = {item.version: item for item in definitions}
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT version, checksum
                FROM schema_migrations
                ORDER BY version
                """
            ).fetchall()
        for row in rows:
            version = int(row["version"])
            definition = definition_by_version.get(version)
            if definition is None or definition.checksum != str(row["checksum"]):
                raise MigrationError(
                    "Applied schema migration does not match its source file",
                    hint="Restore the original migration and add a new version instead",
                )
        if set(applied) - set(definition_by_version):
            raise MigrationError("Applied schema migration source file is missing")

    def _apply_definition(
        self,
        connection: sqlite3.Connection,
        definition: _MigrationDefinition,
    ) -> None:
        self._execute_script(connection, definition.up_sql)
        connection.execute(
            """
            INSERT INTO schema_migrations (version, name, checksum, applied_at)
            VALUES (?, ?, ?, ?)
            """,
            (
                definition.version,
                definition.name,
                definition.checksum,
                datetime.now(UTC).isoformat(),
            ),
        )

    def _execute_script(self, connection: sqlite3.Connection, script: str) -> None:
        try:
            for statement in _iter_sql_statements(script):
                connection.execute(statement)
        except sqlite3.Error as exc:
            raise MigrationError(
                "Schema migration SQL failed",
                hint="Inspect the migration and restore the previous database snapshot",
            ) from exc


def _iter_sql_statements(script: str) -> tuple[str, ...]:
    statements: list[str] = []
    buffer = ""
    for line in script.splitlines(keepends=True):
        buffer += line
        if sqlite3.complete_statement(buffer):
            statement = buffer.strip()
            if statement:
                statements.append(statement)
            buffer = ""
    if buffer.strip() and not _is_comment_only(buffer):
        raise MigrationError("Migration contains an incomplete SQL statement")
    return tuple(statements)


def _is_comment_only(value: str) -> bool:
    meaningful = [line.strip() for line in value.splitlines()]
    return all(not line or line.startswith("--") for line in meaningful)

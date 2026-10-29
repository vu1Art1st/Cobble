"""SQLite connection lifecycle and transaction boundaries."""

import sqlite3
from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path

from cobble.errors import StorageError
from cobble.settings import StorageSettings


class SqliteDatabase:
    """Create configured short-lived SQLite connections."""

    def __init__(self, path: Path, busy_timeout_ms: int) -> None:
        self._path = path
        self._busy_timeout_ms = busy_timeout_ms

    @classmethod
    def from_settings(cls, settings: StorageSettings) -> "SqliteDatabase":
        """Build a database from validated storage settings."""

        return cls(settings.sqlite_path, settings.busy_timeout_ms)

    @property
    def path(self) -> Path:
        """Return the configured database path."""

        return self._path

    @contextmanager
    def connect(self) -> Iterator[sqlite3.Connection]:
        """Open a configured connection and always close it."""

        self._path.parent.mkdir(parents=True, exist_ok=True)
        try:
            connection = sqlite3.connect(
                self._path,
                timeout=self._busy_timeout_ms / 1000,
                isolation_level=None,
            )
        except sqlite3.Error as exc:
            raise StorageError("SQLite connection could not be opened") from exc
        try:
            connection.row_factory = sqlite3.Row
            self._configure(connection)
            yield connection
        finally:
            connection.close()

    @contextmanager
    def transaction(self) -> Iterator[sqlite3.Connection]:
        """Run work in an explicit immediate transaction."""

        with self.connect() as connection:
            connection.execute("BEGIN IMMEDIATE")
            try:
                yield connection
                connection.execute("COMMIT")
            except BaseException:
                connection.execute("ROLLBACK")
                raise

    def ping(self) -> None:
        """Verify that SQLite is reachable."""

        with self.connect() as connection:
            connection.execute("SELECT 1").fetchone()

    def _configure(self, connection: sqlite3.Connection) -> None:
        try:
            connection.execute("PRAGMA foreign_keys = ON")
            connection.execute(f"PRAGMA busy_timeout = {self._busy_timeout_ms:d}")
            connection.execute("PRAGMA journal_mode = WAL")
            connection.execute("PRAGMA synchronous = NORMAL")
        except sqlite3.Error as exc:
            raise StorageError("SQLite connection configuration failed") from exc

from pathlib import Path

from cobble.storage.database import SqliteDatabase


def test_database_applies_sqlite_safety_pragmas(work_tmp_path: Path) -> None:
    database = SqliteDatabase(work_tmp_path / "cairnre.sqlite3", 2500)

    with database.connect() as connection:
        foreign_keys = connection.execute("PRAGMA foreign_keys").fetchone()[0]
        journal_mode = connection.execute("PRAGMA journal_mode").fetchone()[0]
        busy_timeout = connection.execute("PRAGMA busy_timeout").fetchone()[0]

    assert foreign_keys == 1
    assert journal_mode == "wal"
    assert busy_timeout == 2500

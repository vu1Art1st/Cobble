from pathlib import Path

import pytest

from cobble.errors import MigrationError
from cobble.settings import SettingsStore
from cobble.storage.database import SqliteDatabase
from cobble.storage.migrations import MigrationRunner


def _write_migration(migrations_path: Path) -> Path:
    migrations_path.mkdir()
    up_path = migrations_path / "0001_create_items.sql"
    up_path.write_text(
        """
CREATE TABLE items (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL
) STRICT;
""".lstrip(),
        encoding="utf-8",
    )
    (migrations_path / "0001_create_items.down.sql").write_text(
        "DROP TABLE items;\n",
        encoding="utf-8",
    )
    return up_path


def _build_runner(work_tmp_path: Path) -> tuple[MigrationRunner, Path, SqliteDatabase]:
    migrations_path = work_tmp_path / "migrations"
    up_path = _write_migration(migrations_path)
    database = SqliteDatabase(work_tmp_path / "cobble.sqlite3", 2500)
    return MigrationRunner(database, migrations_path), up_path, database


def test_migrations_apply_and_verify_in_order(work_tmp_path: Path) -> None:
    runner, _, database = _build_runner(work_tmp_path)

    applied = runner.apply_pending()
    verified = runner.verify()

    assert applied[0].version == 1
    assert applied[0].applied_at is not None
    assert verified == applied
    with database.connect() as connection:
        table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'items'"
        ).fetchone()
    assert table is not None


def test_migration_checksum_tampering_is_rejected(work_tmp_path: Path) -> None:
    runner, up_path, _ = _build_runner(work_tmp_path)
    runner.apply_pending()
    up_path.write_text(f"{up_path.read_text(encoding='utf-8')}\n-- changed\n", encoding="utf-8")

    with pytest.raises(MigrationError) as raised:
        runner.verify()

    assert raised.value.code == "storage.migration_invalid"


def test_rollback_latest_runs_down_script(work_tmp_path: Path) -> None:
    runner, _, database = _build_runner(work_tmp_path)
    runner.apply_pending()

    rolled_back = runner.rollback_latest()
    statuses = runner.status()

    assert rolled_back is not None
    assert rolled_back.applied_at is None
    assert statuses[0].applied_at is None
    with database.connect() as connection:
        table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'items'"
        ).fetchone()
    assert table is None


def test_migration_requires_down_script(work_tmp_path: Path) -> None:
    migrations_path = work_tmp_path / "migrations"
    migrations_path.mkdir()
    (migrations_path / "0001_create_items.sql").write_text(
        "CREATE TABLE items (id TEXT PRIMARY KEY) STRICT;\n",
        encoding="utf-8",
    )
    runner = MigrationRunner(
        SqliteDatabase(work_tmp_path / "cobble.sqlite3", 2500),
        migrations_path,
    )

    with pytest.raises(MigrationError) as raised:
        runner.apply_pending()

    assert "rollback script" in raised.value.message


def test_latest_migrations_roll_back_and_reapply(
    settings_store: SettingsStore,
) -> None:
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    runner = MigrationRunner(database, Path(__file__).resolve().parents[1] / "migrations")
    runner.apply_pending()

    for expected_version in (32, 31, 30, 29, 28, 27, 26, 25, 24, 23, 22, 21, 20, 19, 18, 17, 16):
        phase_two_rollback = runner.rollback_latest()
        assert phase_two_rollback is not None
        assert phase_two_rollback.version == expected_version

    with database.connect() as connection:
        project_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'projects'"
        ).fetchone()
        idempotency_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'idempotency_records'"
        ).fetchone()
    assert project_table is None
    assert idempotency_table is None

    report_rollback = runner.rollback_latest()
    assert report_rollback is not None
    assert report_rollback.version == 15
    with database.connect() as connection:
        report_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'reports'"
        ).fetchone()
    assert report_table is None
    configuration_rollback = runner.rollback_latest()

    assert configuration_rollback is not None
    assert configuration_rollback.version == 14
    with database.connect() as connection:
        configuration_table = connection.execute(
            "SELECT name FROM sqlite_master "
            "WHERE type = 'table' AND name = 'configuration_resources'"
        ).fetchone()
    assert configuration_table is None

    environment_rollback = runner.rollback_latest()
    assert environment_rollback is not None
    assert environment_rollback.version == 13
    with database.connect() as connection:
        environment_column = connection.execute(
            "SELECT name FROM pragma_table_info('cases') WHERE name = 'environment'"
        ).fetchone()
        checkpoint_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'task_checkpoints'"
        ).fetchone()
        usage_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'llm_calls'"
        ).fetchone()
    assert environment_column is None
    assert checkpoint_table is not None
    assert usage_table is not None

    checkpoint_schema_rollback = runner.rollback_latest()
    assert checkpoint_schema_rollback is not None
    assert checkpoint_schema_rollback.version == 12
    with database.connect() as connection:
        checkpoint_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'task_checkpoints'"
        ).fetchone()
        usage_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'llm_calls'"
        ).fetchone()
    assert checkpoint_table is not None
    assert usage_table is not None

    usage_rollback = runner.rollback_latest()
    assert usage_rollback is not None
    assert usage_rollback.version == 11
    with database.connect() as connection:
        intent_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'task_intents'"
        ).fetchone()
        usage_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'llm_calls'"
        ).fetchone()
    assert intent_table is None
    assert usage_table is None

    checkpoint_rollback = runner.rollback_latest()
    assert checkpoint_rollback is not None
    assert checkpoint_rollback.version == 10
    with database.connect() as connection:
        checkpoint_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'task_checkpoints'"
        ).fetchone()
        agent_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'agent_sessions'"
        ).fetchone()
    assert checkpoint_table is None
    assert agent_table is not None

    agent_rollback = runner.rollback_latest()
    assert agent_rollback is not None
    assert agent_rollback.version == 9
    with database.connect() as connection:
        agent_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'agent_sessions'"
        ).fetchone()
    assert agent_table is None

    context_rollback = runner.rollback_latest()
    assert context_rollback is not None
    assert context_rollback.version == 8
    with database.connect() as connection:
        plan_table = connection.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'context_plans'"
        ).fetchone()
    assert plan_table is None

    reapplied = runner.apply_pending()
    assert reapplied[-1].version == 32
    assert reapplied[-1].applied_at is not None


def test_project_challenge_backfill_is_stable_and_replay_safe(
    settings_store: SettingsStore,
) -> None:
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    runner = MigrationRunner(database, Path(__file__).resolve().parents[1] / "migrations")
    runner.apply_pending()
    # Roll back to before the Project/Challenge migration: 32..16 must go.
    for _ in range(17):
        runner.rollback_latest()

    with database.connect() as connection:
        connection.execute(
            """
            INSERT INTO cases (
                id, schema_version, name, scope, status, environment, created_at, updated_at
            )
            VALUES ('case_00000000000000000000000000000001', '1.0', 'Legacy PCAP',
                    'legacy scope', 'active', 'production',
                    '2026-10-31T00:00:00Z', '2026-10-31T00:00:00Z')
            """
        )

    runner.apply_pending()
    runner.apply_pending()
    with database.connect() as connection:
        case = connection.execute(
            "SELECT project_id, challenge_id FROM cases "
            "WHERE id = 'case_00000000000000000000000000000001'"
        ).fetchone()
        challenges = connection.execute(
            "SELECT id, source, source_id, source_hash, projection_version, environment "
            "FROM challenges WHERE source_id = 'case_00000000000000000000000000000001'"
        ).fetchall()
        view = connection.execute(
            "SELECT challenge_id FROM legacy_case_projection "
            "WHERE case_id = 'case_00000000000000000000000000000001'"
        ).fetchone()

    assert case is not None
    assert case["project_id"] == "prj_legacy_production"
    assert case["challenge_id"] == "chal_legacy_00000000000000000000000000000001"
    assert len(challenges) == 1
    assert challenges[0]["source"] == "legacy_case_projection"
    assert challenges[0]["projection_version"] == "legacy-case-v1"
    assert challenges[0]["environment"] == "production"
    assert view is not None
    assert view["challenge_id"] == case["challenge_id"]

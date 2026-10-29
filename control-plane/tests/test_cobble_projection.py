import json

from cobble.components.cobble_projection import CobbleProjection
from cobble.settings import SettingsStore
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.database import SqliteDatabase
from cobble.storage.evidence import EvidenceStore
from cobble.storage.migrations import MigrationRunner


def build_projection(settings_store: SettingsStore) -> tuple[CobbleProjection, SettingsStore]:
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    migrations = MigrationRunner(database, storage.migrations_path)
    artifacts = ArtifactStore(database, storage)
    evidence = EvidenceStore(database, artifacts, storage)
    return CobbleProjection(
        database=database,
        artifacts=artifacts,
        evidence=evidence,
        migrations=migrations,
    ), settings_store


def test_import_bundle_is_idempotent_and_case_scoped(settings_store, work_tmp_path):
    root = work_tmp_path / "bundle"
    root.mkdir()
    (root / "challenge.json").write_text(
        json.dumps(
            {
                "title": "dropbear",
                "category": "reverse",
                "score": 150,
                "description": "Recover the password.",
                "flag_format": "flag{...}",
                "attachments": ["binary.elf"],
            }
        ),
        encoding="utf-8",
    )
    (root / "binary.elf").write_bytes(b"ELF sample")

    projection, store = build_projection(settings_store)
    first = projection.import_bundle(root)
    second = projection.import_bundle(root)

    assert first.case_id == second.case_id
    assert first.case_id.startswith("case_")
    assert len(first.artifact_ids) == 1
    assert second.artifact_ids == ()
    storage = store.get_storage()
    artifacts = ArtifactStore(SqliteDatabase.from_settings(storage), storage)
    assert artifacts.read_bytes(first.case_id, first.artifact_ids[0]) == b"ELF sample"


def test_import_bundle_rejects_traversal(settings_store, work_tmp_path):
    root = work_tmp_path / "unsafe"
    root.mkdir()
    (root / "challenge.json").write_text(
        json.dumps(
            {
                "title": "unsafe",
                "category": "misc",
                "description": "invalid attachment",
                "attachments": ["../challenge.json"],
            }
        ),
        encoding="utf-8",
    )

    projection, _ = build_projection(settings_store)
    try:
        projection.import_bundle(root)
    except Exception as exc:
        assert exc.__class__.__name__ == "InvalidRequestError"
    else:
        raise AssertionError("expected traversal rejection")

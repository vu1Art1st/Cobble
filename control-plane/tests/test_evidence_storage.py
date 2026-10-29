from pathlib import Path

import pytest

from cobble.errors import (
    EvidenceIntegrityError,
    InvalidRequestError,
    ResourceLimitError,
    ResourceNotFoundError,
    StorageError,
)
from cobble.settings import SettingsStore, StorageSettings
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.evidence import EvidenceStore
from cobble.storage.migrations import MigrationRunner

_MIGRATIONS_PATH = Path(__file__).resolve().parents[1] / "migrations"


def _build_stores(
    settings_store: SettingsStore,
) -> tuple[CaseRepository, ArtifactStore, EvidenceStore, StorageSettings]:
    storage_settings = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage_settings)
    MigrationRunner(database, _MIGRATIONS_PATH).apply_pending()
    cases = CaseRepository(database)
    artifacts = ArtifactStore(database, storage_settings)
    evidence = EvidenceStore(database, artifacts, storage_settings)
    return cases, artifacts, evidence, storage_settings


def test_case_repository_persists_case(settings_store: SettingsStore) -> None:
    cases, _, _, _ = _build_stores(settings_store)

    created = cases.create(name="Authorized APK", scope="Local CTF sample only")
    loaded = cases.get(created.id)

    assert loaded == created
    assert loaded.status == "active"


def test_artifact_store_deduplicates_blob_but_scopes_metadata(
    settings_store: SettingsStore,
) -> None:
    cases, artifacts, _, storage = _build_stores(settings_store)
    first_case = cases.create(name="Case A", scope="CTF sample A")
    second_case = cases.create(name="Case B", scope="CTF sample B")
    content = b"dex evidence content"

    first = artifacts.put_bytes(
        case_id=first_case.id,
        content=content,
        mime_type="application/octet-stream",
        source_kind="test",
    )
    duplicate = artifacts.put_bytes(
        case_id=first_case.id,
        content=content,
        mime_type="application/octet-stream",
        source_kind="test",
    )
    second = artifacts.put_bytes(
        case_id=second_case.id,
        content=content,
        mime_type="application/octet-stream",
        source_kind="test",
    )

    blob_files = tuple((storage.data_root / "artifacts" / "blobs").rglob("*"))
    assert sum(path.is_file() for path in blob_files) == 1
    assert first.id == duplicate.id
    assert first.relative_path == second.relative_path
    assert first.id != second.id
    assert artifacts.read_bytes(first_case.id, first.id) == content
    with pytest.raises(ResourceNotFoundError):
        artifacts.read_bytes(second_case.id, first.id)


def test_artifact_store_detects_corrupted_blob(settings_store: SettingsStore) -> None:
    cases, artifacts, _, storage = _build_stores(settings_store)
    case = cases.create(name="Corruption case", scope="CTF sample")
    artifact = artifacts.put_bytes(
        case_id=case.id,
        content=b"original",
        mime_type="text/plain",
        source_kind="test",
    )
    (storage.data_root / artifact.relative_path).write_bytes(b"tampered")

    with pytest.raises(EvidenceIntegrityError):
        artifacts.read_bytes(case.id, artifact.id)


def test_artifact_store_enforces_configured_read_limit(settings_store: SettingsStore) -> None:
    limited_store = SettingsStore.load(
        settings_store.config_file,
        environ={"CAIRNRE_STORAGE_ARTIFACT_READ_LIMIT_BYTES": "1024"},
    )
    cases, artifacts, _, _ = _build_stores(limited_store)
    case = cases.create(name="Limit case", scope="CTF sample")
    artifact = artifacts.put_bytes(
        case_id=case.id,
        content=b"x" * 1025,
        mime_type="text/plain",
        source_kind="test",
    )

    with pytest.raises(ResourceLimitError):
        artifacts.read_bytes(case.id, artifact.id)


def test_artifact_store_rejects_invalid_mime_type(settings_store: SettingsStore) -> None:
    cases, artifacts, _, _ = _build_stores(settings_store)
    case = cases.create(name="MIME case", scope="CTF sample")

    with pytest.raises(InvalidRequestError):
        artifacts.put_bytes(
            case_id=case.id,
            content=b"content",
            mime_type="text/plain\r\nX-Injected: true",
            source_kind="test",
        )


def test_failed_chunk_insert_leaves_no_search_row(settings_store: SettingsStore) -> None:
    cases, artifacts, evidence, _ = _build_stores(settings_store)
    case = cases.create(name="Rollback case", scope="CTF sample")
    artifact = artifacts.put_bytes(
        case_id=case.id,
        content=b"artifact",
        mime_type="text/plain",
        source_kind="test",
    )
    evidence.add_chunk(
        case_id=case.id,
        artifact_id=artifact.id,
        ordinal=0,
        locator="line:1",
        content="original searchable token",
    )

    with pytest.raises(StorageError):
        evidence.add_chunk(
            case_id=case.id,
            artifact_id=artifact.id,
            ordinal=0,
            locator="line:2",
            content="failed searchable token",
        )

    assert evidence.search(case_id=case.id, query="failed") == ()


@pytest.mark.parametrize(
    "query",
    [
        "com.example.target",
        "MainActivity",
        "native_function",
        "libnative.so",
        "https://ctf.invalid/api",
    ],
)
def test_fts_search_supports_mobile_reverse_identifiers(
    settings_store: SettingsStore,
    query: str,
) -> None:
    cases, artifacts, evidence, _ = _build_stores(settings_store)
    case = cases.create(name="FTS case", scope="CTF sample")
    artifact = artifacts.put_bytes(
        case_id=case.id,
        content=b"reverse evidence",
        mime_type="text/plain",
        source_kind="test",
    )
    evidence.add_chunk(
        case_id=case.id,
        artifact_id=artifact.id,
        ordinal=0,
        locator="jadx:com.example.target.MainActivity",
        content=(
            "com.example.target MainActivity native_function libnative.so https://ctf.invalid/api"
        ),
    )

    results = evidence.search(case_id=case.id, query=query)

    assert len(results) == 1
    assert results[0].chunk.case_id == case.id


def test_fts_search_is_case_scoped(settings_store: SettingsStore) -> None:
    cases, artifacts, evidence, _ = _build_stores(settings_store)
    first_case = cases.create(name="First", scope="CTF sample")
    second_case = cases.create(name="Second", scope="CTF sample")
    first_artifact = artifacts.put_bytes(
        case_id=first_case.id,
        content=b"first",
        mime_type="text/plain",
        source_kind="test",
    )
    second_artifact = artifacts.put_bytes(
        case_id=second_case.id,
        content=b"second",
        mime_type="text/plain",
        source_kind="test",
    )
    evidence.add_chunk(
        case_id=first_case.id,
        artifact_id=first_artifact.id,
        ordinal=0,
        locator="first:0",
        content="shared_marker first_case_only",
    )
    evidence.add_chunk(
        case_id=second_case.id,
        artifact_id=second_artifact.id,
        ordinal=0,
        locator="second:0",
        content="shared_marker second_case_only",
    )

    results = evidence.search(case_id=first_case.id, query="shared_marker")

    assert len(results) == 1
    assert results[0].chunk.case_id == first_case.id
    assert results[0].chunk.content == "shared_marker first_case_only"


def test_expand_returns_only_adjacent_chunks_from_same_artifact(
    settings_store: SettingsStore,
) -> None:
    cases, artifacts, evidence, _ = _build_stores(settings_store)
    first_case = cases.create(name="Adjacent", scope="CTF sample")
    second_case = cases.create(name="Other", scope="CTF sample")
    first_artifact = artifacts.put_bytes(
        case_id=first_case.id,
        content=b"adjacent",
        mime_type="text/plain",
        source_kind="test",
    )
    second_artifact = artifacts.put_bytes(
        case_id=second_case.id,
        content=b"other",
        mime_type="text/plain",
        source_kind="test",
    )
    chunks = tuple(
        evidence.add_chunk(
            case_id=first_case.id,
            artifact_id=first_artifact.id,
            ordinal=ordinal,
            locator=f"line:{ordinal}",
            content=f"adjacent chunk {ordinal}",
        )
        for ordinal in range(3)
    )
    evidence.add_chunk(
        case_id=second_case.id,
        artifact_id=second_artifact.id,
        ordinal=1,
        locator="other:1",
        content="other case chunk",
    )

    expanded = evidence.expand(case_id=first_case.id, chunk_id=chunks[1].id)

    assert tuple(chunk.ordinal for chunk in expanded) == (0, 1, 2)
    with pytest.raises(ResourceNotFoundError):
        evidence.expand(case_id=second_case.id, chunk_id=chunks[1].id)

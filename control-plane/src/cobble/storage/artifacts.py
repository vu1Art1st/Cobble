"""Content-addressed artifact persistence."""

import os
import re
import sqlite3
from dataclasses import dataclass
from hashlib import sha256
from pathlib import Path
from uuid import uuid4

from cobble.errors import (
    EvidenceIntegrityError,
    InvalidRequestError,
    ResourceLimitError,
    ResourceNotFoundError,
    StorageError,
)
from cobble.settings import StorageSettings
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.values import require_text, utc_now_text

_BLOB_ROOT = Path("artifacts") / "blobs" / "sha256"
_MIME_TYPE_PATTERN = re.compile(r"^[A-Za-z0-9!#$&^_.+-]+/[A-Za-z0-9!#$&^_.+-]+$")
_SOURCE_KIND_PATTERN = re.compile(r"^[a-z][a-z0-9_.-]{0,63}$")


@dataclass(frozen=True, slots=True)
class ArtifactRecord:
    """Case-scoped metadata for one content-addressed blob."""

    id: str
    case_id: str
    schema_version: str
    sha256: str
    mime_type: str
    size_bytes: int
    relative_path: str
    source_kind: str
    created_at: str


class ArtifactStore:
    """Write, deduplicate, and verify raw artifact content."""

    def __init__(self, database: SqliteDatabase, settings: StorageSettings) -> None:
        self._database = database
        self._data_root = settings.data_root.resolve()
        self._read_limit_bytes = settings.artifact_read_limit_bytes
        self._cases = CaseRepository(database)

    def put_bytes(
        self,
        *,
        case_id: str,
        content: bytes,
        mime_type: str,
        source_kind: str,
    ) -> ArtifactRecord:
        """Store bytes once by SHA256 and create or reuse case metadata."""

        self._cases.get(case_id)
        normalized_mime = _validate_mime_type(mime_type)
        normalized_source = _validate_source_kind(source_kind)
        content_sha256 = sha256(content).hexdigest()
        relative_path = self._relative_blob_path(content_sha256)
        self._ensure_blob(content, content_sha256, relative_path)
        self._insert_or_reuse_metadata(
            case_id=case_id,
            content_sha256=content_sha256,
            size_bytes=len(content),
            mime_type=normalized_mime,
            relative_path=relative_path,
            source_kind=normalized_source,
        )
        return self.get(case_id, self._find_id_by_hash(case_id, content_sha256))

    def get(self, case_id: str, artifact_id: str) -> ArtifactRecord:
        """Read artifact metadata only inside its case."""

        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT
                    id,
                    case_id,
                    schema_version,
                    sha256,
                    mime_type,
                    size_bytes,
                    relative_path,
                    source_kind,
                    created_at
                FROM artifacts
                WHERE id = ? AND case_id = ?
                """,
                (artifact_id, case_id),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="artifact.not_found",
                message="Artifact was not found in this case",
            )
        return _row_to_artifact(row)

    def read_bytes(self, case_id: str, artifact_id: str) -> bytes:
        """Read at most the configured limit and verify the recorded hash."""

        record = self.get(case_id, artifact_id)
        if record.size_bytes > self._read_limit_bytes:
            raise ResourceLimitError(
                code="artifact.read_limit_exceeded",
                message="Artifact exceeds the configured read limit",
                hint="Use a future range reader for large evidence files",
            )
        blob_path = self._blob_path(record.relative_path)
        try:
            content = blob_path.read_bytes()
        except OSError as exc:
            raise EvidenceIntegrityError("Artifact content could not be read") from exc
        if len(content) != record.size_bytes or sha256(content).hexdigest() != record.sha256:
            raise EvidenceIntegrityError("Artifact content failed integrity verification")
        return content

    def path_for(self, case_id: str, artifact_id: str) -> Path:
        """Return a case-scoped verified blob path without loading its content."""

        record = self.get(case_id, artifact_id)
        blob_path = self._blob_path(record.relative_path)
        if not blob_path.is_file():
            raise EvidenceIntegrityError("Artifact content file is missing")
        self._verify_existing_blob(blob_path, record.sha256, record.size_bytes)
        return blob_path

    def list_for_case(
        self,
        *,
        case_id: str,
        source_kind: str | None = None,
        limit: int = 50,
    ) -> tuple[ArtifactRecord, ...]:
        """List recent Artifacts inside one case without reading their blobs."""

        self._cases.get(case_id)
        bounded_limit = max(1, min(limit, 200))
        parameters: list[object] = [case_id]
        where = "WHERE case_id = ?"
        if source_kind is not None:
            where += " AND source_kind = ?"
            parameters.append(_validate_source_kind(source_kind))
        parameters.append(bounded_limit)
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT
                    id,
                    case_id,
                    schema_version,
                    sha256,
                    mime_type,
                    size_bytes,
                    relative_path,
                    source_kind,
                    created_at
                FROM artifacts
                {where}
                ORDER BY created_at DESC, id
                LIMIT ?
                """,
                tuple(parameters),
            ).fetchall()
        return tuple(_row_to_artifact(row) for row in rows)

    def _ensure_blob(self, content: bytes, content_sha256: str, relative_path: Path) -> None:
        blob_path = self._blob_path(relative_path.as_posix())
        blob_path.parent.mkdir(parents=True, exist_ok=True)
        if blob_path.exists():
            self._verify_existing_blob(blob_path, content_sha256, len(content))
            return
        temporary_path = blob_path.with_name(f".{blob_path.name}.{uuid4().hex}.tmp")
        try:
            with temporary_path.open("xb") as file_handle:
                file_handle.write(content)
                file_handle.flush()
                os.fsync(file_handle.fileno())
            os.replace(temporary_path, blob_path)
        except OSError as exc:
            raise StorageError("Artifact content could not be written") from exc
        finally:
            temporary_path.unlink(missing_ok=True)

    def _verify_existing_blob(
        self,
        blob_path: Path,
        expected_sha256: str,
        expected_size: int,
    ) -> None:
        try:
            if blob_path.stat().st_size != expected_size:
                raise EvidenceIntegrityError("Existing artifact size does not match its hash")
            existing_sha256 = _hash_file(blob_path)
        except OSError as exc:
            raise EvidenceIntegrityError("Existing artifact content could not be verified") from exc
        if existing_sha256 != expected_sha256:
            raise EvidenceIntegrityError("Existing artifact content failed hash verification")

    def _insert_or_reuse_metadata(
        self,
        *,
        case_id: str,
        content_sha256: str,
        size_bytes: int,
        mime_type: str,
        relative_path: Path,
        source_kind: str,
    ) -> None:
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO artifacts (
                        id,
                        case_id,
                        schema_version,
                        sha256,
                        mime_type,
                        size_bytes,
                        relative_path,
                        source_kind,
                        created_at
                    )
                    VALUES (?, ?, '1.0', ?, ?, ?, ?, ?, ?)
                    ON CONFLICT (case_id, sha256) DO NOTHING
                    """,
                    (
                        f"art_{uuid4().hex}",
                        case_id,
                        content_sha256,
                        mime_type,
                        size_bytes,
                        relative_path.as_posix(),
                        source_kind,
                        utc_now_text(),
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Artifact metadata could not be stored") from exc

    def _find_id_by_hash(self, case_id: str, content_sha256: str) -> str:
        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT id
                FROM artifacts
                WHERE case_id = ? AND sha256 = ?
                """,
                (case_id, content_sha256),
            ).fetchone()
        if row is None:
            raise StorageError("Artifact metadata was not persisted")
        return str(row["id"])

    def _relative_blob_path(self, content_sha256: str) -> Path:
        return _BLOB_ROOT / content_sha256[:2] / content_sha256[2:4] / content_sha256

    def _blob_path(self, relative_path: str) -> Path:
        candidate = (self._data_root / relative_path).resolve()
        if not candidate.is_relative_to(self._data_root):
            raise EvidenceIntegrityError("Artifact path escaped the configured data root")
        return candidate


def _hash_file(path: Path) -> str:
    digest = sha256()
    with path.open("rb") as file_handle:
        for block in iter(lambda: file_handle.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def _validate_mime_type(value: str) -> str:
    normalized = require_text(value, field="mime_type", max_length=255).lower()
    if _MIME_TYPE_PATTERN.fullmatch(normalized) is None:
        raise InvalidRequestError(
            code="artifact.mime_type_invalid",
            message="Artifact MIME type is invalid",
        )
    return normalized


def _validate_source_kind(value: str) -> str:
    normalized = require_text(value, field="source_kind", max_length=64).lower()
    if _SOURCE_KIND_PATTERN.fullmatch(normalized) is None:
        raise InvalidRequestError(
            code="artifact.source_kind_invalid",
            message="Artifact source kind is invalid",
        )
    return normalized


def _row_to_artifact(row: sqlite3.Row) -> ArtifactRecord:
    return ArtifactRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        schema_version=str(row["schema_version"]),
        sha256=str(row["sha256"]),
        mime_type=str(row["mime_type"]),
        size_bytes=int(row["size_bytes"]),
        relative_path=str(row["relative_path"]),
        source_kind=str(row["source_kind"]),
        created_at=str(row["created_at"]),
    )

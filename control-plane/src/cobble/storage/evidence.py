"""Case-scoped evidence chunks, FTS search, and adjacent expansion."""

import re
import sqlite3
from dataclasses import dataclass
from hashlib import sha256
from uuid import uuid4

from cobble.errors import InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.settings import StorageSettings
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.database import SqliteDatabase
from cobble.storage.values import require_text, utc_now_text

_SEARCH_TOKEN_PATTERN = re.compile(r"\w+", flags=re.UNICODE)


@dataclass(frozen=True, slots=True)
class _NormalizedReference:
    confidence: str
    locator: str
    note: str


@dataclass(frozen=True, slots=True)
class ChunkRecord:
    """Append-only evidence chunk."""

    id: str
    case_id: str
    artifact_id: str
    schema_version: str
    ordinal: int
    locator: str
    content: str
    content_sha256: str
    created_at: str


@dataclass(frozen=True, slots=True)
class SearchResult:
    """One case-scoped FTS result."""

    chunk: ChunkRecord
    evidence_id: str | None
    rank: float


@dataclass(frozen=True, slots=True)
class EvidenceRecord:
    """Explicit reference from analysis to evidence."""

    id: str
    case_id: str
    artifact_id: str
    chunk_id: str | None
    schema_version: str
    confidence: str
    locator: str
    note: str
    created_at: str


class EvidenceStore:
    """Persist chunks and retrieve evidence only inside one case."""

    def __init__(
        self,
        database: SqliteDatabase,
        artifacts: ArtifactStore,
        settings: StorageSettings,
    ) -> None:
        self._database = database
        self._artifacts = artifacts
        self._chunk_max_chars = settings.chunk_max_chars
        self._search_default_limit = settings.search_default_limit
        self._search_max_limit = settings.search_max_limit

    def add_chunk(
        self,
        *,
        case_id: str,
        artifact_id: str,
        ordinal: int,
        locator: str,
        content: str,
    ) -> ChunkRecord:
        """Persist a chunk and its FTS row in one transaction."""

        if ordinal < 0:
            raise InvalidRequestError(
                code="evidence.ordinal_invalid",
                message="Chunk ordinal must be zero or greater",
            )
        normalized_locator = require_text(locator, field="locator", max_length=1024)
        if not content.strip():
            raise InvalidRequestError(
                code="evidence.content_required",
                message="Evidence chunk content is required",
            )
        if len(content) > self._chunk_max_chars:
            raise InvalidRequestError(
                code="evidence.chunk_too_large",
                message="Evidence chunk exceeds the configured limit",
                hint=f"Keep chunk content at or below {self._chunk_max_chars} characters",
            )
        self._artifacts.get(case_id, artifact_id)
        now = utc_now_text()
        record = ChunkRecord(
            id=f"chunk_{uuid4().hex}",
            case_id=case_id,
            artifact_id=artifact_id,
            schema_version="1.0",
            ordinal=ordinal,
            locator=normalized_locator,
            content=content,
            content_sha256=sha256(content.encode("utf-8")).hexdigest(),
            created_at=now,
        )
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO chunks (
                        id,
                        case_id,
                        artifact_id,
                        schema_version,
                        ordinal,
                        locator,
                        content,
                        content_sha256,
                        created_at
                    )
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        record.id,
                        record.case_id,
                        record.artifact_id,
                        record.schema_version,
                        record.ordinal,
                        record.locator,
                        record.content,
                        record.content_sha256,
                        record.created_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Evidence chunk could not be stored") from exc
        return record

    def search(
        self,
        *,
        case_id: str,
        query: str,
        limit: int | None = None,
    ) -> tuple[SearchResult, ...]:
        """Search FTS rows with an exact case filter and literalized terms."""

        fts_query = _to_fts_query(query)
        result_limit = self._search_default_limit
        if limit is not None:
            result_limit = max(1, min(limit, self._search_max_limit))
        try:
            with self._database.connect() as connection:
                rows = connection.execute(
                    """
                    SELECT
                        c.id,
                        c.case_id,
                        c.artifact_id,
                        c.schema_version,
                        c.ordinal,
                        c.locator,
                        c.content,
                        c.content_sha256,
                        c.created_at,
                        (
                            SELECT er.id
                            FROM evidence_refs AS er
                            WHERE er.case_id = c.case_id
                              AND er.chunk_id = c.id
                            ORDER BY er.created_at, er.id
                            LIMIT 1
                        ) AS evidence_id,
                        bm25(chunks_fts) AS rank
                    FROM chunks_fts
                    JOIN chunks AS c ON c.id = chunks_fts.chunk_id
                    WHERE chunks_fts MATCH ? AND chunks_fts.case_id = ?
                    ORDER BY rank, c.ordinal
                    LIMIT ?
                    """,
                    (fts_query, case_id, result_limit),
                ).fetchall()
        except sqlite3.Error as exc:
            raise StorageError("Evidence search failed") from exc
        return tuple(
            SearchResult(
                chunk=_row_to_chunk(row),
                evidence_id=(None if row["evidence_id"] is None else str(row["evidence_id"])),
                rank=float(row["rank"]),
            )
            for row in rows
        )

    def add_document(
        self,
        *,
        case_id: str,
        artifact_id: str,
        locator: str,
        content: str,
        note: str,
        confidence: str = "observed",
    ) -> tuple[EvidenceRecord, ...]:
        """Atomically chunk a document and create one observed reference per chunk."""

        self._artifacts.get(case_id, artifact_id)
        normalized = _validate_reference_fields(
            confidence=confidence,
            locator=locator,
            note=note,
        )
        chunks, references = _document_records(
            case_id=case_id,
            artifact_id=artifact_id,
            locator=normalized.locator,
            content=content,
            note=normalized.note,
            confidence=normalized.confidence,
            chunk_max_chars=self._chunk_max_chars,
        )
        _persist_document(self._database, chunks=chunks, references=references)
        return tuple(references)

    def expand(
        self,
        *,
        case_id: str,
        chunk_id: str,
        before: int = 1,
        after: int = 1,
    ) -> tuple[ChunkRecord, ...]:
        """Return adjacent chunks from the same artifact and case."""

        before_count = max(0, min(before, 10))
        after_count = max(0, min(after, 10))
        target = self.get_chunk(case_id, chunk_id)
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT
                    id,
                    case_id,
                    artifact_id,
                    schema_version,
                    ordinal,
                    locator,
                    content,
                    content_sha256,
                    created_at
                FROM chunks
                WHERE case_id = ?
                  AND artifact_id = ?
                  AND ordinal BETWEEN ? AND ?
                ORDER BY ordinal
                """,
                (
                    case_id,
                    target.artifact_id,
                    max(0, target.ordinal - before_count),
                    target.ordinal + after_count,
                ),
            ).fetchall()
        return tuple(_row_to_chunk(row) for row in rows)

    def get_chunk(self, case_id: str, chunk_id: str) -> ChunkRecord:
        """Read one chunk with case isolation."""

        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT
                    id,
                    case_id,
                    artifact_id,
                    schema_version,
                    ordinal,
                    locator,
                    content,
                    content_sha256,
                    created_at
                FROM chunks
                WHERE id = ? AND case_id = ?
                """,
                (chunk_id, case_id),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="evidence.not_found",
                message="Evidence chunk was not found in this case",
            )
        return _row_to_chunk(row)

    def add_reference(
        self,
        *,
        case_id: str,
        artifact_id: str,
        chunk_id: str | None,
        confidence: str,
        locator: str,
        note: str,
    ) -> EvidenceRecord:
        """Create an explicit evidence reference after scope validation."""

        normalized = _validate_reference_fields(
            confidence=confidence,
            locator=locator,
            note=note,
        )
        self._artifacts.get(case_id, artifact_id)
        if chunk_id is not None and self.get_chunk(case_id, chunk_id).artifact_id != artifact_id:
            raise InvalidRequestError(
                code="evidence.chunk_artifact_mismatch",
                message="Evidence chunk does not belong to the referenced artifact",
            )
        record = EvidenceRecord(
            id=f"ev_{uuid4().hex}",
            case_id=case_id,
            artifact_id=artifact_id,
            chunk_id=chunk_id,
            schema_version="1.0",
            confidence=normalized.confidence,
            locator=normalized.locator,
            note=normalized.note,
            created_at=utc_now_text(),
        )
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO evidence_refs (
                        id,
                        case_id,
                        artifact_id,
                        chunk_id,
                        schema_version,
                        confidence,
                        locator,
                        note,
                        created_at
                    )
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    (
                        record.id,
                        record.case_id,
                        record.artifact_id,
                        record.chunk_id,
                        record.schema_version,
                        record.confidence,
                        record.locator,
                        record.note,
                        record.created_at,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Evidence reference could not be stored") from exc
        return record

    def list_references(
        self,
        *,
        case_id: str,
        limit: int = 50,
        offset: int = 0,
    ) -> tuple[EvidenceRecord, ...]:
        """List recent evidence references only inside one case."""

        bounded_limit = max(1, min(limit, 200))
        bounded_offset = max(0, offset)
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT
                    id,
                    case_id,
                    artifact_id,
                    chunk_id,
                    schema_version,
                    confidence,
                    locator,
                    note,
                    created_at
                FROM evidence_refs
                WHERE case_id = ?
                ORDER BY created_at DESC, id
                LIMIT ? OFFSET ?
                """,
                (case_id, bounded_limit, bounded_offset),
            ).fetchall()
        return tuple(_row_to_evidence(row) for row in rows)

    def get_reference(self, *, case_id: str, evidence_id: str) -> EvidenceRecord:
        """Read one evidence reference with case isolation."""

        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT
                    id,
                    case_id,
                    artifact_id,
                    chunk_id,
                    schema_version,
                    confidence,
                    locator,
                    note,
                    created_at
                FROM evidence_refs
                WHERE id = ? AND case_id = ?
                """,
                (evidence_id, case_id),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="evidence.not_found",
                message="Evidence reference was not found in this case",
            )
        return _row_to_evidence(row)

    def find_reference_by_locator(
        self,
        *,
        case_id: str,
        locator: str,
    ) -> EvidenceRecord | None:
        """Find an existing reference by its exact case-scoped locator."""

        with self._database.connect() as connection:
            row = connection.execute(
                """
                SELECT
                    id,
                    case_id,
                    artifact_id,
                    chunk_id,
                    schema_version,
                    confidence,
                    locator,
                    note,
                    created_at
                FROM evidence_refs
                WHERE case_id = ? AND locator = ?
                ORDER BY created_at, id
                LIMIT 1
                """,
                (case_id, locator),
            ).fetchone()
        return None if row is None else _row_to_evidence(row)


def _to_fts_query(query: str) -> str:
    tokens = _SEARCH_TOKEN_PATTERN.findall(query[:500])
    if not tokens:
        raise InvalidRequestError(
            code="evidence.search_query_required",
            message="Evidence search query contains no searchable terms",
        )
    return " AND ".join(f'"{token}"' for token in tokens[:20])


def _validate_reference_fields(
    *,
    confidence: str,
    locator: str,
    note: str,
) -> _NormalizedReference:
    if confidence not in {"observed", "inferred", "assumed"}:
        raise InvalidRequestError(
            code="evidence.confidence_invalid",
            message="Evidence confidence must be observed, inferred, or assumed",
        )
    return _NormalizedReference(
        confidence=confidence,
        locator=require_text(locator, field="locator", max_length=1024),
        note=require_text(note, field="evidence_note", max_length=4000),
    )


def _document_records(
    *,
    case_id: str,
    artifact_id: str,
    locator: str,
    content: str,
    note: str,
    confidence: str,
    chunk_max_chars: int,
) -> tuple[list[ChunkRecord], list[EvidenceRecord]]:
    normalized_content = content.strip()
    if not normalized_content:
        raise InvalidRequestError(
            code="evidence.content_required",
            message="Evidence document content is required",
        )
    pieces = [
        normalized_content[index : index + chunk_max_chars]
        for index in range(0, len(normalized_content), chunk_max_chars)
    ]
    now = utc_now_text()
    chunks: list[ChunkRecord] = []
    references: list[EvidenceRecord] = []
    for index, piece in enumerate(pieces):
        chunk_locator = _chunk_locator(locator, index=index, total=len(pieces))
        chunk = ChunkRecord(
            id=f"chunk_{uuid4().hex}",
            case_id=case_id,
            artifact_id=artifact_id,
            schema_version="1.0",
            ordinal=index,
            locator=chunk_locator,
            content=piece,
            content_sha256=sha256(piece.encode("utf-8")).hexdigest(),
            created_at=now,
        )
        chunks.append(chunk)
        references.append(
            EvidenceRecord(
                id=f"ev_{uuid4().hex}",
                case_id=case_id,
                artifact_id=artifact_id,
                chunk_id=chunk.id,
                schema_version="1.0",
                confidence=confidence,
                locator=chunk_locator,
                note=note,
                created_at=now,
            )
        )
    return chunks, references


def _chunk_locator(locator: str, *, index: int, total: int) -> str:
    if total == 1:
        return locator
    suffix = f"#chunk-{index + 1}"
    return f"{locator[: 1024 - len(suffix)]}{suffix}"


def _persist_document(
    database: SqliteDatabase,
    *,
    chunks: list[ChunkRecord],
    references: list[EvidenceRecord],
) -> None:
    try:
        with database.transaction() as connection:
            connection.executemany(
                """
                INSERT INTO chunks (
                    id,
                    case_id,
                    artifact_id,
                    schema_version,
                    ordinal,
                    locator,
                    content,
                    content_sha256,
                    created_at
                )
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
                """,
                [
                    (
                        chunk.id,
                        chunk.case_id,
                        chunk.artifact_id,
                        chunk.schema_version,
                        chunk.ordinal,
                        chunk.locator,
                        chunk.content,
                        chunk.content_sha256,
                        chunk.created_at,
                    )
                    for chunk in chunks
                ],
            )
            connection.executemany(
                """
                INSERT INTO evidence_refs (
                    id,
                    case_id,
                    artifact_id,
                    chunk_id,
                    schema_version,
                    confidence,
                    locator,
                    note,
                    created_at
                )
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
                """,
                [
                    (
                        reference.id,
                        reference.case_id,
                        reference.artifact_id,
                        reference.chunk_id,
                        reference.schema_version,
                        reference.confidence,
                        reference.locator,
                        reference.note,
                        reference.created_at,
                    )
                    for reference in references
                ],
            )
    except sqlite3.Error as exc:
        raise StorageError("Evidence document could not be stored") from exc


def _row_to_chunk(row: sqlite3.Row) -> ChunkRecord:
    return ChunkRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        artifact_id=str(row["artifact_id"]),
        schema_version=str(row["schema_version"]),
        ordinal=int(row["ordinal"]),
        locator=str(row["locator"]),
        content=str(row["content"]),
        content_sha256=str(row["content_sha256"]),
        created_at=str(row["created_at"]),
    )


def _row_to_evidence(row: sqlite3.Row) -> EvidenceRecord:
    chunk_id = row["chunk_id"]
    return EvidenceRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        artifact_id=str(row["artifact_id"]),
        chunk_id=None if chunk_id is None else str(chunk_id),
        schema_version=str(row["schema_version"]),
        confidence=str(row["confidence"]),
        locator=str(row["locator"]),
        note=str(row["note"]),
        created_at=str(row["created_at"]),
    )

"""Cobble local bundle projection into the full-profile control plane."""

from __future__ import annotations

import json
from dataclasses import dataclass
from hashlib import sha256
from pathlib import Path

from cobble.errors import InvalidRequestError, StorageError
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.evidence import EvidenceStore
from cobble.storage.migrations import MigrationRunner


@dataclass(frozen=True, slots=True)
class LocalBundle:
    title: str
    category: str
    score: int
    description: str
    flag_format: str
    attachments: tuple[str, ...]


@dataclass(frozen=True, slots=True)
class ProjectionResult:
    case_id: str
    artifact_ids: tuple[str, ...]


class CobbleProjection:
    """Project Cobble local challenges into Case, Artifact, and Evidence."""

    def __init__(
        self,
        *,
        database: SqliteDatabase,
        artifacts: ArtifactStore,
        evidence: EvidenceStore,
        migrations: MigrationRunner,
    ) -> None:
        self._database = database
        self._cases = CaseRepository(database)
        self._artifacts = artifacts
        self._evidence = evidence
        self._migrations = migrations

    def import_bundle(self, root: Path) -> ProjectionResult:
        """Import one bundle and preserve raw attachments as observed evidence."""

        bundle = _load_bundle(root)
        self._migrations.apply_pending()
        case_id = _case_id(bundle.title)
        try:
            self._cases.create(name=bundle.title, scope=_scope(bundle), case_id=case_id)
        except StorageError as exc:
            if _case_exists(self._database, case_id):
                return ProjectionResult(case_id=case_id, artifact_ids=())
            raise exc
        artifact_ids: list[str] = []
        for name in bundle.attachments:
            content = (root / name).read_bytes()
            artifact = self._artifacts.put_bytes(
                case_id=case_id,
                content=content,
                mime_type=_mime_type(name),
                source_kind="challenge_bundle",
            )
            self._evidence.add_document(
                case_id=case_id,
                artifact_id=artifact.id,
                locator=f"bundle:{name}",
                content=content.decode("utf-8", errors="replace")[:65536],
                note=f"Original challenge attachment {name}",
                confidence="observed",
            )
            artifact_ids.append(artifact.id)
        return ProjectionResult(case_id=case_id, artifact_ids=tuple(artifact_ids))


def _load_bundle(root: Path) -> LocalBundle:
    document_path = root / "challenge.json"
    try:
        raw = json.loads(document_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError, UnicodeDecodeError) as exc:
        raise InvalidRequestError(
            code="bundle.invalid",
            message="Challenge bundle could not be read",
        ) from exc
    title = str(raw.get("title", "")).strip()
    category = str(raw.get("category", "")).strip()
    description = str(raw.get("description", "")).strip()
    if not title or not category or not description:
        raise InvalidRequestError(
            code="bundle.invalid",
            message="Bundle requires title, category, and description",
        )
    attachments_raw = raw.get("attachments", [])
    if not isinstance(attachments_raw, list):
        raise InvalidRequestError(
            code="bundle.invalid",
            message="Bundle attachments must be an array",
        )
    attachments = tuple(str(item) for item in attachments_raw)
    for name in attachments:
        candidate = (root / name).resolve()
        if not candidate.is_relative_to(root.resolve()) or not candidate.is_file():
            raise InvalidRequestError(
                code="bundle.attachment_invalid",
                message="Bundle attachment must stay inside the bundle",
            )
    score = raw.get("score", 0)
    if not isinstance(score, int) or score < 0:
        raise InvalidRequestError(code="bundle.invalid", message="Bundle score is invalid")
    return LocalBundle(
        title=title,
        category=category,
        score=score,
        description=description,
        flag_format=str(raw.get("flag_format", "")).strip(),
        attachments=attachments,
    )


def _case_id(title: str) -> str:
    digest = sha256(title.encode("utf-8")).hexdigest()[:32]
    return f"case_{digest}"


def _scope(bundle: LocalBundle) -> str:
    parts = [
        f"category={bundle.category}",
        f"score={bundle.score}",
        f"flag_format={bundle.flag_format or 'unspecified'}",
        bundle.description,
    ]
    return "\n".join(part for part in parts if part)


def _mime_type(name: str) -> str:
    if name.lower().endswith((".apk", ".xapk")):
        return "application/vnd.android.package-archive"
    if name.lower().endswith((".txt", ".md")):
        return "text/plain"
    return "application/octet-stream"


def _case_exists(database: SqliteDatabase, case_id: str) -> bool:
    with database.connect() as connection:
        row = connection.execute("SELECT 1 FROM cases WHERE id = ?", (case_id,)).fetchone()
    return row is not None

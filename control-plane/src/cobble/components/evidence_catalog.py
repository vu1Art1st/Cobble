"""Case-scoped evidence and artifact operations."""

from hashlib import sha256

from cobble.storage.artifacts import ArtifactRecord, ArtifactStore
from cobble.storage.evidence import EvidenceRecord, EvidenceStore, SearchResult
from cobble.storage.values import require_text


class EvidenceCatalog:
    """Read evidence references and bounded artifact content."""

    def __init__(
        self,
        evidence: EvidenceStore,
        artifacts: ArtifactStore,
    ) -> None:
        self._evidence = evidence
        self._artifacts = artifacts

    def list(self, *, case_id: str, limit: int = 50) -> tuple[EvidenceRecord, ...]:
        """List evidence references for one case."""

        return self._evidence.list_references(case_id=case_id, limit=limit)

    def get(self, *, case_id: str, evidence_id: str) -> EvidenceRecord:
        """Read one evidence reference."""

        return self._evidence.get_reference(case_id=case_id, evidence_id=evidence_id)

    def search(
        self,
        *,
        case_id: str,
        query: str,
        limit: int = 20,
    ) -> tuple[SearchResult, ...]:
        """Search only FTS chunks inside one case."""

        return self._evidence.search(case_id=case_id, query=query, limit=limit)

    def read_artifact(self, *, case_id: str, artifact_id: str) -> tuple[ArtifactRecord, bytes]:
        """Read bounded artifact content after case-scoped lookup."""

        artifact = self._artifacts.get(case_id, artifact_id)
        return artifact, self._artifacts.read_bytes(case_id, artifact_id)

    def capture_flag(
        self,
        *,
        case_id: str,
        task_id: str,
        flag: str,
        note: str,
    ) -> EvidenceRecord:
        """Persist a user-confirmed Flag and its searchable evidence text."""

        normalized_flag = require_text(flag, field="flag", max_length=512)
        normalized_note = require_text(
            note or f"User-confirmed Flag for task {task_id}",
            field="evidence_note",
            max_length=4000,
        )
        digest = sha256(normalized_flag.encode("utf-8")).hexdigest()
        locator = f"task:{task_id}:flag:{digest}"
        existing = self._evidence.find_reference_by_locator(
            case_id=case_id,
            locator=locator,
        )
        if existing is not None:
            return existing
        content = f"task_id: {task_id}\nflag: {normalized_flag}\nnote: {normalized_note}\n"
        artifact = self._artifacts.put_bytes(
            case_id=case_id,
            content=content.encode("utf-8"),
            mime_type="text/plain",
            source_kind="manual_flag",
        )
        references = self._evidence.add_document(
            case_id=case_id,
            artifact_id=artifact.id,
            locator=locator,
            content=content,
            note=normalized_note,
            confidence="observed",
        )
        return references[0]

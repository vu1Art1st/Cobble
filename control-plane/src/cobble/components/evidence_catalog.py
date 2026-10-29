"""Case-scoped evidence and artifact reads."""

from cobble.storage.artifacts import ArtifactRecord, ArtifactStore
from cobble.storage.evidence import EvidenceRecord, EvidenceStore, SearchResult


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

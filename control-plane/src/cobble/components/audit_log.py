"""Audit append, verification, and export component."""

from cobble.audit.exporter import AuditExporter, AuditExportResult
from cobble.storage.audit import AuditEventRecord, AuditRepository, AuditVerification
from cobble.storage.cases import CaseRepository
from cobble.storage.json_values import JsonObject


class AuditLog:
    """Append safe events and expose local verification/export."""

    def __init__(
        self,
        *,
        audit: AuditRepository,
        exporter: AuditExporter,
        cases: CaseRepository,
    ) -> None:
        self._audit = audit
        self._exporter = exporter
        self._cases = cases

    def append(
        self,
        *,
        case_id: str,
        kind: str,
        actor: str,
        payload: JsonObject,
    ) -> AuditEventRecord:
        """Append one case audit event."""

        return self._audit.append(
            case_id=case_id,
            kind=kind,
            actor=actor,
            payload=payload,
        )

    def verify(self, case_id: str) -> AuditVerification:
        """Verify one case audit chain."""

        self._cases.get(case_id)
        return self._audit.verify(case_id)

    def export(self, case_id: str) -> AuditExportResult:
        """Export one verified case audit chain."""

        return self._exporter.export(case_id)

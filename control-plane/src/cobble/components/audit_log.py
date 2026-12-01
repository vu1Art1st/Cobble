"""Audit append, verification, and export component."""

from cobble.audit.exporter import AuditExporter, AuditExportResult
from cobble.storage.audit import (
    AuditEventRecord,
    AuditRepository,
    AuditVerification,
    GlobalAuditEventRecord,
    GlobalAuditRepository,
)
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
        global_audit: GlobalAuditRepository | None = None,
    ) -> None:
        self._audit = audit
        self._exporter = exporter
        self._cases = cases
        self._global_audit = global_audit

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

    def append_global(self, *, kind: str, actor: str, payload: JsonObject) -> None:
        """Append one audit event for an act that belongs to no case.

        Approving an MCP tool schema, for instance, is a global configuration
        decision: filing it under a case would invent a link that does not exist.
        """

        if self._global_audit is None:
            return
        self._global_audit.append(kind=kind, actor=actor, payload=payload)

    def verify_global(self) -> AuditVerification:
        """Verify the global chain, or report an empty chain as valid."""

        if self._global_audit is None:
            return AuditVerification(ok=True, event_count=0, last_seq=0, last_hash=None)
        return self._global_audit.verify()

    def list_global(self) -> tuple[GlobalAuditEventRecord, ...]:
        """List the global chain in sequence order."""

        return () if self._global_audit is None else self._global_audit.list_events()

    def verify(self, case_id: str) -> AuditVerification:
        """Verify one case audit chain."""

        self._cases.get(case_id)
        return self._audit.verify(case_id)

    def export(self, case_id: str) -> AuditExportResult:
        """Export one verified case audit chain."""

        return self._exporter.export(case_id)

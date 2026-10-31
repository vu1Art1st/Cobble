"""Case lifecycle operations used by the local API."""

from cobble.components.audit_log import AuditLog
from cobble.storage.cases import CaseRecord, CaseRepository


class CaseCatalog:
    """Create and browse locally authorized cases."""

    def __init__(self, cases: CaseRepository, audit: AuditLog | None = None) -> None:
        self._cases = cases
        self._audit = audit

    def create(
        self,
        *,
        name: str,
        scope: str,
        environment: str = "production",
        actor: str = "local_api",
        project_id: str | None = None,
        challenge_id: str | None = None,
    ) -> CaseRecord:
        """Create a case."""

        record = self._cases.create(
            name=name,
            scope=scope,
            environment=environment,
            project_id=project_id,
            challenge_id=challenge_id,
        )
        if self._audit is not None:
            self._audit.append(
                case_id=record.id,
                kind="case.created",
                actor=actor,
                payload={
                    "case_id": record.id,
                    "name": record.name,
                    "scope": record.scope,
                    "project_id": record.project_id,
                    "challenge_id": record.challenge_id,
                    "status": record.status,
                    "environment": record.environment,
                },
            )
        return record

    def get(self, case_id: str) -> CaseRecord:
        """Open a case."""

        return self._cases.get(case_id)

    def list(self, *, environment: str = "production", limit: int = 50) -> tuple[CaseRecord, ...]:
        """List recent cases."""

        return self._cases.list(environment=environment, limit=limit)

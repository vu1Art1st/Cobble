"""Tool run review and local approval decisions."""

from cobble.components.audit_log import AuditLog
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.storage.approvals import ApprovalRecord, ApprovalRepository
from cobble.storage.tool_runs import ToolRunRecord, ToolRunRepository


class ToolReview:
    """Read tool runs and decide pending approvals."""

    def __init__(
        self,
        *,
        approvals: ApprovalRepository,
        runs: ToolRunRepository,
        audit: AuditLog | None = None,
        events: WorkbenchEventLog | None = None,
    ) -> None:
        self._approvals = approvals
        self._runs = runs
        self._audit = audit
        self._events = events

    def list_approvals(
        self,
        *,
        case_id: str,
        status: str | None = None,
    ) -> tuple[ApprovalRecord, ...]:
        """List approval records inside one case."""

        return self._approvals.list(case_id=case_id, status=status)

    def decide(
        self,
        *,
        approval_id: str,
        decision: str,
        actor: str,
        reason: str,
        arguments_sha256: str,
    ) -> ApprovalRecord:
        """Apply a local approval decision bound to the reviewed arguments."""

        record = self._approvals.decide(
            approval_id=approval_id,
            decision=decision,
            actor=actor,
            reason=reason,
            arguments_sha256=arguments_sha256,
        )
        if self._audit is not None:
            self._audit.append(
                case_id=record.case_id,
                kind="approval.decision",
                actor=actor,
                payload={
                    "approval_id": record.id,
                    "run_id": record.run_id,
                    "tool": record.tool,
                    "action": record.action,
                    "status": record.status,
                    "reason": record.reason,
                    "arguments_sha256": record.arguments_sha256,
                },
            )
        if self._events is not None:
            # The operator who approved and the operator watching the stream may
            # be different people, so the decision is published, not just stored.
            self._events.publish(
                event_type="approval.decided",
                subject_type="approval",
                subject_id=record.id,
                scope_kind="case",
                case_id=record.case_id,
                correlation_id=record.id,
                data={
                    "approval_id": record.id,
                    "run_id": record.run_id,
                    "tool": record.tool,
                    "action": record.action,
                    "status": record.status,
                    "actor": actor,
                    "arguments_sha256": record.arguments_sha256,
                },
            )
        return record

    def list_runs(self, *, case_id: str, limit: int = 50) -> tuple[ToolRunRecord, ...]:
        """List tool runs inside one case."""

        return self._runs.list_for_case(case_id=case_id, limit=limit)

    def get_run(self, run_id: str) -> ToolRunRecord:
        """Read one tool run."""

        return self._runs.get(run_id)

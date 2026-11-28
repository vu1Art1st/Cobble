"""Product-level Session reads composed from the runtime's own records."""

from dataclasses import dataclass

from cobble.components.audit_log import AuditLog
from cobble.components.harness_control import HarnessControl
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.errors import ConflictError
from cobble.storage.agent_sessions import AgentSessionRecord, AgentSessionRepository
from cobble.storage.cases import CaseRepository
from cobble.storage.json_values import JsonObject
from cobble.storage.usage import SessionUsageSummary, UsageLedgerRepository
from cobble.storage.workbench_turns import (
    TurnAggregate,
    TurnRecord,
    WorkbenchTurnRepository,
)

# The runtime owns Session status; only the title is an operator-editable field.
OPERATOR_EDITABLE_SESSION_FIELDS = ("title",)


@dataclass(frozen=True, slots=True)
class SessionDetail:
    """Everything the product surface needs to render one Session."""

    session: AgentSessionRecord
    project_id: str
    challenge_id: str
    turns: TurnAggregate
    usage: SessionUsageSummary


class WorkbenchSessionService:
    """Read and rename Sessions without becoming a second owner of their facts.

    Status, identity and turn state belong to the runtime; this service composes
    what the runtime already stored and allows exactly one operator edit: the
    title.
    """

    def __init__(
        self,
        *,
        sessions: AgentSessionRepository,
        cases: CaseRepository,
        turns: WorkbenchTurnRepository,
        usage: UsageLedgerRepository,
        events: WorkbenchEventLog,
        audit: AuditLog,
        harness: HarnessControl,
    ) -> None:
        self._sessions = sessions
        self._cases = cases
        self._turns = turns
        self._usage = usage
        self._events = events
        self._audit = audit
        self._harness = harness

    def detail(self, session_id: str) -> SessionDetail:
        """Read one Session with its turn and usage aggregates."""

        session = self._sessions.get(session_id)
        case = self._cases.get(session.case_id)
        return SessionDetail(
            session=session,
            project_id=case.project_id,
            challenge_id=case.challenge_id,
            turns=self._turns.aggregate_for_session(session_id=session.id),
            usage=self._usage.session_usage(session.id),
        )

    def rename(
        self, *, session_id: str, title: str, actor: str = "local_operator"
    ) -> SessionDetail:
        """Set the operator-visible title and announce the change."""

        before = self._sessions.get(session_id)
        renamed = self._sessions.rename(session_id=session_id, title=title)
        payload: JsonObject = {
            "session_id": renamed.id,
            "previous_title": before.title,
            "title": renamed.title,
            "actor": actor,
        }
        self._events.publish(
            event_type="session.renamed",
            scope_kind="case",
            subject_type="session",
            subject_id=renamed.id,
            correlation_id=renamed.task_id,
            data=payload,
            case_id=renamed.case_id,
            task_id=renamed.task_id,
            session_id=renamed.id,
        )
        self._audit.append(
            case_id=renamed.case_id,
            kind="session.renamed",
            actor=actor,
            payload=payload,
        )
        return self.detail(renamed.id)

    def request_turn_cancel(self, *, turn_id: str, actor: str = "local_operator") -> TurnRecord:
        """Ask a running turn to stop.

        This only *requests* cancellation: the coordinator that owns the turn
        writes its terminal `cancelled` state, so two writers can never disagree
        about the outcome. An already settled turn is returned untouched.
        """

        turn = self._turns.get(turn_id)
        record, changed = self._turns.request_cancel(turn_id)
        if not changed:
            return record
        status = self._harness.status()
        if status.running:
            if status.last_session_id != turn.session_id:
                # Serialized turns mean the running Session should be this one; if
                # it is not, cancelling would stop somebody else's work. Refuse and
                # leave the request recorded rather than interrupt the wrong run.
                raise ConflictError(
                    code="turn.cancel_target_mismatch",
                    message="The running Session is not this turn's Session",
                )
            self._harness.cancel()
        payload: JsonObject = {
            "turn_id": turn.id,
            "session_id": turn.session_id,
            "task_id": turn.task_id,
            "actor": actor,
        }
        self._events.publish(
            event_type="turn.cancel_requested",
            scope_kind="case",
            subject_type="turn",
            subject_id=turn.id,
            correlation_id=turn.task_id,
            data=payload,
            case_id=turn.case_id,
            task_id=turn.task_id,
            session_id=turn.session_id,
        )
        self._audit.append(
            case_id=turn.case_id,
            kind="turn.cancel_requested",
            actor=actor,
            payload=payload,
        )
        return record

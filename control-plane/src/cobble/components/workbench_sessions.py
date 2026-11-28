"""Product-level Session reads composed from the runtime's own records."""

from dataclasses import dataclass

from cobble.components.audit_log import AuditLog
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.storage.agent_sessions import AgentSessionRecord, AgentSessionRepository
from cobble.storage.cases import CaseRepository
from cobble.storage.json_values import JsonObject
from cobble.storage.usage import SessionUsageSummary, UsageLedgerRepository
from cobble.storage.workbench_turns import TurnAggregate, WorkbenchTurnRepository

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
    ) -> None:
        self._sessions = sessions
        self._cases = cases
        self._turns = turns
        self._usage = usage
        self._events = events
        self._audit = audit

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

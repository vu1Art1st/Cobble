"""Prompt-bound Agent execution over task state, checkpoints, and DSH."""

from dataclasses import dataclass
from time import perf_counter
from typing import NoReturn
from uuid import uuid4

from cobble.agent.state import TaskState, can_transition
from cobble.components.harness_control import HarnessControl
from cobble.components.task_execution import TaskExecutionJournal
from cobble.context.planner import ContextPlanner, ContextPlanResult
from cobble.errors import (
    CobbleError,
    InvalidRequestError,
    ModelTurnError,
    ResourceLimitError,
    TurnCancelledError,
)
from cobble.harness.prompt_state import PromptStateRecord, PromptStateWriter
from cobble.harness.session_mirror import SessionMirror
from cobble.prompts.registry import PromptRole
from cobble.storage.agent_sessions import AgentSessionRecord, AgentSessionRepository
from cobble.storage.context_records import ContextPlanRecord
from cobble.storage.json_values import JsonObject
from cobble.storage.task_checkpoints import TaskCheckpointRecord
from cobble.storage.tasks import TaskRecord
from cobble.storage.usage import (
    LlmAttemptRecord,
    LlmCallRecord,
    TokenUsageValues,
    UsageLedgerRepository,
)
from cobble.storage.workbench_turns import TurnRecord, WorkbenchTurnRepository


@dataclass(frozen=True, slots=True)
class AgentTurnResult:
    """Prompt-bound turn result safe for API projection."""

    task: TaskRecord
    session: AgentSessionRecord
    turn: TurnRecord
    plan: ContextPlanRecord
    prompt_state: PromptStateRecord
    checkpoint: TaskCheckpointRecord
    final_response: str
    finish_reason: str | None
    event_count: int
    notification_count: int
    mirrored_event_count: int
    llm_call_id: str
    usage: TokenUsageValues
    provider: str | None = None
    model: str | None = None


class AgentTurnCoordinator:
    """Serialize prompt-bound turns and enforce immutable Session identity."""

    def __init__(
        self,
        *,
        planner: ContextPlanner,
        prompt_state: PromptStateWriter,
        control: HarnessControl,
        sessions: AgentSessionRepository,
        journal: TaskExecutionJournal,
        mirror: SessionMirror,
        usage: UsageLedgerRepository,
        turns: WorkbenchTurnRepository,
    ) -> None:
        self._planner = planner
        self._prompt_state = prompt_state
        self._control = control
        self._sessions = sessions
        self._journal = journal
        self._mirror = mirror
        self._usage = usage
        self._turns = turns

    def run(
        self,
        *,
        task_id: str,
        role: PromptRole,
        user_request: str,
        search_query: str | None = None,
        session_id: str | None = None,
    ) -> AgentTurnResult:
        """Execute one prompt-bound turn with a stable Session identity."""

        self._require_agent_mode()
        with self._journal.serialized():
            return self._run_locked(
                task_id=task_id,
                role=role,
                user_request=user_request,
                search_query=search_query,
                session_id=session_id,
            )

    def wrap_up(self, *, task_id: str, user_request: str) -> AgentTurnResult:
        """Run the reporter role and complete the task."""

        self._require_agent_mode()
        with self._journal.serialized():
            task = self._journal.prepare_wrap_up(task_id)
            return self._run_wrap_up_locked(task=task, user_request=user_request)

    def _run_locked(
        self,
        *,
        task_id: str,
        role: PromptRole,
        user_request: str,
        search_query: str | None,
        session_id: str | None,
    ) -> AgentTurnResult:
        initial = self._tasks_get(task_id)
        existing_session = self._bound_session(
            task=initial,
            role=role,
            session_id=session_id,
        )
        task = self._journal.prepare_turn(initial.id)
        plan = self._planner.plan(
            task_id=task.id,
            role=role,
            user_request=user_request,
            search_query=search_query,
        )
        if not plan.record.sendable:
            return self._blocked_turn(task=task, plan=plan)
        task = self._journal.transition(
            task,
            TaskState.dispatching,
            reason="context_plan_ready",
        )
        return self._execute_turn(
            task=task,
            role=role,
            user_request=user_request,
            plan=plan,
            existing_session=existing_session,
            final_state=TaskState.planning,
            checkpoint_reason="turn",
        )

    def _run_wrap_up_locked(
        self,
        *,
        task: TaskRecord,
        user_request: str,
    ) -> AgentTurnResult:
        plan = self._planner.plan(
            task_id=task.id,
            role=PromptRole.reporter,
            user_request=user_request,
        )
        if not plan.record.sendable:
            return self._blocked_turn(task=task, plan=plan, wrap_up=True)
        return self._execute_turn(
            task=task,
            role=PromptRole.reporter,
            user_request=user_request,
            plan=plan,
            existing_session=None,
            final_state=TaskState.done,
            checkpoint_reason="wrap_up",
            reporting=True,
        )

    def _execute_turn(
        self,
        *,
        task: TaskRecord,
        role: PromptRole,
        user_request: str,
        plan: ContextPlanResult,
        existing_session: AgentSessionRecord | None,
        final_state: TaskState,
        checkpoint_reason: str,
        reporting: bool = False,
    ) -> AgentTurnResult:
        session: AgentSessionRecord | None = None
        state: PromptStateRecord | None = None
        turn: TurnRecord | None = None
        llm_call: LlmCallRecord | None = None
        attempt: LlmAttemptRecord | None = None
        run_started = perf_counter()
        usage_finalized = False
        try:
            state = self._prompt_state.write(plan=plan, role=role)
            session_id = (
                existing_session.id if existing_session is not None else f"session-{uuid4().hex}"
            )
            session = self._begin_session(
                task=task,
                role=role,
                plan=plan,
                session_id=session_id,
                existing=existing_session,
            )
            turn = self._turns.open(
                case_id=task.case_id,
                task_id=task.id,
                session_id=session.id,
                role=role.value,
                input_summary=user_request,
            )
            self._turns.append_message(turn_id=turn.id, role="user", content=user_request)
            control_status = self._control.status()
            llm_call = self._usage.start_call(
                case_id=task.case_id,
                task_id=task.id,
                agent_session_id=session.id,
                context_plan_id=plan.record.id,
                role=role.value,
                provider=control_status.provider,
                model=control_status.model,
                profile_id=control_status.profile,
            )
            attempt = self._usage.start_attempt(
                call_id=llm_call.id,
                provider=control_status.provider,
                model=control_status.model,
            )
            self._record_started(
                task=task,
                session=session,
                plan=plan,
                state=state,
                call_id=llm_call.id,
                attempt_no=attempt.attempt_no,
            )
            if not reporting:
                task = self._journal.transition(
                    task,
                    TaskState.executing,
                    reason="model_dispatch",
                )
            if existing_session is not None and not self._control.status().running:
                self._control.resume(session.id)
            dsh_result = self._control.run(user_request, session_id=session.id)
            elapsed_ms = max(0, round((perf_counter() - run_started) * 1000))
            usage_values = _usage_values(dsh_result.usage)
            if dsh_result.session_id != session.id:
                usage_finalized = True
                self._usage.finish_attempt(
                    attempt_id=attempt.id,
                    status="failed",
                    usage=usage_values,
                    latency_ms=elapsed_ms,
                    error_category="model",
                    error_code="model.session_binding_mismatch",
                )
                self._usage.finish_call(
                    call_id=llm_call.id,
                    status="failed",
                    usage=usage_values,
                    elapsed_ms=elapsed_ms,
                    error_category="model",
                    error_code="model.session_binding_mismatch",
                )
                raise ModelTurnError(
                    "DSH returned a Session ID different from the reserved binding",
                    code="model.session_binding_mismatch",
                )
            if dsh_result.error_code is not None:
                usage_finalized = True
                self._usage.finish_attempt(
                    attempt_id=attempt.id,
                    status="failed",
                    usage=usage_values,
                    latency_ms=elapsed_ms,
                    error_category="model",
                    error_code=dsh_result.error_code,
                )
                self._usage.finish_call(
                    call_id=llm_call.id,
                    status="failed",
                    usage=usage_values,
                    elapsed_ms=elapsed_ms,
                    error_category="model",
                    error_code=dsh_result.error_code,
                )
                raise ModelTurnError(
                    dsh_result.error_message or "Provider turn failed",
                    code=dsh_result.error_code,
                    retryable=dsh_result.error_retryable,
                )
            usage_finalized = True
            self._usage.finish_attempt(
                attempt_id=attempt.id,
                status="completed",
                usage=usage_values,
                latency_ms=elapsed_ms,
            )
            self._usage.finish_call(
                call_id=llm_call.id,
                status="completed",
                usage=usage_values,
                elapsed_ms=elapsed_ms,
            )
            if self._cancel_requested(turn.id):
                # The run came back before the teardown reached it. The call did
                # complete at the provider, but the operator cancelled the turn,
                # so the ledger must not report a clean completed call either.
                self._usage.finish_call(
                    call_id=llm_call.id,
                    status="interrupted",
                    usage=usage_values,
                    elapsed_ms=elapsed_ms,
                    error_category="cancelled",
                    error_code="turn.cancelled",
                )
                self._settle_cancelled(
                    task=task, session=session, turn=turn, llm_call_id=llm_call.id
                )
            mirrored = self._mirror.mirror_if_present(session.id)
            task = self._journal.transition(
                task,
                TaskState.checkpointing,
                reason="turn_completed",
            )
            checkpoint = self._journal.checkpoint(
                task=task,
                reason=checkpoint_reason,
                context_plan_id=plan.record.id,
                agent_session_id=session.id,
                payload=_checkpoint_payload(
                    plan=plan.record,
                    state=state,
                    session=session,
                    call_id=llm_call.id,
                    usage=usage_values,
                ),
            )
            completed = self._sessions.finish(session_id=session.id, status="completed")
            task = self._journal.transition(
                task,
                final_state,
                reason="checkpoint_committed",
            )
            mirrored_count = 0 if mirrored is None else mirrored.new_event_count
            self._record_finished(
                task=task,
                session=completed,
                plan=plan.record,
                checkpoint=checkpoint,
                mirrored_event_count=mirrored_count,
                call_id=llm_call.id,
                usage=usage_values,
            )
            self._turns.append_message(
                turn_id=turn.id,
                role="assistant",
                content=dsh_result.final_response,
            )
            self._turns.finish(
                turn_id=turn.id,
                status="completed",
                finish_reason=dsh_result.finish_reason,
                usage=_usage_payload(
                    usage_values,
                    provider=control_status.provider,
                    model=control_status.model,
                ),
                llm_call_id=llm_call.id,
                tool_run_ids=_tool_run_ids(dsh_result.events),
            )
            return AgentTurnResult(
                task=task,
                session=completed,
                turn=self._turns.get(turn.id),
                plan=plan.record,
                prompt_state=state,
                checkpoint=checkpoint,
                final_response=dsh_result.final_response,
                finish_reason=dsh_result.finish_reason,
                event_count=len(dsh_result.events),
                notification_count=dsh_result.notification_count,
                mirrored_event_count=mirrored_count,
                llm_call_id=llm_call.id,
                usage=usage_values,
                provider=control_status.provider,
                model=control_status.model,
            )
        except TurnCancelledError:
            # A cancellation is an operator decision, not a failure: settle it
            # once here and never route it through the failure path.
            raise
        except CobbleError as error:
            cancelled = turn is not None and self._cancel_requested(turn.id)
            if llm_call is not None and not usage_finalized and cancelled:
                # Account for the unfinished attempt and call against the
                # cancellation so the ledger does not blame the provider for an
                # operator decision, and does not leave the attempt open.
                cancelled_ms = max(0, round((perf_counter() - run_started) * 1000))
                if attempt is not None:
                    self._usage.finish_attempt(
                        attempt_id=attempt.id,
                        status="interrupted",
                        usage=_empty_usage(),
                        latency_ms=cancelled_ms,
                        error_category="cancelled",
                        error_code="turn.cancelled",
                    )
                self._usage.finish_call(
                    call_id=llm_call.id,
                    status="interrupted",
                    usage=_empty_usage(),
                    elapsed_ms=cancelled_ms,
                    error_category="cancelled",
                    error_code="turn.cancelled",
                )
                usage_finalized = True
            if llm_call is not None and not usage_finalized:
                elapsed_ms = max(0, round((perf_counter() - run_started) * 1000))
                empty_usage = _empty_usage()
                if attempt is not None:
                    self._usage.finish_attempt(
                        attempt_id=attempt.id,
                        status="failed",
                        usage=empty_usage,
                        latency_ms=elapsed_ms,
                        error_category=error.category.value,
                        error_code=error.code,
                    )
                self._usage.finish_call(
                    call_id=llm_call.id,
                    status="failed",
                    usage=empty_usage,
                    elapsed_ms=elapsed_ms,
                    error_category=error.category.value,
                    error_code=error.code,
                )
            if cancelled and turn is not None:
                self._settle_cancelled(
                    task=task,
                    session=session,
                    turn=turn,
                    llm_call_id=None if llm_call is None else llm_call.id,
                )
            if turn is not None:
                self._turns.finish(
                    turn_id=turn.id,
                    status="failed",
                    error={"code": error.code, "category": error.category.value},
                    llm_call_id=None if llm_call is None else llm_call.id,
                )
            self._handle_failure(
                task=task,
                session=session,
                plan=plan,
                state=state,
                error=error,
            )

    def _cancel_requested(self, turn_id: str) -> bool:
        """Report whether an operator asked to cancel this turn."""

        return self._turns.get(turn_id).cancel_requested_at is not None

    def _settle_cancelled(
        self,
        *,
        task: TaskRecord,
        session: AgentSessionRecord | None,
        turn: TurnRecord,
        llm_call_id: str | None,
    ) -> NoReturn:
        """Settle a cancelled turn and stop the task where it stands.

        The turn is the record of what the operator asked for; the task becomes
        `interrupted`, which is resumable, rather than `failed`, which would
        misreport an operator decision as a defect.
        """

        self._turns.finish(
            turn_id=turn.id,
            status="cancelled",
            finish_reason="cancelled",
            llm_call_id=llm_call_id,
        )
        if session is not None:
            self._sessions.finish(session_id=session.id, status="interrupted")
        if can_transition(task.status, TaskState.interrupted):
            interrupted = self._journal.transition(
                task,
                TaskState.interrupted,
                reason="turn_cancelled",
            )
            self._journal.record_event(
                task=interrupted,
                kind="task.cancelled",
                payload={"turn_id": turn.id, "session_id": None if session is None else session.id},
            )
        raise TurnCancelledError()

    def _begin_session(
        self,
        *,
        task: TaskRecord,
        role: PromptRole,
        plan: ContextPlanResult,
        session_id: str,
        existing: AgentSessionRecord | None,
    ) -> AgentSessionRecord:
        if existing is None:
            return self._sessions.create_running(
                session_id=session_id,
                case_id=task.case_id,
                task_id=task.id,
                role=role.value,
                context_plan_id=plan.record.id,
            )
        return self._sessions.begin(session_id=session_id, context_plan_id=plan.record.id)

    def _bound_session(
        self,
        *,
        task: TaskRecord,
        role: PromptRole,
        session_id: str | None,
    ) -> AgentSessionRecord | None:
        if session_id is None:
            return None
        session = self._sessions.get(session_id)
        if (
            session.case_id != task.case_id
            or session.task_id != task.id
            or session.role != role.value
        ):
            raise InvalidRequestError(
                code="agent.session_binding_mismatch",
                message="Agent Session belongs to a different case, task, or role",
            )
        return session

    def _blocked_turn(
        self,
        *,
        task: TaskRecord,
        plan: ContextPlanResult,
        wrap_up: bool = False,
    ) -> NoReturn:
        interrupted = wrap_up
        if interrupted:
            task = self._journal.transition(
                task,
                TaskState.interrupted,
                reason="context_blocked",
            )
        else:
            task = self._journal.transition(
                task,
                TaskState.paused,
                reason="context_blocked",
            )
        checkpoint = self._journal.checkpoint(
            task=task,
            reason="context_blocked",
            context_plan_id=plan.record.id,
            payload={
                "state": plan.record.state,
                "estimated_tokens": plan.record.estimated_tokens,
                "input_budget_tokens": plan.record.input_budget_tokens,
            },
        )
        self._journal.record_event(
            task=task,
            kind="budget.warning",
            payload={
                "checkpoint_id": checkpoint.id,
                "plan_id": plan.record.id,
                "state": plan.record.state,
            },
        )
        raise ResourceLimitError(
            code="context.plan_blocked",
            message="Context Plan is blocked by the active policy",
            hint="Compact context and recover the task before another model turn",
        )

    def _handle_failure(
        self,
        *,
        task: TaskRecord,
        session: AgentSessionRecord | None,
        plan: ContextPlanResult,
        state: PromptStateRecord | None,
        error: CobbleError,
    ) -> NoReturn:
        mirror_error: CobbleError | None = None
        if session is not None:
            try:
                self._mirror.mirror_if_present(session.id)
            except CobbleError as exc:
                mirror_error = exc
        if task.status in {
            TaskState.planning.value,
            TaskState.dispatching.value,
            TaskState.executing.value,
            TaskState.checkpointing.value,
            TaskState.reporting.value,
            TaskState.paused.value,
            TaskState.interrupted.value,
        }:
            task = self._journal.transition(
                task,
                TaskState.failed,
                reason="agent_failure",
            )
        if session is not None:
            self._sessions.finish(session_id=session.id, status="failed")
        checkpoint = self._journal.checkpoint(
            task=task,
            reason="failure",
            context_plan_id=plan.record.id,
            agent_session_id=None if session is None else session.id,
            payload=_failure_payload(
                plan=plan.record,
                state=state,
                session=session,
                error=mirror_error or error,
            ),
        )
        self._journal.record_event(
            task=task,
            kind="task.failed",
            payload={
                "checkpoint_id": checkpoint.id,
                "plan_id": plan.record.id,
                "error_code": (mirror_error or error).code,
            },
        )
        if mirror_error is not None:
            raise mirror_error from error
        raise error

    def _record_started(
        self,
        *,
        task: TaskRecord,
        session: AgentSessionRecord,
        plan: ContextPlanResult,
        state: PromptStateRecord,
        call_id: str,
        attempt_no: int,
    ) -> None:
        self._journal.record_event(
            task=task,
            kind="llm.call.started",
            payload={
                "session_id": session.id,
                "call_id": call_id,
                "attempt_no": attempt_no,
                "plan_id": plan.record.id,
                "role": session.role,
                "state": plan.record.state,
                "estimated_tokens": plan.record.estimated_tokens,
                "input_budget_tokens": plan.record.input_budget_tokens,
                "stable_prefix_sha256": state.stable_prefix_sha256,
                "dynamic_context_sha256": state.dynamic_context_sha256,
            },
        )

    def _record_finished(
        self,
        *,
        task: TaskRecord,
        session: AgentSessionRecord,
        plan: ContextPlanRecord,
        checkpoint: TaskCheckpointRecord,
        mirrored_event_count: int,
        call_id: str,
        usage: TokenUsageValues,
    ) -> None:
        self._journal.record_event(
            task=task,
            kind="llm.call.finished",
            payload={
                "session_id": session.id,
                "plan_id": plan.id,
                "checkpoint_id": checkpoint.id,
                "call_id": call_id,
                "status": "completed",
                "mirrored_event_count": mirrored_event_count,
                "input_tokens": usage.input_tokens,
                "output_tokens": usage.output_tokens,
                "total_tokens": usage.total_tokens,
                "usage_complete": usage.usage_complete,
            },
        )

    def _tasks_get(self, task_id: str) -> TaskRecord:
        return self._journal.task(task_id)

    def _require_agent_mode(self) -> None:
        if self._control.mode != "agent":
            raise InvalidRequestError(
                code="harness.mode_agent_required",
                message="Agent turns require Agent harness mode",
            )


def _usage_payload(
    usage: TokenUsageValues,
    *,
    provider: str | None = None,
    model: str | None = None,
) -> JsonObject:
    """Project turn usage into its stored JSON object.

    The provider and model are part of the usage a caller reads back: a token
    count without the model that produced it cannot be priced or compared.
    """

    return {
        "provider": provider,
        "model": model,
        "input_tokens": usage.input_tokens,
        "output_tokens": usage.output_tokens,
        "total_tokens": usage.total_tokens,
        "cache_read_tokens": usage.cache_read_tokens,
        "cache_write_tokens": usage.cache_write_tokens,
        "reasoning_tokens": usage.reasoning_tokens,
        "usage_source": usage.usage_source,
        "usage_complete": usage.usage_complete,
    }


def _tool_run_ids(events: tuple[dict[str, object], ...]) -> tuple[str, ...]:
    """Collect the tool run ids a turn produced, in first-seen order."""

    seen: dict[str, None] = {}
    for event in events:
        candidate = event.get("tool_run_id")
        if isinstance(candidate, str) and candidate:
            seen.setdefault(candidate, None)
    return tuple(seen)


def _usage_values(usage: object) -> TokenUsageValues:
    return TokenUsageValues(
        input_tokens=int(getattr(usage, "input_tokens", 0)),
        output_tokens=int(getattr(usage, "output_tokens", 0)),
        total_tokens=int(getattr(usage, "total_tokens", 0)),
        cache_read_tokens=int(getattr(usage, "cache_read_tokens", 0)),
        cache_write_tokens=int(getattr(usage, "cache_write_tokens", 0)),
        reasoning_tokens=int(getattr(usage, "reasoning_tokens", 0)),
        usage_source=str(getattr(usage, "usage_source", "unavailable")),
        usage_complete=bool(getattr(usage, "usage_complete", False)),
    )


def _empty_usage() -> TokenUsageValues:
    return TokenUsageValues(
        input_tokens=0,
        output_tokens=0,
        total_tokens=0,
        cache_read_tokens=0,
        cache_write_tokens=0,
        reasoning_tokens=0,
        usage_source="unavailable",
        usage_complete=False,
    )


def _checkpoint_payload(
    *,
    plan: ContextPlanRecord,
    state: PromptStateRecord,
    session: AgentSessionRecord,
    call_id: str,
    usage: TokenUsageValues,
) -> JsonObject:
    return {
        "session_id": session.id,
        "role": session.role,
        "plan_id": plan.id,
        "plan_sha256": plan.plan_sha256,
        "stable_prefix_sha256": state.stable_prefix_sha256,
        "dynamic_context_sha256": state.dynamic_context_sha256,
        "estimated_tokens": plan.estimated_tokens,
        "input_budget_tokens": plan.input_budget_tokens,
        "call_id": call_id,
        "input_tokens": usage.input_tokens,
        "output_tokens": usage.output_tokens,
        "total_tokens": usage.total_tokens,
        "usage_complete": usage.usage_complete,
    }


def _failure_payload(
    *,
    plan: ContextPlanRecord,
    state: PromptStateRecord | None,
    session: AgentSessionRecord | None,
    error: CobbleError,
) -> JsonObject:
    payload: JsonObject = {
        "plan_id": plan.id,
        "plan_sha256": plan.plan_sha256,
        "error_code": error.code,
    }
    if state is not None:
        payload["stable_prefix_sha256"] = state.stable_prefix_sha256
        payload["dynamic_context_sha256"] = state.dynamic_context_sha256
    if session is not None:
        payload["session_id"] = session.id
        payload["role"] = session.role
    return payload

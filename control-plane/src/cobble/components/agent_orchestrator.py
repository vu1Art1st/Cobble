"""Planner -> persistent intent -> ToolBroker -> worker orchestration."""

from dataclasses import dataclass
from enum import StrEnum

from pydantic import ValidationError

from cobble.agent.intents import PlannedIntent, parse_planner_output
from cobble.agent.state import TaskState
from cobble.components.agent_turn import AgentTurnCoordinator, AgentTurnResult
from cobble.components.task_execution import TaskExecutionJournal
from cobble.errors import CobbleError, InvalidRequestError
from cobble.prompts.registry import PromptRole
from cobble.storage.intents import TaskIntentInput, TaskIntentRecord, TaskIntentRepository
from cobble.storage.json_values import JsonObject
from cobble.storage.tasks import TaskRecord
from cobble.tools.broker import ToolBroker
from cobble.tools.catalog import ToolActionDefinition, ToolCatalog
from cobble.tools.contracts import (
    ToolCallRequest,
    ToolCallResult,
    ToolLane,
    ToolName,
    ToolRole,
    ToolRunStatus,
)


class OrchestrationStatus(StrEnum):
    """Terminal state of one orchestration request."""

    completed = "completed"
    partial = "partial"
    awaiting_approval = "awaiting_approval"
    failed = "failed"


@dataclass(frozen=True, slots=True)
class IntentOutcome:
    """One persisted intent and its tool/worker outcome."""

    intent: TaskIntentRecord
    tool_result: ToolCallResult | None
    worker_turn: AgentTurnResult | None


@dataclass(frozen=True, slots=True)
class OrchestrationResult:
    """Result of one planner/worker loop."""

    task: TaskRecord
    status: OrchestrationStatus
    planner_turn: AgentTurnResult | None
    outcomes: tuple[IntentOutcome, ...]


class AgentOrchestrator:
    """Execute validated planner intents sequentially through ToolBroker."""

    def __init__(
        self,
        *,
        turns: AgentTurnCoordinator,
        journal: TaskExecutionJournal,
        intents: TaskIntentRepository,
        tools: ToolBroker,
        catalog: ToolCatalog,
    ) -> None:
        self._turns = turns
        self._journal = journal
        self._intents = intents
        self._tools = tools
        self._catalog = catalog

    def run(
        self,
        *,
        task_id: str,
        user_request: str,
        search_query: str | None = None,
        session_id: str | None = None,
        max_intents: int = 3,
    ) -> OrchestrationResult:
        """Run one bounded planner/worker loop."""

        with self._journal.serialized():
            planner_turn = self._turns.run(
                task_id=task_id,
                role=PromptRole.planner,
                user_request=user_request,
                search_query=search_query,
                session_id=session_id,
            )
            planned = parse_planner_output(
                planner_turn.final_response,
                max_intents=max_intents,
            )
            if not planned:
                return OrchestrationResult(
                    task=planner_turn.task,
                    status=OrchestrationStatus.completed,
                    planner_turn=planner_turn,
                    outcomes=(),
                )
            inputs = self._validate_intents(planned)
            records = self._intents.create_many(
                case_id=planner_turn.task.case_id,
                task_id=planner_turn.task.id,
                intents=inputs,
            )
            return self._execute_intents(
                task=planner_turn.task,
                planner_turn=planner_turn,
                intents=records,
            )

    def resume_for_run(
        self,
        *,
        run_id: str,
        decision: str,
    ) -> OrchestrationResult | None:
        """Resume an intent after its approval decision, when applicable."""

        with self._journal.serialized():
            intent = self._intents.find_by_tool_run_id(run_id)
            if intent is None:
                return None
            task = self._journal.task(intent.task_id)
            if task.status != TaskState.paused.value:
                raise InvalidRequestError(
                    code="task.state_conflict",
                    message="Task is not paused for approval resolution",
                )
            task = self._journal.transition(
                task,
                TaskState.planning,
                reason=f"approval_{decision}",
            )
            intents = self._intents.list_from_sequence(
                case_id=task.case_id,
                task_id=task.id,
                sequence=intent.sequence,
            )
            return self._execute_intents(
                task=task,
                planner_turn=None,
                intents=intents,
            )

    def resume_intent(self, *, task_id: str, intent_id: str) -> OrchestrationResult:
        """Explicitly resume one approval-waiting intent."""

        with self._journal.serialized():
            intent = self._intents.get(intent_id)
            task = self._journal.task(task_id)
            if intent.task_id != task.id or intent.status != "awaiting_approval":
                raise InvalidRequestError(
                    code="agent.intent_not_resumable",
                    message="Intent is not awaiting approval on this task",
                )
            if task.status == TaskState.paused.value:
                task = self._journal.transition(
                    task,
                    TaskState.planning,
                    reason="approval_resume_requested",
                )
            intents = self._intents.list_from_sequence(
                case_id=task.case_id,
                task_id=task.id,
                sequence=intent.sequence,
            )
            return self._execute_intents(
                task=task,
                planner_turn=None,
                intents=intents,
            )

    def list_intents(
        self,
        *,
        task_id: str,
        limit: int = 100,
    ) -> tuple[TaskIntentRecord, ...]:
        """List persisted intents for one task."""

        task = self._journal.task(task_id)
        return self._intents.list_for_task(
            case_id=task.case_id,
            task_id=task.id,
            limit=limit,
        )

    def _validate_intents(
        self,
        planned: tuple[PlannedIntent, ...],
    ) -> tuple[TaskIntentInput, ...]:
        inputs: list[TaskIntentInput] = []
        for sequence, item in enumerate(planned, start=1):
            definition = self._catalog.resolve(item.tool, item.action)
            _validate_arguments(definition, item)
            inputs.append(
                TaskIntentInput(
                    sequence=sequence,
                    lane=definition.lane.value,
                    worker_role=_worker_role(definition.lane).value,
                    tool=item.tool.value,
                    action=item.action,
                    reason=item.reason,
                    arguments=item.arguments,
                )
            )
        return tuple(inputs)

    def _execute_intents(
        self,
        *,
        task: TaskRecord,
        planner_turn: AgentTurnResult | None,
        intents: tuple[TaskIntentRecord, ...],
    ) -> OrchestrationResult:
        outcomes: list[IntentOutcome] = []
        for stored in intents:
            if stored.status in {"completed", "failed", "cancelled"}:
                outcomes.append(IntentOutcome(stored, None, None))
                continue
            if task.status == TaskState.planning.value:
                task = self._journal.transition(
                    task,
                    TaskState.dispatching,
                    reason="intent_batch_ready",
                )
            task = self._journal.transition(
                task,
                TaskState.executing,
                reason="intent_dispatch",
            )
            running = (
                self._intents.mark_resuming(stored.id)
                if stored.status == "awaiting_approval"
                else self._intents.mark_running(stored.id)
            )
            try:
                tool_result = self._tools.execute(
                    ToolCallRequest(
                        case_id=task.case_id,
                        task_id=task.id,
                        tool=ToolName(running.tool),
                        action=running.action,
                        arguments=running.arguments,
                        requester="model-planner",
                        role=ToolRole.model_agent,
                        idempotency_key=f"intent:{running.id}",
                    )
                )
            except CobbleError as error:
                failed = self._intents.mark_failed(
                    intent_id=running.id,
                    tool_run_id=None,
                    error={"code": error.code, "message": error.message},
                )
                outcomes.append(IntentOutcome(failed, None, None))
                task = self._finish_partial(task=task, intent=failed, error_code=error.code)
                return OrchestrationResult(
                    task=task,
                    status=OrchestrationStatus.partial,
                    planner_turn=planner_turn,
                    outcomes=tuple(outcomes),
                )
            if tool_result.status is ToolRunStatus.awaiting_approval:
                await_result = self._intents.mark_awaiting_approval(
                    intent_id=running.id,
                    tool_run_id=tool_result.run_id,
                    error=_tool_error(tool_result),
                )
                outcomes.append(IntentOutcome(await_result, tool_result, None))
                task = self._journal.transition(
                    task,
                    TaskState.paused,
                    reason="intent_approval",
                )
                self._journal.checkpoint(
                    task=task,
                    reason="intent_approval",
                    payload={
                        "intent_id": await_result.id,
                        "tool_run_id": tool_result.run_id,
                        "approval_id": tool_result.approval_id,
                    },
                )
                return OrchestrationResult(
                    task=task,
                    status=OrchestrationStatus.awaiting_approval,
                    planner_turn=planner_turn,
                    outcomes=tuple(outcomes),
                )
            if tool_result.status is not ToolRunStatus.completed:
                failed = self._intents.mark_failed(
                    intent_id=running.id,
                    tool_run_id=tool_result.run_id,
                    error=_tool_error(tool_result),
                )
                outcomes.append(IntentOutcome(failed, tool_result, None))
                task = self._finish_partial(
                    task=task,
                    intent=failed,
                    error_code=(tool_result.error.code if tool_result.error else "tool.failed"),
                )
                return OrchestrationResult(
                    task=task,
                    status=OrchestrationStatus.partial,
                    planner_turn=planner_turn,
                    outcomes=tuple(outcomes),
                )
            task = self._journal.transition(
                task,
                TaskState.checkpointing,
                reason="intent_completed",
            )
            self._journal.checkpoint(
                task=task,
                reason="intent",
                payload={
                    "intent_id": running.id,
                    "tool_run_id": tool_result.run_id,
                    "tool_status": tool_result.status.value,
                },
            )
            task = self._journal.transition(
                task,
                TaskState.planning,
                reason="intent_checkpoint_committed",
            )
            try:
                worker_turn = self._turns.run(
                    task_id=task.id,
                    role=PromptRole(running.worker_role),
                    user_request=_worker_request(running, tool_result),
                )
            except CobbleError as error:
                failed = self._intents.mark_failed(
                    intent_id=running.id,
                    tool_run_id=tool_result.run_id,
                    error={"code": error.code, "message": error.message},
                )
                outcomes.append(IntentOutcome(failed, tool_result, None))
                return OrchestrationResult(
                    task=self._journal.task(task.id),
                    status=OrchestrationStatus.partial,
                    planner_turn=planner_turn,
                    outcomes=tuple(outcomes),
                )
            completed = self._intents.mark_completed(
                intent_id=running.id,
                tool_run_id=tool_result.run_id,
                worker_session_id=worker_turn.session.id,
                worker_summary=worker_turn.final_response,
            )
            outcomes.append(IntentOutcome(completed, tool_result, worker_turn))
            task = worker_turn.task
        return OrchestrationResult(
            task=task,
            status=OrchestrationStatus.completed,
            planner_turn=planner_turn,
            outcomes=tuple(outcomes),
        )

    def _finish_partial(
        self,
        *,
        task: TaskRecord,
        intent: TaskIntentRecord,
        error_code: str,
    ) -> TaskRecord:
        task = self._journal.transition(
            task,
            TaskState.checkpointing,
            reason="intent_failed",
        )
        self._journal.checkpoint(
            task=task,
            reason="intent_failure",
            payload={"intent_id": intent.id, "error_code": error_code},
        )
        return self._journal.transition(
            task,
            TaskState.planning,
            reason="intent_failure_checkpoint_committed",
        )


def _validate_arguments(definition: ToolActionDefinition, intent: PlannedIntent) -> None:
    try:
        definition.arguments_model.model_validate(intent.arguments)
    except ValidationError as exc:
        raise InvalidRequestError(
            code="agent.intent_arguments_invalid",
            message="Planner intent arguments do not match the tool schema",
            hint=f"Tool action {intent.tool.value}.{intent.action} requires registered arguments",
        ) from exc


def _worker_role(lane: ToolLane) -> PromptRole:
    if lane is ToolLane.device:
        return PromptRole.device_worker
    if lane is ToolLane.static:
        return PromptRole.static_worker
    if lane is ToolLane.network:
        return PromptRole.network_worker
    return PromptRole.summarizer


def _tool_error(result: ToolCallResult) -> JsonObject:
    if result.error is None:
        return {"code": "tool.awaiting_approval"}
    return {"code": result.error.code, "message": result.error.message}


def _worker_request(intent: TaskIntentRecord, result: ToolCallResult) -> str:
    return (
        f"Summarize the completed {intent.tool}.{intent.action} intent. "
        f"Planner reason: {intent.reason}. Tool summary: {result.summary}"
    )

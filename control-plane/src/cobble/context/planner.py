"""Deterministic context selection from case, Tool Run, evidence, and summary stores."""

import math
from collections.abc import Sequence
from dataclasses import dataclass
from hashlib import sha256

from pydantic import JsonValue

from cobble.context.policy import (
    ContextPolicyCatalog,
    ContextPolicyValues,
    ContextState,
)
from cobble.prompts.registry import PromptRegistry, PromptRole
from cobble.storage.cases import CaseRecord, CaseRepository
from cobble.storage.context_records import (
    ContextPlanInput,
    ContextPlanRecord,
    ContextPlanRepository,
    ContextSummaryRecord,
    ContextSummaryRepository,
)
from cobble.storage.evidence import EvidenceRecord, EvidenceStore
from cobble.storage.json_values import JsonObject, encode_json_object
from cobble.storage.tasks import TaskRecord, TaskRepository
from cobble.storage.tool_runs import ToolRunRecord, ToolRunRepository
from cobble.storage.values import require_text

_TRUNCATION_SUFFIX = "\n[truncated]"


@dataclass(frozen=True, slots=True)
class ContextSegment:
    """One selected dynamic-context contribution."""

    kind: str
    source_id: str
    title: str
    content: str
    content_sha256: str
    estimated_tokens: int
    priority: int
    truncated: bool
    untrusted: bool


@dataclass(frozen=True, slots=True)
class ContextPlanResult:
    """Persisted plan plus in-memory text for downstream Prompt Context."""

    record: ContextPlanRecord
    segments: tuple[ContextSegment, ...]
    dropped_reasons: tuple[str, ...]


class ContextPlanner:
    """Select bounded case-scoped dynamic context without loading whole artifacts."""

    def __init__(
        self,
        *,
        plans: ContextPlanRepository,
        summaries: ContextSummaryRepository,
        policies: ContextPolicyCatalog,
        prompts: PromptRegistry,
        cases: CaseRepository,
        tasks: TaskRepository,
        evidence: EvidenceStore,
        tool_runs: ToolRunRepository,
    ) -> None:
        self._plans = plans
        self._summaries = summaries
        self._policies = policies
        self._prompts = prompts
        self._cases = cases
        self._tasks = tasks
        self._evidence = evidence
        self._tool_runs = tool_runs

    def plan(
        self,
        *,
        task_id: str,
        role: PromptRole,
        user_request: str,
        search_query: str | None = None,
    ) -> ContextPlanResult:
        """Build and append one deterministic Context Plan."""

        task = self._tasks.get(task_id)
        case = self._cases.get(task.case_id)
        policy_snapshot = self._policies.active()
        policy = policy_snapshot.policy
        request = require_text(user_request, field="context_request", max_length=32_000)
        candidates = self._collect(
            task=task,
            case=case,
            user_request=request,
            query=search_query,
        )
        initial_tokens = sum(item.estimated_tokens for item in candidates)
        state = policy.evaluate(initial_tokens)
        selected, dropped = _apply_state(candidates, state=state, policy=policy)
        selected_tokens = sum(item.estimated_tokens for item in selected)
        template_id, prompt_version = self._prompts.template_identity(role)
        plan_json = _plan_json(
            segments=selected,
            dropped=dropped,
            state=state,
            initial_tokens=initial_tokens,
        )
        record = self._plans.append(
            ContextPlanInput(
                case_id=case.id,
                task_id=task.id,
                role=role.value,
                prompt_template_id=template_id,
                prompt_version=prompt_version,
                stable_prefix_sha256=self._prompts.stable_prefix_sha256(role),
                policy_id=policy.policy_id,
                policy_version=policy.version,
                policy_sha256=policy_snapshot.policy_sha256,
                request_sha256=sha256(request.encode("utf-8")).hexdigest(),
                state=state.value,
                estimated_tokens=selected_tokens,
                input_budget_tokens=policy.input_budget_tokens,
                sendable=state is not ContextState.block,
                plan=plan_json,
            )
        )
        return ContextPlanResult(
            record=record,
            segments=selected,
            dropped_reasons=dropped,
        )

    def _collect(
        self,
        *,
        task: TaskRecord,
        case: CaseRecord,
        user_request: str,
        query: str | None,
    ) -> tuple[ContextSegment, ...]:
        policy = self._policies.active().policy
        candidates = [
            _segment(
                kind="user_request",
                source_id=task.id,
                title="Current user request",
                content=user_request,
                priority=0,
                max_chars=32_000,
            ),
            _segment(
                kind="case_context",
                source_id=case.id,
                title="Case scope and task goal",
                content=(
                    f"case_id={case.id}\ncase_name={case.name}\nscope={case.scope}\n"
                    f"task_id={task.id}\ntask_goal={task.goal}\ntask_status={task.status}"
                ),
                priority=10,
                max_chars=6_000,
            ),
        ]
        summaries = self._summaries.list_for_task(
            case_id=case.id,
            task_id=task.id,
            limit=policy.active_summary_limit,
        )
        candidates.extend(_summary_segments(summaries, policy))
        runs = self._tool_runs.list_for_task(
            case_id=case.id,
            task_id=task.id,
            limit=policy.recent_tool_run_limit,
        )
        candidates.extend(_tool_run_segments(runs, policy))
        references = self._evidence.list_references(
            case_id=case.id,
            limit=policy.retrieval_max_chunks,
        )
        candidates.extend(_evidence_segments(references, policy))
        if query is not None and query.strip():
            candidates.extend(self._fts_segments(case.id, query, policy))
        return tuple(candidates)

    def _fts_segments(
        self,
        case_id: str,
        query: str,
        policy: ContextPolicyValues,
    ) -> tuple[ContextSegment, ...]:
        if policy.retrieval_max_chunks == 0:
            return ()
        results = self._evidence.search(
            case_id=case_id,
            query=query,
            limit=policy.retrieval_max_chunks,
        )
        return tuple(
            _segment(
                kind="retrieved_evidence",
                source_id=result.chunk.id,
                title=f"FTS {result.chunk.locator}",
                content=(
                    f"chunk_id={result.chunk.id}\n"
                    f"artifact_id={result.chunk.artifact_id}\n"
                    f"locator={result.chunk.locator}\n"
                    f"content={result.chunk.content}"
                ),
                priority=50 + index,
                max_chars=2_000,
            )
            for index, result in enumerate(results)
        )


def estimate_tokens(text: str) -> int:
    """Estimate tokens conservatively without claiming Provider Usage."""

    if not text:
        return 0
    ascii_count = sum(1 for character in text if ord(character) < 128)
    non_ascii_count = len(text) - ascii_count
    return max(1, math.ceil(ascii_count / 4) + non_ascii_count)


def _segment(
    *,
    kind: str,
    source_id: str,
    title: str,
    content: str,
    priority: int,
    max_chars: int,
) -> ContextSegment:
    truncated = len(content) > max_chars
    bounded = content[:max_chars] + _TRUNCATION_SUFFIX if truncated else content
    return ContextSegment(
        kind=kind,
        source_id=source_id,
        title=title,
        content=bounded,
        content_sha256=sha256(bounded.encode("utf-8")).hexdigest(),
        estimated_tokens=estimate_tokens(bounded),
        priority=priority,
        truncated=truncated,
        untrusted=True,
    )


def _summary_segments(
    summaries: tuple[ContextSummaryRecord, ...],
    policy: ContextPolicyValues,
) -> tuple[ContextSegment, ...]:
    return tuple(
        _segment(
            kind=f"summary:{summary.kind}",
            source_id=summary.id,
            title=f"{summary.kind} generation {summary.generation}",
            content=summary.body,
            priority=20 + index,
            max_chars=policy.summary_max_chars,
        )
        for index, summary in enumerate(summaries)
    )


def _tool_run_segments(
    runs: tuple[ToolRunRecord, ...],
    policy: ContextPolicyValues,
) -> tuple[ContextSegment, ...]:
    return tuple(
        _segment(
            kind="tool_run",
            source_id=run.id,
            title=f"{run.tool}.{run.action} {run.status}",
            content=_tool_run_text(run),
            priority=30 + index,
            max_chars=policy.tool_output_summary_chars,
        )
        for index, run in enumerate(runs)
    )


def _evidence_segments(
    references: tuple[EvidenceRecord, ...],
    policy: ContextPolicyValues,
) -> tuple[ContextSegment, ...]:
    return tuple(
        _segment(
            kind="evidence",
            source_id=evidence.id,
            title=f"{evidence.confidence} {evidence.locator}",
            content=(
                f"evidence_id={evidence.id}\nconfidence={evidence.confidence}\n"
                f"artifact_id={evidence.artifact_id}\nchunk_id={evidence.chunk_id}\n"
                f"locator={evidence.locator}\nnote={evidence.note}"
            ),
            priority=40 + index,
            max_chars=policy.tool_output_summary_chars,
        )
        for index, evidence in enumerate(references)
    )


def _tool_run_text(run: ToolRunRecord) -> str:
    result = run.result or {}
    summary = result.get("summary")
    safe_summary = summary if isinstance(summary, str) else ""
    body = (
        f"run_id={run.id}\ntool={run.tool}\naction={run.action}\nstatus={run.status}\n"
        f"summary={safe_summary}"
    )
    return body


def _apply_state(
    candidates: Sequence[ContextSegment],
    *,
    state: ContextState,
    policy: ContextPolicyValues,
) -> tuple[tuple[ContextSegment, ...], tuple[str, ...]]:
    if state in {ContextState.normal, ContextState.summarize}:
        return tuple(candidates), ()
    if state is ContextState.compact:
        retrieval_limit = max(1, policy.retrieval_max_chunks // 2)
        return _drop_after(
            candidates,
            kind_prefix="retrieved_evidence",
            keep=retrieval_limit,
            reason="compact",
        )
    tool_keep = max(1, policy.recent_tool_run_limit // 2)
    summary_keep = 1
    selected: list[ContextSegment] = []
    dropped: list[str] = []
    tool_count = 0
    summary_count = 0
    for item in candidates:
        if item.kind == "retrieved_evidence":
            dropped.append(f"{item.kind}:{item.source_id}:trim")
            continue
        if item.kind == "tool_run":
            tool_count += 1
            if tool_count > tool_keep:
                dropped.append(f"{item.kind}:{item.source_id}:trim")
                continue
        if item.kind.startswith("summary:"):
            summary_count += 1
            if summary_count > summary_keep:
                dropped.append(f"{item.kind}:{item.source_id}:trim")
                continue
        selected.append(item)
    return tuple(selected), tuple(dropped)


def _drop_after(
    candidates: Sequence[ContextSegment],
    *,
    kind_prefix: str,
    keep: int,
    reason: str,
) -> tuple[tuple[ContextSegment, ...], tuple[str, ...]]:
    selected: list[ContextSegment] = []
    dropped: list[str] = []
    count = 0
    for item in candidates:
        if item.kind.startswith(kind_prefix):
            count += 1
            if count > keep:
                dropped.append(f"{item.kind}:{item.source_id}:{reason}")
                continue
        selected.append(item)
    return tuple(selected), tuple(dropped)


def _plan_json(
    *,
    segments: tuple[ContextSegment, ...],
    dropped: tuple[str, ...],
    state: ContextState,
    initial_tokens: int,
) -> JsonObject:
    metadata: list[JsonValue] = [
        {
            "kind": item.kind,
            "source_id": item.source_id,
            "title": item.title,
            "content_sha256": item.content_sha256,
            "estimated_tokens": item.estimated_tokens,
            "priority": item.priority,
            "truncated": item.truncated,
            "untrusted": item.untrusted,
        }
        for item in segments
    ]
    plan: JsonObject = {
        "estimated": True,
        "state": state.value,
        "initial_estimated_tokens": initial_tokens,
        "segments": metadata,
        "dropped_reasons": list(dropped),
    }
    encode_json_object(plan)
    return plan

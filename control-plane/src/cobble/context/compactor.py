"""Deterministic phase summaries and cold digests over covered source members."""

from collections.abc import Sequence
from dataclasses import dataclass

from cobble.context.policy import ContextPolicyCatalog, ContextPolicyValues
from cobble.errors import InvalidRequestError
from cobble.storage.context_records import (
    ContextSummaryInput,
    ContextSummaryRecord,
    ContextSummaryRepository,
    SummarySourceInput,
)
from cobble.storage.evidence import EvidenceRecord, EvidenceStore
from cobble.storage.json_values import JsonObject, encode_json_object
from cobble.storage.tasks import TaskRepository
from cobble.storage.tool_runs import ToolRunRecord, ToolRunRepository

GENERATOR_ID = "deterministic-fake-v1"
_SUMMARY_STATUSES = frozenset({"completed", "failed", "cancelled", "interrupted"})


@dataclass(frozen=True, slots=True)
class CompactionResult:
    """Summaries appended by one deterministic compaction request."""

    created: tuple[ContextSummaryRecord, ...]


@dataclass(frozen=True, slots=True)
class _SourceCandidate:
    kind: str
    source_id: str
    version: int
    source_sha256: str
    created_at: str
    body_fragment: str


class ContextCompactor:
    """Generate source-attributed fake summaries without adding analysis."""

    def __init__(
        self,
        *,
        summaries: ContextSummaryRepository,
        policies: ContextPolicyCatalog,
        tasks: TaskRepository,
        evidence: EvidenceStore,
        tool_runs: ToolRunRepository,
    ) -> None:
        self._summaries = summaries
        self._policies = policies
        self._tasks = tasks
        self._evidence = evidence
        self._tool_runs = tool_runs

    def compact(self, *, task_id: str, force: bool = False) -> CompactionResult:
        """Append phase and cold summaries when their configured thresholds are met."""

        task = self._tasks.get(task_id)
        policy = self._policies.active().policy
        if not policy.auto_compact and not force:
            return CompactionResult(created=())
        created: list[ContextSummaryRecord] = []
        phase = self._maybe_phase_summary(
            task_id=task.id,
            case_id=task.case_id,
            policy=policy,
            force=force,
        )
        if phase is not None:
            created.append(phase)
        cold = self._maybe_cold_digest(
            task_id=task.id,
            case_id=task.case_id,
            policy=policy,
            force=force,
        )
        if cold is not None:
            created.append(cold)
        return CompactionResult(created=tuple(created))

    def list_summaries(
        self,
        *,
        task_id: str,
        kind: str | None = None,
        limit: int = 50,
    ) -> tuple[ContextSummaryRecord, ...]:
        """List immutable summaries for one task."""

        task = self._tasks.get(task_id)
        return self._summaries.list_for_task(
            case_id=task.case_id,
            task_id=task.id,
            kind=kind,
            limit=limit,
        )

    def _maybe_phase_summary(
        self,
        *,
        task_id: str,
        case_id: str,
        policy: ContextPolicyValues,
        force: bool,
    ) -> ContextSummaryRecord | None:
        candidates = self._phase_candidates(
            task_id=task_id,
            case_id=case_id,
            desired=policy.summary_batch_size,
        )
        if not candidates or (len(candidates) < policy.summary_batch_size and not force):
            return None
        selected = candidates[: policy.summary_batch_size]
        body, included = _phase_body(task_id, selected, policy.summary_max_chars)
        return self._summaries.create(
            ContextSummaryInput(
                case_id=case_id,
                task_id=task_id,
                kind="phase_summary",
                generator=GENERATOR_ID,
                body=body,
                sources=_sources(included),
            )
        )

    def _maybe_cold_digest(
        self,
        *,
        task_id: str,
        case_id: str,
        policy: ContextPolicyValues,
        force: bool,
    ) -> ContextSummaryRecord | None:
        candidates = self._phase_summary_candidates(task_id=task_id, case_id=case_id)
        if not candidates or (len(candidates) < policy.cold_digest_batch_size and not force):
            return None
        selected = candidates[: policy.cold_digest_batch_size]
        body, included = _cold_body(task_id, selected, policy.summary_max_chars)
        return self._summaries.create(
            ContextSummaryInput(
                case_id=case_id,
                task_id=task_id,
                kind="cold_digest",
                generator=GENERATOR_ID,
                body=body,
                sources=_sources(included),
            )
        )

    def _phase_candidates(
        self,
        *,
        task_id: str,
        case_id: str,
        desired: int,
    ) -> tuple[_SourceCandidate, ...]:
        covered_tools = self._summaries.covered_source_ids(
            case_id=case_id,
            task_id=task_id,
            source_kind="tool_run",
        )
        covered_evidence = self._summaries.covered_source_ids(
            case_id=case_id,
            task_id=task_id,
            source_kind="evidence",
        )
        candidates = _uncovered_tool_sources(
            self._tool_runs,
            case_id=case_id,
            task_id=task_id,
            covered=covered_tools,
            desired=desired,
        )
        if len(candidates) < desired:
            candidates.extend(
                _uncovered_evidence_sources(
                    self._evidence,
                    case_id=case_id,
                    covered=covered_evidence,
                    desired=desired - len(candidates),
                )
            )
        return tuple(
            sorted(
                candidates,
                key=lambda item: (item.created_at, item.kind, item.source_id),
            )
        )

    def _phase_summary_candidates(
        self,
        *,
        task_id: str,
        case_id: str,
    ) -> tuple[_SourceCandidate, ...]:
        covered = self._summaries.covered_source_ids(
            case_id=case_id,
            task_id=task_id,
            source_kind="phase_summary",
        )
        candidates = _uncovered_phase_summaries(
            self._summaries,
            case_id=case_id,
            task_id=task_id,
            covered=covered,
        )
        return tuple(sorted(candidates, key=lambda item: (item.created_at, item.source_id)))


def _sources(
    candidates: tuple[_SourceCandidate, ...] | list[_SourceCandidate],
) -> tuple[SummarySourceInput, ...]:
    return tuple(
        SummarySourceInput(
            kind=item.kind,
            id=item.source_id,
            version=item.version,
            sha256=item.source_sha256,
            ordinal=index,
        )
        for index, item in enumerate(candidates)
    )


def _uncovered_tool_sources(
    repository: ToolRunRepository,
    *,
    case_id: str,
    task_id: str,
    covered: frozenset[str],
    desired: int,
) -> list[_SourceCandidate]:
    candidates: list[_SourceCandidate] = []
    offset = 0
    while len(candidates) < desired:
        page = repository.list_for_task(
            case_id=case_id,
            task_id=task_id,
            limit=200,
            offset=offset,
        )
        candidates.extend(
            _tool_source(run)
            for run in page
            if run.id not in covered and run.status in _SUMMARY_STATUSES
        )
        offset += len(page)
        if len(page) < 200:
            break
    return candidates


def _uncovered_evidence_sources(
    store: EvidenceStore,
    *,
    case_id: str,
    covered: frozenset[str],
    desired: int,
) -> list[_SourceCandidate]:
    candidates: list[_SourceCandidate] = []
    offset = 0
    while len(candidates) < desired:
        page = store.list_references(case_id=case_id, limit=200, offset=offset)
        candidates.extend(_evidence_source(item) for item in page if item.id not in covered)
        offset += len(page)
        if len(page) < 200:
            break
    return candidates


def _uncovered_phase_summaries(
    repository: ContextSummaryRepository,
    *,
    case_id: str,
    task_id: str,
    covered: frozenset[str],
) -> list[_SourceCandidate]:
    candidates: list[_SourceCandidate] = []
    offset = 0
    while True:
        page = repository.list_for_task(
            case_id=case_id,
            task_id=task_id,
            kind="phase_summary",
            limit=200,
            offset=offset,
        )
        candidates.extend(
            _phase_summary_source(summary) for summary in page if summary.id not in covered
        )
        offset += len(page)
        if len(page) < 200:
            break
    return candidates


def _tool_source(run: ToolRunRecord) -> _SourceCandidate:
    material: JsonObject = {
        "action": run.action,
        "error": run.error,
        "finished_at": run.finished_at,
        "id": run.id,
        "result": run.result,
        "status": run.status,
        "tool": run.tool,
    }
    encoded, source_sha256 = encode_json_object(material)
    summary = (run.result or {}).get("summary")
    safe_summary = summary if isinstance(summary, str) else ""
    return _SourceCandidate(
        kind="tool_run",
        source_id=run.id,
        version=1,
        source_sha256=source_sha256,
        created_at=run.created_at,
        body_fragment=(
            f"tool_run id={run.id} tool={run.tool}.{run.action} status={run.status}\n"
            f"source={encoded}\nsummary={safe_summary}"
        ),
    )


def _evidence_source(item: EvidenceRecord) -> _SourceCandidate:
    material: JsonObject = {
        "artifact_id": item.artifact_id,
        "chunk_id": item.chunk_id,
        "confidence": item.confidence,
        "id": item.id,
        "locator": item.locator,
        "note": item.note,
    }
    encoded, source_sha256 = encode_json_object(material)
    return _SourceCandidate(
        kind="evidence",
        source_id=item.id,
        version=1,
        source_sha256=source_sha256,
        created_at=item.created_at,
        body_fragment=(
            f"evidence id={item.id} confidence={item.confidence} locator={item.locator}\n"
            f"source={encoded}"
        ),
    )


def _phase_summary_source(summary: ContextSummaryRecord) -> _SourceCandidate:
    material: JsonObject = {
        "body_sha256": summary.body_sha256,
        "generation": summary.generation,
        "id": summary.id,
        "kind": summary.kind,
    }
    encoded, source_sha256 = encode_json_object(material)
    return _SourceCandidate(
        kind="phase_summary",
        source_id=summary.id,
        version=summary.generation,
        source_sha256=source_sha256,
        created_at=summary.created_at,
        body_fragment=f"phase_summary id={summary.id} source={encoded}\n{summary.body}",
    )


def _phase_body(
    task_id: str,
    candidates: Sequence[_SourceCandidate],
    max_chars: int,
) -> tuple[str, list[_SourceCandidate]]:
    header = (
        f"# Deterministic Phase Summary\ngenerator={GENERATOR_ID}\ntask_id={task_id}\nmembers:\n"
    )
    return _bounded_body(header, candidates, max_chars)


def _cold_body(
    task_id: str,
    candidates: Sequence[_SourceCandidate],
    max_chars: int,
) -> tuple[str, list[_SourceCandidate]]:
    header = f"# Deterministic Cold Digest\ngenerator={GENERATOR_ID}\ntask_id={task_id}\nmembers:\n"
    return _bounded_body(header, candidates, max_chars)


def _bounded_body(
    header: str,
    candidates: Sequence[_SourceCandidate],
    max_chars: int,
) -> tuple[str, list[_SourceCandidate]]:
    if max_chars < len(header) + 1:
        raise InvalidRequestError(
            code="context.summary_limit_invalid",
            message="Context summary limit is too small for required metadata",
        )
    parts = [header]
    remaining = max_chars - len(header)
    included: list[_SourceCandidate] = []
    for candidate in candidates:
        entry_header = (
            f"- {candidate.kind} id={candidate.source_id} version={candidate.version} "
            f"sha256={candidate.source_sha256}\n"
        )
        if len(entry_header) > remaining:
            break
        fragment_budget = max(0, remaining - len(entry_header) - 2)
        fragment = candidate.body_fragment[:fragment_budget]
        if len(fragment) < len(candidate.body_fragment) and fragment_budget > 14:
            fragment = f"{fragment[: fragment_budget - 14]}\n[truncated]"
        entry = f"{entry_header}{fragment}\n"
        parts.append(entry)
        remaining -= len(entry)
        included.append(candidate)
    if not included:
        raise InvalidRequestError(
            code="context.summary_limit_invalid",
            message="Context summary limit cannot include a source member",
        )
    return "".join(parts), included

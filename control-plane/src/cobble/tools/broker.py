"""Single idempotent execution path for registered tools."""

import logging
from collections.abc import Mapping
from time import monotonic
from typing import cast

from pydantic import BaseModel, JsonValue, ValidationError

from cobble.components.audit_log import AuditLog
from cobble.components.task_events import TaskEventLog
from cobble.errors import (
    CobbleError,
    InvalidRequestError,
    LeaseConflictError,
    ResourceNotFoundError,
    ToolExecutionError,
)
from cobble.storage.approvals import ApprovalRecord, ApprovalRepository
from cobble.storage.artifacts import ArtifactRecord, ArtifactStore
from cobble.storage.cases import CaseRepository
from cobble.storage.evidence import EvidenceRecord, EvidenceStore
from cobble.storage.json_values import JsonObject, encode_json_object
from cobble.storage.leases import LeaseRepository
from cobble.storage.tasks import TaskRepository
from cobble.storage.tool_runs import ToolRunRecord, ToolRunRepository
from cobble.tools.catalog import ToolActionDefinition, ToolCatalog, ToolLimits
from cobble.tools.contracts import (
    RiskLevel,
    ToolArtifactReference,
    ToolCallRequest,
    ToolCallResult,
    ToolError,
    ToolExecutionOutput,
    ToolLane,
    ToolName,
    ToolRunStatus,
    ToolUsage,
)
from cobble.tools.handlers import ToolHandler
from cobble.tools.mcp_tools import McpToolArguments

_LOGGER = logging.getLogger(__name__)


class ToolBroker:
    """Validate, authorize, execute, persist, and audit tool actions."""

    def __init__(
        self,
        *,
        catalog: ToolCatalog,
        cases: CaseRepository,
        tasks: TaskRepository,
        runs: ToolRunRepository,
        approvals: ApprovalRepository,
        leases: LeaseRepository,
        artifacts: ArtifactStore,
        evidence: EvidenceStore | None,
        handlers: Mapping[tuple[ToolName, str], ToolHandler],
        events: TaskEventLog | None = None,
        audit: AuditLog | None = None,
        mcp_handler: ToolHandler | None = None,
    ) -> None:
        self._catalog = catalog
        self._limits = catalog.limits
        self._cases = cases
        self._tasks = tasks
        self._runs = runs
        self._approvals = approvals
        self._leases = leases
        self._artifacts = artifacts
        self._evidence = evidence
        self._handlers = dict(handlers)
        self._events = events
        self._audit = audit
        self._mcp_handler = mcp_handler

    def set_mcp_handler(self, handler: ToolHandler) -> None:
        """Attach the MCP execution path.

        The app builds the broker before the configuration service (which owns
        the MCP server definitions) exists, so the handler is wired immediately
        afterwards and before any route can be served.
        """

        self._mcp_handler = handler

    def execute(self, request: ToolCallRequest) -> ToolCallResult:
        """Execute one tool call or return its prior/awaiting state."""

        if request.tool is ToolName.mcp:
            return self._execute_mcp(request)
        self._cases.get(request.case_id)
        self._validate_task(request)
        definition = self._catalog.resolve(request.tool, request.action)
        arguments = self._validate_arguments(definition, request.arguments)
        normalized_request = cast(
            JsonObject,
            {
                **request.model_dump(mode="json"),
                "arguments": arguments.model_dump(mode="json"),
            },
        )
        request_json, request_sha256 = encode_json_object(normalized_request)
        del request_json
        run, created = self._runs.create(
            case_id=request.case_id,
            task_id=request.task_id,
            tool=request.tool.value,
            action=request.action,
            risk=definition.risk.value,
            status=(
                ToolRunStatus.awaiting_approval.value
                if definition.risk in {RiskLevel.r2, RiskLevel.r3}
                else ToolRunStatus.running.value
            ),
            requester=request.requester,
            role=request.role.value,
            idempotency_key=request.idempotency_key,
            request=normalized_request,
        )
        if run.request_sha256 != request_sha256:
            raise InvalidRequestError(
                code="tool.idempotency_conflict",
                message="Idempotency key was reused with different request data",
            )
        if created:
            self._audit_event(
                case_id=request.case_id,
                kind="tool_run.requested",
                actor=request.requester,
                payload={
                    "run_id": run.id,
                    "tool": request.tool.value,
                    "action": request.action,
                    "risk": definition.risk.value,
                },
            )
        terminal = self._terminal_result(run)
        if terminal is not None:
            return terminal
        if run.status == ToolRunStatus.running.value and not created:
            raise InvalidRequestError(
                code="tool.run_in_progress",
                message="Tool run is already in progress",
            )
        if run.status == ToolRunStatus.running.value:
            return self._execute_run(
                request=request,
                definition=definition,
                arguments=arguments,
                run=run,
                emit_start=True,
            )
        return self._resume_awaiting_run(
            request=request,
            definition=definition,
            arguments=arguments,
            run=run,
            created=created,
        )

    def _execute_mcp(self, request: ToolCallRequest) -> ToolCallResult:
        """Execute one MCP tool whose server schema a reviewer approved.

        Approval happens at the server schema, not per run, so there is no pending
        run to resume: an unapproved tool is refused here as a request error and
        never reaches a handler.
        """

        if self._mcp_handler is None:
            raise InvalidRequestError(
                code="mcp_tool.unavailable",
                message="This control plane has no MCP execution path configured",
            )
        self._cases.get(request.case_id)
        self._validate_task(request)
        envelope = McpToolArguments.model_validate(request.arguments)
        target = self._mcp_handler.target(envelope.definition_id)  # type: ignore[attr-defined]
        definition = ToolActionDefinition(
            tool=ToolName.mcp,
            action=request.action,
            risk=RiskLevel.r2,
            lane=ToolLane.process,
            writer=False,
            idempotent=True,
            arguments_model=McpToolArguments,
            timeout_ms=int(target.timeout_seconds * 1000),
        )
        arguments = McpToolArguments.model_validate(request.arguments)
        normalized_request = cast(
            JsonObject,
            {
                **request.model_dump(mode="json"),
                "arguments": arguments.model_dump(mode="json"),
            },
        )
        request_json, request_sha256 = encode_json_object(normalized_request)
        del request_json
        run, created = self._runs.create(
            case_id=request.case_id,
            task_id=request.task_id,
            tool=request.tool.value,
            action=request.action,
            risk=definition.risk.value,
            status=ToolRunStatus.running.value,
            requester=request.requester,
            role=request.role.value,
            idempotency_key=request.idempotency_key,
            request=normalized_request,
        )
        if run.request_sha256 != request_sha256:
            raise InvalidRequestError(
                code="tool.idempotency_conflict",
                message="Idempotency key was reused with different request data",
            )
        if created:
            self._audit_event(
                case_id=request.case_id,
                kind="tool_run.requested",
                actor=request.requester,
                payload={
                    "run_id": run.id,
                    "tool": request.tool.value,
                    "action": request.action,
                    "mcp_definition_id": target.definition_id,
                    "mcp_server_id": target.server_id,
                    "risk": definition.risk.value,
                },
            )
        terminal = self._terminal_result(run)
        if terminal is not None:
            return terminal
        if not created:
            raise InvalidRequestError(
                code="tool.run_in_progress",
                message="Tool run is already in progress",
            )
        return self._execute_run(
            request=request,
            definition=definition,
            arguments=arguments,
            run=run,
            emit_start=True,
        )

    def _resume_awaiting_run(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run: ToolRunRecord,
        created: bool,
    ) -> ToolCallResult:
        latest = self._approvals.latest_for_run(run.id)
        if latest is not None and latest.status == "rejected":
            return self._fail_without_execution(
                request=request,
                run=run,
                code="approval.rejected",
                message="Tool action was rejected by a local reviewer",
            )
        approved = self._approvals.find_approved_for_run(run.id)
        if approved is None:
            pending = self._approvals.find_pending_for_run(run.id)
            if pending is None and latest is not None and latest.consumed_at is not None:
                raise InvalidRequestError(
                    code="approval.consumed",
                    message="Approval was consumed but the tool run did not start",
                )
            if pending is None:
                pending = self._create_approval(request=request, run=run, arguments=arguments)
            if created:
                self._audit_event(
                    case_id=request.case_id,
                    kind="approval.required",
                    actor=request.requester,
                    payload={
                        "run_id": run.id,
                        "approval_id": pending.id,
                        "tool": request.tool.value,
                        "action": request.action,
                        "risk": definition.risk.value,
                    },
                )
                self._emit(
                    request.task_id,
                    "approval.required",
                    {
                        "run_id": run.id,
                        "approval_id": pending.id,
                        "tool": request.tool.value,
                        "action": request.action,
                        "risk": definition.risk.value,
                    },
                )
            return self._approval_result(request, run, pending)
        run = self._runs.start_with_approval(run_id=run.id, approval_id=approved.id)
        return self._execute_run(
            request=request,
            definition=definition,
            arguments=arguments,
            run=run,
            emit_start=True,
        )

    def _execute_run(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run: ToolRunRecord,
        emit_start: bool,
    ) -> ToolCallResult:
        started = monotonic()
        lease_acquired = False
        lease_retained = False
        try:
            if definition.writer:
                timeout_ms = request.timeout_ms or definition.timeout_ms
                self._leases.acquire(
                    lane_key=definition.lane.value,
                    owner_run_id=run.id,
                    case_id=request.case_id,
                    ttl_ms=timeout_ms + 5000,
                )
                lease_acquired = True
            run = self._runs.mark_running(run.id)
            if emit_start:
                self._audit_event(
                    case_id=request.case_id,
                    kind="tool_run.started",
                    actor=request.requester,
                    payload={
                        "run_id": run.id,
                        "tool": request.tool.value,
                        "action": request.action,
                    },
                )
                self._emit(
                    request.task_id,
                    "tool_run.started",
                    {
                        "run_id": run.id,
                        "tool": request.tool.value,
                        "action": request.action,
                        "risk": definition.risk.value,
                    },
                )
            handler = self._handlers.get((request.tool, request.action))
            if handler is None and request.tool is ToolName.mcp:
                handler = self._mcp_handler
            if handler is None:
                return self._finish_failed(
                    request=request,
                    run=run,
                    started=started,
                    code="tool.handler_unavailable",
                    message="Tool action is registered but has no local handler",
                )
            output = handler.execute(
                request=request,
                definition=definition,
                arguments=arguments,
                run_id=run.id,
            )
            result = self._finish_completed(
                request=request,
                run=run,
                started=started,
                output=output,
            )
            lease_retained = lease_acquired and output.retain_writer_lease
            return result
        except LeaseConflictError as exc:
            return self._finish_failed(
                request=request,
                run=run,
                started=started,
                code=exc.code,
                message=exc.message,
                retryable=exc.retryable,
            )
        except CobbleError as exc:
            return self._finish_failed(
                request=request,
                run=run,
                started=started,
                code=exc.code,
                message=exc.message,
                hint=exc.hint,
                retryable=exc.retryable,
                raw_output=(exc.raw_output if isinstance(exc, ToolExecutionError) else None),
                raw_mime_type=(
                    exc.raw_mime_type if isinstance(exc, ToolExecutionError) else "application/json"
                ),
            )
        except Exception:
            _LOGGER.exception("Unhandled tool handler failure run_id=%s", run.id)
            return self._finish_failed(
                request=request,
                run=run,
                started=started,
                code="tool.handler_failed",
                message="Tool handler failed",
            )
        finally:
            if lease_acquired and not lease_retained:
                self._leases.release(lane_key=definition.lane.value, owner_run_id=run.id)

    def _finish_completed(
        self,
        *,
        request: ToolCallRequest,
        run: ToolRunRecord,
        started: float,
        output: ToolExecutionOutput,
    ) -> ToolCallResult:
        artifact = self._store_output_artifact(request, run, output)
        evidence = self._materialize_evidence(request=request, artifact=artifact, output=output)
        facts = dict(output.facts)
        if evidence:
            facts["evidence_id"] = evidence[0].id
            facts["evidence_ids"] = cast(
                list[JsonValue],
                [reference.id for reference in evidence],
            )
        summary, summary_truncated = _truncate_text(output.summary, self._limits.summary_chars)
        preview, preview_truncated = _bounded_preview(output.preview, self._limits)
        elapsed_ms = int((monotonic() - started) * 1000)
        result = ToolCallResult(
            ok=True,
            run_id=run.id,
            status=ToolRunStatus.completed,
            tool=request.tool,
            action=request.action,
            summary=summary,
            facts=facts,
            artifacts=[_artifact_reference(artifact, output.raw_mime_type)],
            preview=preview,
            truncated=summary_truncated or preview_truncated,
            original_size=len(output.raw_output),
            warnings=list(output.warnings),
            next=list(output.next),
            usage=ToolUsage(wall_ms=elapsed_ms),
        )
        self._runs.finish(
            run_id=run.id,
            status=ToolRunStatus.completed.value,
            result=cast(JsonObject, result.model_dump(mode="json")),
            error=None,
            elapsed_ms=elapsed_ms,
        )
        self._audit_event(
            case_id=request.case_id,
            kind="tool_run.completed",
            actor=request.requester,
            payload={
                "run_id": run.id,
                "tool": request.tool.value,
                "action": request.action,
                "elapsed_ms": elapsed_ms,
            },
        )
        self._emit(
            request.task_id,
            "tool_run.finished",
            {
                "run_id": run.id,
                "tool": request.tool.value,
                "action": request.action,
                "status": ToolRunStatus.completed.value,
                "elapsed_ms": elapsed_ms,
            },
        )
        return result

    def _materialize_evidence(
        self,
        *,
        request: ToolCallRequest,
        artifact: ArtifactRecord,
        output: ToolExecutionOutput,
    ) -> tuple[EvidenceRecord, ...]:
        if not output.evidence:
            return ()
        if self._evidence is None:
            raise InvalidRequestError(
                code="tool.evidence_store_unavailable",
                message="Tool output requires evidence storage but none is configured",
            )
        references: list[EvidenceRecord] = []
        for draft in output.evidence:
            references.extend(
                self._evidence.add_document(
                    case_id=request.case_id,
                    artifact_id=artifact.id,
                    locator=draft.locator,
                    content=draft.content,
                    note=draft.note,
                    confidence=draft.confidence,
                )
            )
        self._audit_event(
            case_id=request.case_id,
            kind="evidence.created",
            actor=request.requester,
            payload={
                "artifact_id": artifact.id,
                "evidence_ids": cast(
                    list[JsonValue],
                    [reference.id for reference in references],
                ),
            },
        )
        return tuple(references)

    def _finish_failed(
        self,
        *,
        request: ToolCallRequest,
        run: ToolRunRecord,
        started: float,
        code: str,
        message: str,
        hint: str | None = None,
        retryable: bool = False,
        raw_output: bytes | None = None,
        raw_mime_type: str = "application/json",
    ) -> ToolCallResult:
        elapsed_ms = int((monotonic() - started) * 1000)
        error = ToolError(
            code=code,
            category="tool",
            message=message,
            hint=hint,
            retryable=retryable,
        )
        raw_error: JsonObject = cast(JsonObject, error.model_dump(mode="json"))
        artifact_content = (
            raw_output
            if raw_output is not None
            else encode_json_object(raw_error)[0].encode("utf-8")
        )
        artifact = self._store_raw_artifact(
            request=request,
            run=run,
            raw_output=artifact_content,
            mime_type=raw_mime_type if raw_output is not None else "application/json",
        )
        result = ToolCallResult(
            ok=False,
            run_id=run.id,
            status=ToolRunStatus.failed,
            tool=request.tool,
            action=request.action,
            summary=message,
            artifacts=[
                _artifact_reference(
                    artifact,
                    raw_mime_type if raw_output is not None else "application/json",
                )
            ],
            error=error,
            usage=ToolUsage(wall_ms=elapsed_ms),
        )
        self._runs.finish(
            run_id=run.id,
            status=ToolRunStatus.failed.value,
            result=cast(JsonObject, result.model_dump(mode="json")),
            error=raw_error,
            elapsed_ms=elapsed_ms,
        )
        self._audit_event(
            case_id=request.case_id,
            kind="tool_run.failed",
            actor=request.requester,
            payload={
                "run_id": run.id,
                "tool": request.tool.value,
                "action": request.action,
                "error_code": code,
                "elapsed_ms": elapsed_ms,
            },
        )
        self._emit(
            request.task_id,
            "tool_run.finished",
            {
                "run_id": run.id,
                "tool": request.tool.value,
                "action": request.action,
                "status": ToolRunStatus.failed.value,
                "error_code": code,
                "elapsed_ms": elapsed_ms,
            },
        )
        return result

    def _fail_without_execution(
        self,
        *,
        request: ToolCallRequest,
        run: ToolRunRecord,
        code: str,
        message: str,
    ) -> ToolCallResult:
        error = ToolError(code=code, category="approval", message=message)
        result = ToolCallResult(
            ok=False,
            run_id=run.id,
            status=ToolRunStatus.failed,
            tool=request.tool,
            action=request.action,
            summary=message,
            error=error,
            usage=ToolUsage(wall_ms=0),
        )
        self._runs.finish(
            run_id=run.id,
            status=ToolRunStatus.failed.value,
            result=cast(JsonObject, result.model_dump(mode="json")),
            error=cast(JsonObject, error.model_dump(mode="json")),
            elapsed_ms=0,
        )
        self._audit_event(
            case_id=request.case_id,
            kind="tool_run.failed",
            actor=request.requester,
            payload={
                "run_id": run.id,
                "tool": request.tool.value,
                "action": request.action,
                "error_code": code,
                "elapsed_ms": 0,
            },
        )
        return result

    def _create_approval(
        self,
        *,
        request: ToolCallRequest,
        run: ToolRunRecord,
        arguments: BaseModel,
    ) -> ApprovalRecord:
        normalized = cast(JsonObject, arguments.model_dump(mode="json"))
        encoded_arguments, arguments_sha256 = encode_json_object(normalized)
        return self._approvals.create_pending(
            run_id=run.id,
            case_id=request.case_id,
            tool=request.tool.value,
            action=request.action,
            risk=run.risk,
            requester=request.requester,
            role=request.role.value,
            arguments_summary=encoded_arguments[:1000],
            arguments_sha256=arguments_sha256,
        )

    def _approval_result(
        self,
        request: ToolCallRequest,
        run: ToolRunRecord,
        approval: ApprovalRecord,
    ) -> ToolCallResult:
        return ToolCallResult(
            ok=False,
            run_id=run.id,
            status=ToolRunStatus.awaiting_approval,
            tool=request.tool,
            action=request.action,
            summary="Tool action is awaiting local approval",
            approval_id=approval.id,
            usage=ToolUsage(wall_ms=0),
        )

    def _store_output_artifact(
        self,
        request: ToolCallRequest,
        run: ToolRunRecord,
        output: ToolExecutionOutput,
    ) -> ArtifactRecord:
        return self._store_raw_artifact(
            request=request,
            run=run,
            raw_output=output.raw_output,
            mime_type=output.raw_mime_type,
        )

    def _store_raw_artifact(
        self,
        *,
        request: ToolCallRequest,
        run: ToolRunRecord,
        raw_output: bytes,
        mime_type: str,
    ) -> ArtifactRecord:
        artifact = self._artifacts.put_bytes(
            case_id=request.case_id,
            content=raw_output,
            mime_type=mime_type,
            source_kind=f"tool.{request.tool.value}",
        )
        self._runs.link_artifact(run_id=run.id, artifact_id=artifact.id, ordinal=0)
        self._audit_event(
            case_id=request.case_id,
            kind="artifact.created",
            actor=request.requester,
            payload={
                "run_id": run.id,
                "artifact_id": artifact.id,
                "sha256": artifact.sha256,
                "size_bytes": artifact.size_bytes,
                "mime_type": artifact.mime_type,
            },
        )
        return artifact

    def _terminal_result(self, run: ToolRunRecord) -> ToolCallResult | None:
        if run.status not in {
            ToolRunStatus.completed.value,
            ToolRunStatus.failed.value,
            ToolRunStatus.cancelled.value,
            ToolRunStatus.interrupted.value,
        }:
            return None
        if run.result is not None:
            return ToolCallResult.model_validate(run.result)
        if run.error is not None:
            error = ToolError.model_validate(run.error)
            return ToolCallResult(
                ok=False,
                run_id=run.id,
                status=ToolRunStatus(run.status),
                tool=ToolName(run.tool),
                action=run.action,
                summary=error.message,
                error=error,
                usage=ToolUsage(wall_ms=run.elapsed_ms or 0),
            )
        raise ResourceNotFoundError(
            code="tool.result_missing",
            message="Completed tool run has no stored result",
        )

    def _validate_task(self, request: ToolCallRequest) -> None:
        if request.task_id is None:
            return
        task = self._tasks.get(request.task_id)
        if task.case_id != request.case_id:
            raise InvalidRequestError(
                code="tool.task_case_mismatch",
                message="Task does not belong to the requested case",
            )

    def _validate_arguments(
        self,
        definition: ToolActionDefinition,
        arguments: JsonObject,
    ) -> BaseModel:
        try:
            return definition.arguments_model.model_validate(arguments)
        except ValidationError as exc:
            raise InvalidRequestError(
                code="tool.arguments_invalid",
                message="Tool arguments failed schema validation",
            ) from exc

    def _emit(
        self,
        task_id: str | None,
        kind: str,
        payload: JsonObject,
    ) -> None:
        if task_id is None or self._events is None:
            return
        self._events.append(
            task_id=task_id,
            kind=kind,
            actor="tool_broker",
            payload=payload,
        )

    def _audit_event(
        self,
        *,
        case_id: str,
        kind: str,
        actor: str,
        payload: JsonObject,
    ) -> None:
        if self._audit is None:
            return
        self._audit.append(
            case_id=case_id,
            kind=kind,
            actor=actor,
            payload=payload,
        )


def _truncate_text(value: str, limit: int) -> tuple[str, bool]:
    normalized = value.strip()
    return normalized[:limit], len(normalized) > limit


def _bounded_preview(
    lines: tuple[str, ...],
    limits: ToolLimits,
) -> tuple[list[str], bool]:
    selected: list[str] = []
    used_bytes = 0
    truncated = len(lines) > limits.preview_lines
    for line in lines[: limits.preview_lines]:
        encoded = line.encode("utf-8")
        if used_bytes + len(encoded) > limits.preview_bytes:
            truncated = True
            break
        selected.append(line)
        used_bytes += len(encoded)
    return selected, truncated


def _artifact_reference(
    artifact: ArtifactRecord,
    artifact_type: str,
) -> ToolArtifactReference:
    return ToolArtifactReference(
        id=artifact.id,
        type=artifact_type,
        sha256=artifact.sha256,
        relative_path=artifact.relative_path,
    )

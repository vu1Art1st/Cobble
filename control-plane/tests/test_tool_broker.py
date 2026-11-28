from dataclasses import dataclass
from pathlib import Path

import pytest
from pydantic import BaseModel, JsonValue

from cobble.components.task_events import TaskEventLog
from cobble.errors import (
    ConfigurationError,
    InvalidRequestError,
    LeaseConflictError,
    ResourceNotFoundError,
    ToolExecutionError,
)
from cobble.settings import SettingsStore
from cobble.storage.approvals import ApprovalRepository
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.events import TaskEventRepository
from cobble.storage.evidence import EvidenceStore
from cobble.storage.json_values import JsonObject, encode_json_object
from cobble.storage.leases import LeaseRepository
from cobble.storage.migrations import MigrationRunner
from cobble.storage.tasks import TaskRepository
from cobble.storage.tool_runs import ToolRunRepository
from cobble.tools.broker import ToolBroker
from cobble.tools.catalog import ToolActionDefinition, ToolCatalog
from cobble.tools.contracts import (
    ToolCallRequest,
    ToolEvidenceDraft,
    ToolExecutionOutput,
    ToolName,
    ToolRole,
)
from cobble.tools.handlers import ToolHandler, default_handlers

_MIGRATIONS_PATH = Path(__file__).resolve().parents[1] / "migrations"


@dataclass(slots=True)
class ToolContext:
    database: SqliteDatabase
    cases: CaseRepository
    tasks: TaskRepository
    artifacts: ArtifactStore
    runs: ToolRunRepository
    approvals: ApprovalRepository
    leases: LeaseRepository
    evidence: EvidenceStore
    broker: ToolBroker


class CountingHandler:
    def __init__(self) -> None:
        self.calls = 0

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del arguments, run_id
        self.calls += 1
        payload: JsonObject = {
            "tool": request.tool.value,
            "action": definition.action,
            "call": self.calls,
        }
        return ToolExecutionOutput(
            summary=f"Executed {definition.action}",
            facts={"call": self.calls},
            raw_output=encode_json_object(payload)[0].encode("utf-8"),
            raw_mime_type="application/json",
            preview=(f"call={self.calls}",),
        )


class VerboseHandler:
    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del request, definition, arguments, run_id
        return ToolExecutionOutput(
            summary="s" * 2000,
            facts={"verbose": True},
            raw_output=b"x" * 5000,
            raw_mime_type="application/octet-stream",
            preview=tuple(f"line-{index}" for index in range(25)),
        )


class RetainingHandler(CountingHandler):
    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        output = super().execute(
            request=request,
            definition=definition,
            arguments=arguments,
            run_id=run_id,
        )
        return ToolExecutionOutput(
            summary=output.summary,
            facts=output.facts,
            raw_output=output.raw_output,
            raw_mime_type=output.raw_mime_type,
            preview=output.preview,
            retain_writer_lease=True,
        )


class RawFailureHandler:
    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del request, definition, arguments, run_id
        raise ToolExecutionError(
            code="device.install_failed",
            message="ADB install command failed",
            raw_output=b"Failure [INSTALL_PARSE_FAILED_NOT_APK]\n",
        )


class EvidenceOutputHandler:
    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del request, definition, arguments, run_id
        return ToolExecutionOutput(
            summary="Created evidence",
            facts={"class_name": "com.example.Target"},
            raw_output=b'{"source":"public class Target {}"}',
            raw_mime_type="application/json",
            preview=("public class Target {}",),
            evidence=(
                ToolEvidenceDraft(
                    content="package com.example;\npublic class Target {}",
                    locator="jadx:class:com.example.Target",
                    note="JADX observed class source",
                ),
            ),
        )


def _build_context(
    settings_store: SettingsStore,
    handlers: dict[tuple[ToolName, str], ToolHandler] | None = None,
) -> ToolContext:
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    MigrationRunner(database, _MIGRATIONS_PATH).apply_pending()
    cases = CaseRepository(database)
    tasks = TaskRepository(database)
    artifacts = ArtifactStore(database, storage)
    evidence = EvidenceStore(database, artifacts, storage)
    runs = ToolRunRepository(database)
    approvals = ApprovalRepository(database)
    leases = LeaseRepository(database)
    event_log = TaskEventLog(TaskEventRepository(database))
    broker = ToolBroker(
        catalog=ToolCatalog.load(settings_store.get_tools()),
        cases=cases,
        tasks=tasks,
        runs=runs,
        approvals=approvals,
        leases=leases,
        artifacts=artifacts,
        evidence=evidence,
        handlers=handlers or default_handlers(cases=cases, evidence=evidence),
        events=event_log,
    )
    return ToolContext(
        database=database,
        cases=cases,
        tasks=tasks,
        artifacts=artifacts,
        runs=runs,
        approvals=approvals,
        leases=leases,
        evidence=evidence,
        broker=broker,
    )


def _request(
    *,
    case_id: str,
    tool: ToolName,
    action: str,
    arguments: dict[str, JsonValue],
    idempotency_key: str,
    task_id: str | None = None,
) -> ToolCallRequest:
    return ToolCallRequest(
        case_id=case_id,
        task_id=task_id,
        tool=tool,
        action=action,
        arguments=arguments,
        requester="test",
        role=ToolRole.operator,
        idempotency_key=idempotency_key,
    )


def test_catalog_lock_mismatch_fails_closed(settings_store: SettingsStore) -> None:
    tools_settings = settings_store.get_tools()
    catalog_path = tools_settings.catalog_path
    catalog_path.write_text(
        f"{catalog_path.read_text(encoding='utf-8')}\n# changed\n",
        encoding="utf-8",
    )

    with pytest.raises(ConfigurationError):
        ToolCatalog.load(tools_settings)


def test_catalog_rejects_unknown_action(settings_store: SettingsStore) -> None:
    catalog = ToolCatalog.load(settings_store.get_tools())

    with pytest.raises(InvalidRequestError) as raised:
        catalog.resolve(ToolName.case, "install")

    assert raised.value.code == "tool.action_unregistered"


def test_broker_rejects_unexpected_arguments(settings_store: SettingsStore) -> None:
    context = _build_context(settings_store)
    case = context.cases.create(name="Arguments", scope="CTF sample")
    request = _request(
        case_id=case.id,
        tool=ToolName.case,
        action="status",
        arguments={"unexpected": True},
        idempotency_key="args-invalid",
    )

    with pytest.raises(InvalidRequestError) as raised:
        context.broker.execute(request)

    assert raised.value.code == "tool.arguments_invalid"


def test_broker_success_is_idempotent_and_writes_artifact(
    settings_store: SettingsStore,
) -> None:
    handler = CountingHandler()
    context = _build_context(
        settings_store,
        handlers={(ToolName.case, "status"): handler},
    )
    case = context.cases.create(name="Idempotent", scope="CTF sample")
    task = context.tasks.create(case_id=case.id, goal="Test idempotency")
    request = _request(
        case_id=case.id,
        task_id=task.id,
        tool=ToolName.case,
        action="status",
        arguments={},
        idempotency_key="case-status-1",
    )

    first = context.broker.execute(request)
    second = context.broker.execute(request)

    assert first.ok is True
    assert first.status == "completed"
    assert second == first
    assert handler.calls == 1
    run = context.runs.get(first.run_id)
    assert run.status == "completed"
    artifact = context.artifacts.get(case.id, first.artifacts[0].id)
    expected_raw = b'{"action":"status","call":1,"tool":"case"}'
    assert context.artifacts.read_bytes(case.id, artifact.id) == expected_raw
    with context.database.connect() as connection:
        rows = connection.execute(
            "SELECT kind FROM session_events WHERE task_id = ? ORDER BY seq",
            (task.id,),
        ).fetchall()
    event_kinds = [str(row["kind"]) for row in rows]
    assert event_kinds == ["tool_run.started", "tool_run.finished"]


def test_broker_bounds_summary_and_preview_but_preserves_raw_artifact(
    settings_store: SettingsStore,
) -> None:
    context = _build_context(
        settings_store,
        handlers={(ToolName.case, "status"): VerboseHandler()},
    )
    case = context.cases.create(name="Verbose", scope="CTF sample")
    result = context.broker.execute(
        _request(
            case_id=case.id,
            tool=ToolName.case,
            action="status",
            arguments={},
            idempotency_key="verbose-output",
        )
    )

    assert len(result.summary) == 1500
    assert len(result.preview) == 20
    assert result.truncated is True
    assert result.original_size == 5000
    assert len(context.artifacts.read_bytes(case.id, result.artifacts[0].id)) == 5000


def test_broker_idempotency_key_rejects_changed_request(
    settings_store: SettingsStore,
) -> None:
    context = _build_context(settings_store)
    case = context.cases.create(name="Conflict", scope="CTF sample")
    first = _request(
        case_id=case.id,
        tool=ToolName.case,
        action="status",
        arguments={},
        idempotency_key="shared-key",
    )
    context.broker.execute(first)
    changed = first.model_copy(update={"requester": "different-requester"})

    with pytest.raises(InvalidRequestError) as raised:
        context.broker.execute(changed)

    assert raised.value.code == "tool.idempotency_conflict"


def test_r2_action_requires_single_use_approval(
    settings_store: SettingsStore,
) -> None:
    handler = CountingHandler()
    context = _build_context(
        settings_store,
        handlers={(ToolName.frida, "start"): handler},
    )
    case = context.cases.create(name="Approval", scope="CTF sample")
    task = context.tasks.create(case_id=case.id, goal="Start Frida")
    request = _request(
        case_id=case.id,
        task_id=task.id,
        tool=ToolName.frida,
        action="start",
        arguments={
            "package_name": "com.example.target",
            "serial": "127.0.0.1:16384",
            "spawn": True,
        },
        idempotency_key="frida-start-1",
    )

    pending = context.broker.execute(request)
    repeated_pending = context.broker.execute(request)

    assert pending.status == "awaiting_approval"
    assert repeated_pending.approval_id == pending.approval_id
    assert handler.calls == 0
    approval_id = pending.approval_id
    assert approval_id is not None

    reviewed = context.approvals.get(approval_id)
    approved = context.approvals.decide(
        approval_id=approval_id,
        decision="approved",
        actor="local-operator",
        reason="Expected local CTF validation",
        arguments_sha256=reviewed.arguments_sha256,
    )
    completed = context.broker.execute(request)
    replayed = context.broker.execute(request)

    assert approved.status == "approved"
    assert completed.ok is True
    assert completed.status == "completed"
    assert replayed == completed
    assert handler.calls == 1
    consumed = context.approvals.get(approval_id)
    assert consumed.consumed_at is not None
    with pytest.raises(ResourceNotFoundError):
        context.leases.get("device")


def test_registered_action_without_handler_fails_with_error_artifact(
    settings_store: SettingsStore,
) -> None:
    context = _build_context(settings_store, handlers={})
    case = context.cases.create(name="Unavailable", scope="CTF sample")
    request = _request(
        case_id=case.id,
        tool=ToolName.reverse,
        action="jadx_class",
        arguments={
            "artifact_id": "art_0123456789abcdef0123456789abcdef",
            "class_name": "com.example.MainActivity",
        },
        idempotency_key="missing-handler",
    )

    result = context.broker.execute(request)

    assert result.ok is False
    assert result.status == "failed"
    assert result.error is not None
    assert result.error.code == "tool.handler_unavailable"
    assert len(result.artifacts) == 1
    assert context.artifacts.read_bytes(case.id, result.artifacts[0].id).startswith(b"{")


def test_failed_handler_preserves_raw_process_output_artifact(
    settings_store: SettingsStore,
) -> None:
    context = _build_context(
        settings_store,
        handlers={(ToolName.case, "status"): RawFailureHandler()},
    )
    case = context.cases.create(name="Raw failure", scope="CTF sample")
    request = _request(
        case_id=case.id,
        tool=ToolName.case,
        action="status",
        arguments={},
        idempotency_key="raw-failure",
    )

    result = context.broker.execute(request)

    assert result.ok is False
    assert result.artifacts[0].type == "text/plain"
    assert (
        context.artifacts.read_bytes(case.id, result.artifacts[0].id)
        == b"Failure [INSTALL_PARSE_FAILED_NOT_APK]\n"
    )


def test_completed_handler_materializes_searchable_evidence(
    settings_store: SettingsStore,
) -> None:
    context = _build_context(
        settings_store,
        handlers={(ToolName.case, "status"): EvidenceOutputHandler()},
    )
    case = context.cases.create(name="Evidence output", scope="CTF sample")
    request = _request(
        case_id=case.id,
        tool=ToolName.case,
        action="status",
        arguments={},
        idempotency_key="evidence-output",
    )

    result = context.broker.execute(request)

    evidence_id = result.facts["evidence_id"]
    assert isinstance(evidence_id, str)
    record = context.evidence.get_reference(case_id=case.id, evidence_id=evidence_id)
    assert record.confidence == "observed"
    assert record.chunk_id is not None
    search = context.evidence.search(case_id=case.id, query="Target")
    assert [item.evidence_id for item in search] == [evidence_id]
    assert search[0].chunk.artifact_id == result.artifacts[0].id


def test_completed_handler_can_retain_writer_lease(
    settings_store: SettingsStore,
) -> None:
    context = _build_context(
        settings_store,
        handlers={(ToolName.frida, "attach"): RetainingHandler()},
    )
    case = context.cases.create(name="Retained lease", scope="CTF sample")
    request = _request(
        case_id=case.id,
        tool=ToolName.frida,
        action="attach",
        arguments={
            "package_name": "com.example.target",
            "serial": "127.0.0.1:16384",
        },
        idempotency_key="retained-lease",
    )

    pending = context.broker.execute(request)
    assert pending.approval_id is not None
    context.approvals.decide(
        approval_id=pending.approval_id,
        decision="approved",
        actor="local-operator",
        reason="Test retained session lease",
        arguments_sha256=context.approvals.get(pending.approval_id).arguments_sha256,
    )
    completed = context.broker.execute(request)

    assert completed.ok is True
    lease = context.leases.get("device")
    assert lease.owner_run_id == completed.run_id


def test_lease_conflict_and_release(settings_store: SettingsStore) -> None:
    context = _build_context(settings_store)
    case = context.cases.create(name="Lease", scope="CTF sample")

    first = context.leases.acquire(
        lane_key="device",
        owner_run_id="tr_first",
        case_id=case.id,
        ttl_ms=5000,
    )
    with pytest.raises(LeaseConflictError):
        context.leases.acquire(
            lane_key="device",
            owner_run_id="tr_second",
            case_id=case.id,
            ttl_ms=5000,
        )
    context.leases.release(lane_key="device", owner_run_id=first.owner_run_id)
    second = context.leases.acquire(
        lane_key="device",
        owner_run_id="tr_second",
        case_id=case.id,
        ttl_ms=5000,
    )

    assert second.owner_run_id == "tr_second"

    assert context.leases.release_all() == 1
    with pytest.raises(ResourceNotFoundError):
        context.leases.get("device")

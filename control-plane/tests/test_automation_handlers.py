from dataclasses import dataclass
from pathlib import Path

import pytest

from cobble.errors import InvalidRequestError, ToolExecutionError
from cobble.settings import AutomationSettings, ShellSettings, SubagentSettings, WebSettings
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.migrations import MigrationRunner
from cobble.storage.tasks import TaskRepository
from cobble.tools.automation_handlers import (
    ShellRunHandler,
    SubagentCancelHandler,
    SubagentSpawnHandler,
    SubagentStatusHandler,
    WebFetchHandler,
)
from cobble.tools.catalog import RiskLevel, ToolActionDefinition, ToolCatalog, ToolLane
from cobble.tools.contracts import ToolCallRequest, ToolName, ToolRole
from cobble.tools.external_process import ExternalProcessRequest, ExternalProcessResult
from cobble.tools.schemas import (
    ShellRunArguments,
    SubagentCancelArguments,
    SubagentSpawnArguments,
    SubagentStatusArguments,
    WebFetchArguments,
)
from cobble.tools.web_client import SafeWebClient, WebResponse


@dataclass
class FakeRunner:
    request: ExternalProcessRequest | None = None

    def run(self, request: ExternalProcessRequest) -> ExternalProcessResult:
        self.request = request
        return ExternalProcessResult(
            exit_code=0,
            stdout=b"hello\n",
            stderr=b"",
            original_stdout_bytes=6,
            original_stderr_bytes=0,
            output_truncated=False,
            timed_out=False,
            cancelled=False,
            elapsed_ms=3,
        )


@dataclass
class FakeWebClient:
    response: WebResponse

    def fetch(self, **kwargs) -> WebResponse:  # type: ignore[no-untyped-def]
        del kwargs
        return self.response


def _definition(action: str) -> ToolActionDefinition:
    return ToolActionDefinition(
        tool=ToolName.shell,
        action=action,
        risk=RiskLevel.r3,
        lane=ToolLane.process,
        writer=True,
        idempotent=True,
        arguments_model=ShellRunArguments,
        timeout_ms=30_000,
    )


def _request(case_id: str, tool: ToolName, action: str) -> ToolCallRequest:
    return ToolCallRequest(
        case_id=case_id,
        tool=tool,
        action=action,
        arguments={},
        requester="test",
        role=ToolRole.operator,
        idempotency_key=f"test-{action}",
    )


def _repos(settings_store) -> tuple[CaseRepository, TaskRepository, ArtifactStore, Path]:
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    MigrationRunner(database, storage.migrations_path).apply_pending()
    artifacts = ArtifactStore(database, storage)
    return CaseRepository(database), TaskRepository(database), artifacts, storage.data_root


def test_shell_handler_runs_non_interactive_command(work_tmp_path):
    runner = FakeRunner()
    executable = work_tmp_path / "bash"
    executable.write_text("#!/bin/sh\n")
    automation = AutomationSettings(shell=ShellSettings(executable=executable))
    handler = ShellRunHandler(settings=automation, runner=runner, data_root=work_tmp_path)
    output = handler.execute(
        request=_request("case_" + "a" * 32, ToolName.shell, "run"),
        definition=_definition("run"),
        arguments=ShellRunArguments(command="printf hello"),
        run_id="tr_test",
    )
    assert runner.request is not None
    assert runner.request.arguments == ["-lc", "printf hello"]
    assert output.facts["exit_code"] == 0
    assert output.evidence[0].content == "hello"


def test_web_handler_bounds_response_and_creates_evidence():
    handler = WebFetchHandler(
        client=FakeWebClient(
            WebResponse(
                status=200,
                url="http://127.0.0.1/",
                content_type="text/html",
                body=b"<html>flag{test}</html>",
                truncated=False,
            )
        )
    )
    output = handler.execute(
        request=_request("case_" + "a" * 32, ToolName.web, "fetch"),
        definition=ToolActionDefinition(
            tool=ToolName.web,
            action="fetch",
            risk=RiskLevel.r2,
            lane=ToolLane.network,
            writer=False,
            idempotent=True,
            arguments_model=WebFetchArguments,
            timeout_ms=30_000,
        ),
        arguments=WebFetchArguments(url="http://127.0.0.1/"),
        run_id="tr_test",
    )
    assert output.facts["status"] == 200
    assert output.facts["bytes"] == len(b"<html>flag{test}</html>")
    assert "flag{test}" in output.evidence[0].content


def test_safe_web_rejects_public_destination():
    client = SafeWebClient(WebSettings(allow_private=True, allow_public=False))
    with pytest.raises(InvalidRequestError) as raised:
        client.fetch(
            method="GET",
            url="http://8.8.8.8/",
            headers={},
            body=None,
            timeout_ms=1000,
        )
    assert raised.value.code == "web.destination_denied"


def test_subagent_spawn_status_cancel_and_limits(settings_store):
    cases, tasks, _, _ = _repos(settings_store)
    case = cases.create(name="Subagent", scope="CTF")
    settings = AutomationSettings(subagent=SubagentSettings(max_concurrent=1))
    spawn = SubagentSpawnHandler(tasks=tasks, settings=settings)
    first = spawn.execute(
        request=_request(case.id, ToolName.subagent, "spawn"),
        definition=ToolActionDefinition(
            tool=ToolName.subagent,
            action="spawn",
            risk=RiskLevel.r2,
            lane=ToolLane.static,
            writer=False,
            idempotent=True,
            arguments_model=SubagentSpawnArguments,
            timeout_ms=15_000,
        ),
        arguments=SubagentSpawnArguments(goal="Analyze strings"),
        run_id="tr_test",
    )
    task_id = str(first.facts["child_task_id"])
    status = SubagentStatusHandler(tasks).execute(
        request=_request(case.id, ToolName.subagent, "status"),
        definition=_definition("status"),
        arguments=SubagentStatusArguments(task_id=task_id),
        run_id="tr_test",
    )
    assert status.facts["status"] == "created"
    with pytest.raises(ToolExecutionError) as raised:
        spawn.execute(
            request=_request(case.id, ToolName.subagent, "spawn"),
            definition=_definition("spawn"),
            arguments=SubagentSpawnArguments(goal="Second child"),
            run_id="tr_test",
        )
    assert raised.value.code == "subagent.concurrency_limit"
    cancelled = SubagentCancelHandler(tasks).execute(
        request=_request(case.id, ToolName.subagent, "cancel"),
        definition=_definition("cancel"),
        arguments=SubagentCancelArguments(task_id=task_id),
        run_id="tr_test",
    )
    assert cancelled.facts["status"] == "cancelled"


def test_subagent_cannot_read_another_case(settings_store):
    cases, tasks, _, _ = _repos(settings_store)
    first = cases.create(name="First", scope="CTF")
    second = cases.create(name="Second", scope="CTF")
    created = tasks.create(case_id=first.id, goal="Private work")
    with pytest.raises(InvalidRequestError) as raised:
        SubagentStatusHandler(tasks).execute(
            request=_request(second.id, ToolName.subagent, "status"),
            definition=_definition("status"),
            arguments=SubagentStatusArguments(task_id=created.id),
            run_id="tr_test",
        )
    assert raised.value.code == "subagent.case_mismatch"


def test_native_capabilities_use_broker_risk_boundaries(settings_store):
    catalog = ToolCatalog.load(settings_store.get_tools())
    shell = catalog.resolve(ToolName.shell, "run")
    web = catalog.resolve(ToolName.web, "fetch")
    subagent = catalog.resolve(ToolName.subagent, "spawn")

    assert shell.risk is RiskLevel.r3 and shell.writer and shell.lane is ToolLane.process
    assert web.risk is RiskLevel.r2
    assert subagent.risk is RiskLevel.r2

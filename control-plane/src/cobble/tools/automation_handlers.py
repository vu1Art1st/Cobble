"""Native Shell, Web, and SubAgent tool handlers for the full profile."""

from pathlib import Path
from typing import cast

from pydantic import BaseModel, JsonValue

from cobble.errors import InvalidRequestError, ToolExecutionError
from cobble.settings import AutomationSettings
from cobble.storage.json_values import encode_json_object
from cobble.storage.tasks import TaskRepository
from cobble.tools.catalog import ToolActionDefinition
from cobble.tools.contracts import (
    ToolCallRequest,
    ToolEvidenceDraft,
    ToolExecutionOutput,
    ToolName,
)
from cobble.tools.external_process import ExternalProcessRequest, ExternalProcessRunner
from cobble.tools.handlers import ToolHandler
from cobble.tools.schemas import (
    ShellRunArguments,
    SubagentCancelArguments,
    SubagentSpawnArguments,
    SubagentStatusArguments,
    WebFetchArguments,
)
from cobble.tools.web_client import WebClient


class ShellRunHandler:
    """Run one approved non-interactive shell command in a case work directory."""

    def __init__(
        self,
        *,
        settings: AutomationSettings,
        runner: ExternalProcessRunner,
        data_root: Path,
    ) -> None:
        self._settings = settings.shell
        self._runner = runner
        self._data_root = data_root.resolve()

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del run_id
        parsed = ShellRunArguments.model_validate(arguments.model_dump())
        executable = self._settings.executable
        if not self._settings.enabled or executable is None:
            raise InvalidRequestError(
                code="shell.not_configured",
                message="Shell execution is not configured",
            )
        workdir = (self._data_root / "work" / request.case_id).resolve()
        if not workdir.is_relative_to(self._data_root):
            raise InvalidRequestError(code="shell.cwd_invalid", message="Shell workdir is invalid")
        workdir.mkdir(parents=True, exist_ok=True)
        command_args = (
            ["-NoProfile", "-NonInteractive", "-Command", parsed.command]
            if self._settings.mode == "powershell"
            else ["-lc", parsed.command]
        )
        timeout_ms = min(parsed.timeout_ms, self._settings.max_timeout_ms, definition.timeout_ms)
        result = self._runner.run(
            ExternalProcessRequest(
                executable=executable,
                arguments=command_args,
                cwd=workdir,
                timeout_ms=timeout_ms,
                max_output_bytes=1_048_576,
            )
        )
        stdout = result.stdout.decode("utf-8", errors="replace")
        stderr = result.stderr.decode("utf-8", errors="replace")
        facts: dict[str, JsonValue] = {
            "exit_code": result.exit_code,
            "timed_out": result.timed_out,
            "stdout_bytes": result.original_stdout_bytes,
            "stderr_bytes": result.original_stderr_bytes,
            "cwd": f"work/{request.case_id}",
        }
        raw = cast(
            dict[str, JsonValue],
            {
                "command": parsed.command,
                "exit_code": result.exit_code,
                "stdout": stdout,
                "stderr": stderr,
                "timed_out": result.timed_out,
                "elapsed_ms": result.elapsed_ms,
            },
        )
        evidence_content = (stdout + ("\n" + stderr if stderr else "")).strip()[:4096]
        evidence = (
            (
                ToolEvidenceDraft(
                    content=evidence_content,
                    locator=f"shell:{request.case_id}",
                    note="Observed non-interactive shell output",
                ),
            )
            if evidence_content
            else ()
        )
        warnings = tuple(
            message
            for message in (
                "Command timed out" if result.timed_out else "",
                "Output was truncated" if result.output_truncated else "",
            )
            if message
        )
        return ToolExecutionOutput(
            summary=f"Shell command exited with {result.exit_code}",
            facts=facts,
            raw_output=encode_json_object(raw)[0].encode("utf-8"),
            raw_mime_type="application/json",
            preview=tuple((stdout + stderr).splitlines()[:20]),
            warnings=warnings,
            evidence=evidence,
        )


class WebFetchHandler:
    """Fetch one policy-checked HTTP resource and preserve the response Artifact."""

    def __init__(self, *, client: WebClient) -> None:
        self._client = client

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del run_id
        parsed = WebFetchArguments.model_validate(arguments.model_dump())
        timeout_ms = min(parsed.timeout_ms, definition.timeout_ms)
        response = self._client.fetch(
            method=parsed.method,
            url=str(parsed.url),
            headers=parsed.headers,
            body=None if parsed.body is None else parsed.body.encode("utf-8"),
            timeout_ms=timeout_ms,
        )
        body_text = response.body.decode("utf-8", errors="replace")
        facts: dict[str, JsonValue] = {
            "status": response.status,
            "final_url": response.url,
            "content_type": response.content_type,
            "bytes": len(response.body),
            "truncated": response.truncated,
        }
        evidence = (
            (
                ToolEvidenceDraft(
                    content=body_text[:4096],
                    locator=f"http:{response.status}:{response.url}",
                    note="Observed bounded HTTP response",
                ),
            )
            if body_text
            else ()
        )
        return ToolExecutionOutput(
            summary=f"HTTP {response.status} {response.content_type} {len(response.body)} bytes",
            facts=facts,
            raw_output=response.body,
            raw_mime_type=response.content_type,
            preview=tuple(body_text.splitlines()[:20]),
            warnings=(("Response was truncated",) if response.truncated else ()),
            evidence=evidence,
        )


class SubagentSpawnHandler:
    """Create one bounded child task in the same Case."""

    def __init__(self, *, tasks: TaskRepository, settings: AutomationSettings) -> None:
        self._tasks = tasks
        self._settings = settings.subagent

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del definition, run_id
        parsed = SubagentSpawnArguments.model_validate(arguments.model_dump())
        if not self._settings.enabled:
            raise InvalidRequestError(code="subagent.disabled", message="Subagent is disabled")
        active = self._tasks.count_active_for_case(case_id=request.case_id)
        if active >= self._settings.max_concurrent:
            raise ToolExecutionError(
                code="subagent.concurrency_limit",
                message="Subagent concurrency limit was reached",
            )
        child = self._tasks.create(case_id=request.case_id, goal=parsed.goal)
        budget = parsed.budget_tokens or self._settings.default_budget_tokens
        facts: dict[str, JsonValue] = {
            "child_task_id": child.id,
            "parent_task_id": request.task_id,
            "status": child.status,
            "budget_tokens": budget,
        }
        raw = encode_json_object(facts)[0].encode("utf-8")
        return ToolExecutionOutput(
            summary=f"Spawned child task {child.id}",
            facts=facts,
            raw_output=raw,
            raw_mime_type="application/json",
            preview=(f"goal: {child.goal}", f"status: {child.status}"),
        )


class SubagentStatusHandler:
    """Read one child task without crossing Case boundaries."""

    def __init__(self, tasks: TaskRepository) -> None:
        self._tasks = tasks

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del definition, run_id
        parsed = SubagentStatusArguments.model_validate(arguments.model_dump())
        task = self._tasks.get(parsed.task_id)
        if task.case_id != request.case_id:
            raise InvalidRequestError(
                code="subagent.case_mismatch",
                message="Subagent task belongs to another Case",
            )
        facts: dict[str, JsonValue] = {
            "child_task_id": task.id,
            "status": task.status,
            "goal": task.goal,
        }
        return ToolExecutionOutput(
            summary=f"Subagent {task.id} is {task.status}",
            facts=facts,
            raw_output=encode_json_object(facts)[0].encode("utf-8"),
            raw_mime_type="application/json",
            preview=(task.goal, task.status),
        )


class SubagentCancelHandler:
    """Cancel one child task in the current Case."""

    def __init__(self, tasks: TaskRepository) -> None:
        self._tasks = tasks

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del definition, run_id
        parsed = SubagentCancelArguments.model_validate(arguments.model_dump())
        task = self._tasks.get(parsed.task_id)
        if task.case_id != request.case_id:
            raise InvalidRequestError(
                code="subagent.case_mismatch",
                message="Subagent task belongs to another Case",
            )
        cancelled = self._tasks.transition(
            task_id=task.id,
            from_state=task.status,
            to_state="cancelled",
        )
        facts: dict[str, JsonValue] = {"child_task_id": cancelled.id, "status": cancelled.status}
        return ToolExecutionOutput(
            summary=f"Cancelled subagent {cancelled.id}",
            facts=facts,
            raw_output=encode_json_object(facts)[0].encode("utf-8"),
            raw_mime_type="application/json",
            preview=(cancelled.status,),
        )


def automation_handlers(
    *,
    settings: AutomationSettings,
    tasks: TaskRepository,
    runner: ExternalProcessRunner,
    web_client: WebClient,
    data_root: Path,
) -> dict[tuple[ToolName, str], ToolHandler]:
    """Build native handlers using the same broker contract as other tools."""

    return {
        (ToolName.shell, "run"): ShellRunHandler(
            settings=settings,
            runner=runner,
            data_root=data_root,
        ),
        (ToolName.web, "fetch"): WebFetchHandler(client=web_client),
        (ToolName.subagent, "spawn"): SubagentSpawnHandler(tasks=tasks, settings=settings),
        (ToolName.subagent, "status"): SubagentStatusHandler(tasks),
        (ToolName.subagent, "cancel"): SubagentCancelHandler(tasks),
    }

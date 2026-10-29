"""Built-in deterministic tool handlers for the initial catalog."""

from pathlib import Path
from typing import Protocol, cast

from pydantic import BaseModel, JsonValue

from cobble.settings import DeviceSettings, ReverseSettings
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.cases import CaseRepository
from cobble.storage.evidence import EvidenceStore
from cobble.storage.json_values import encode_json_object
from cobble.tools.catalog import ToolActionDefinition
from cobble.tools.contracts import ToolCallRequest, ToolExecutionOutput, ToolName
from cobble.tools.device_handlers import AndroidToolchain, ProcessRunner
from cobble.tools.device_handlers import device_handlers as build_device_handlers
from cobble.tools.frida_sessions import (
    FridaProcessRunner,
    FridaSessionManager,
    frida_session_handlers,
)
from cobble.tools.frida_templates import FridaTemplateRegistry
from cobble.tools.reverse_handlers import reverse_handlers
from cobble.tools.schemas import EmptyArguments, EvidenceSearchArguments


class ToolHandler(Protocol):
    """Synchronous trusted handler behind ToolBroker."""

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput: ...


class CaseStatusHandler:
    """Return current case metadata without executing another action."""

    def __init__(self, cases: CaseRepository) -> None:
        self._cases = cases

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del run_id
        del definition
        EmptyArguments.model_validate(arguments.model_dump())
        case = self._cases.get(request.case_id)
        facts: dict[str, JsonValue] = {
            "case_id": case.id,
            "case_status": case.status,
            "case_name": case.name,
        }
        raw_json = encode_json_object(facts)[0].encode("utf-8")
        return ToolExecutionOutput(
            summary=f"Case {case.id} is {case.status}",
            facts=facts,
            raw_output=raw_json,
            raw_mime_type="application/json",
            preview=(f"name: {case.name}", f"status: {case.status}"),
        )


class EvidenceSearchHandler:
    """Run case-scoped FTS and return bounded result metadata."""

    def __init__(self, evidence: EvidenceStore) -> None:
        self._evidence = evidence

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del run_id
        del definition
        parsed = EvidenceSearchArguments.model_validate(arguments.model_dump())
        results = self._evidence.search(
            case_id=request.case_id,
            query=parsed.query,
            limit=parsed.limit,
        )
        facts: dict[str, JsonValue] = {"result_count": len(results)}
        raw_results: list[JsonValue] = [
            {
                "chunk_id": result.chunk.id,
                "artifact_id": result.chunk.artifact_id,
                "locator": result.chunk.locator,
                "content": result.chunk.content,
                "rank": result.rank,
            }
            for result in results
        ]
        raw = cast(dict[str, JsonValue], {"query": parsed.query, "results": raw_results})
        raw_json = encode_json_object(raw)[0].encode("utf-8")
        preview = tuple(
            f"{result.chunk.locator}: {result.chunk.content}" for result in results[:20]
        )
        return ToolExecutionOutput(
            summary=f"Evidence search returned {len(results)} chunks",
            facts=facts,
            raw_output=raw_json,
            raw_mime_type="application/json",
            preview=preview,
        )


def default_handlers(
    *,
    cases: CaseRepository,
    evidence: EvidenceStore,
    artifacts: ArtifactStore | None = None,
    device: DeviceSettings | None = None,
    reverse: ReverseSettings | None = None,
    process_runner: ProcessRunner | None = None,
    working_directory: Path | None = None,
    frida_sessions: FridaSessionManager | None = None,
    frida_templates: FridaTemplateRegistry | None = None,
) -> dict[tuple[ToolName, str], ToolHandler]:
    """Build the trusted handler registry."""

    handlers: dict[tuple[ToolName, str], ToolHandler] = {
        (ToolName.case, "status"): CaseStatusHandler(cases),
        (ToolName.evidence, "search"): EvidenceSearchHandler(evidence),
    }
    if (
        artifacts is not None
        and device is not None
        and process_runner is not None
        and working_directory is not None
    ):
        device_registry = build_device_handlers(
            settings=device,
            runner=process_runner,
            artifacts=artifacts,
            working_directory=working_directory,
        )
        for (tool, action), handler in device_registry.items():
            handlers[(ToolName(tool), action)] = handler
        if frida_sessions is not None and frida_templates is not None:
            toolchain = AndroidToolchain(
                settings=device,
                runner=process_runner,
                working_directory=working_directory,
            )
            session_registry = frida_session_handlers(
                toolchain=toolchain,
                manager=frida_sessions,
                runner=cast(FridaProcessRunner, process_runner),
                settings=device,
                templates=frida_templates,
            )
            for (tool, action), session_handler in session_registry.items():
                handlers[(ToolName(tool), action)] = session_handler
        if reverse is not None:
            reverse_registry = reverse_handlers(
                settings=reverse,
                runner=process_runner,
                artifacts=artifacts,
                working_directory=working_directory,
            )
            for (tool, action), reverse_handler in reverse_registry.items():
                handlers[(ToolName(tool), action)] = reverse_handler
    return handlers

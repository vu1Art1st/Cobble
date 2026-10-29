"""Bounded JADX static-analysis handlers behind ToolBroker."""

import logging
import os
import shutil
import stat
from pathlib import Path
from threading import Event
from typing import Protocol, cast
from uuid import uuid4

from pydantic import BaseModel, JsonValue

from cobble.errors import ToolExecutionError
from cobble.settings import ReverseSettings
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.json_values import JsonObject, encode_json_object
from cobble.tools.catalog import ToolActionDefinition
from cobble.tools.contracts import (
    ToolCallRequest,
    ToolEvidenceDraft,
    ToolExecutionOutput,
)
from cobble.tools.external_process import ExternalProcessRequest, ExternalProcessResult
from cobble.tools.schemas import JadxClassArguments

_APK_MIME_TYPE = "application/vnd.android.package-archive"
_MAX_PROCESS_OUTPUT_BYTES = 1_048_576
_LOGGER = logging.getLogger(__name__)


class ReverseProcessRunner(Protocol):
    """Minimal external process contract used by reverse handlers."""

    def run(
        self,
        request: ExternalProcessRequest,
        *,
        cancel_event: Event | None = None,
    ) -> ExternalProcessResult: ...


class ReverseToolHandler(Protocol):
    """Semantic reverse handler contract."""

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput: ...


class JadxClassHandler:
    """Decompile one verified case APK class through the configured JADX."""

    def __init__(
        self,
        *,
        settings: ReverseSettings,
        runner: ReverseProcessRunner,
        artifacts: ArtifactStore,
        working_directory: Path,
    ) -> None:
        self._settings = settings
        self._runner = runner
        self._artifacts = artifacts
        self._working_directory = working_directory

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del run_id
        parsed = JadxClassArguments.model_validate(arguments.model_dump())
        artifact = self._artifacts.get(request.case_id, parsed.artifact_id)
        if artifact.mime_type != _APK_MIME_TYPE:
            raise ToolExecutionError(
                code="reverse.artifact_not_apk",
                message="Selected Artifact is not an APK",
            )
        artifact_path = self._artifacts.path_for(request.case_id, parsed.artifact_id)
        timeout_ms = request.timeout_ms or definition.timeout_ms
        self._verify_version(timeout_ms)
        source = self._decompile(
            artifact_path=artifact_path,
            class_name=parsed.class_name,
            timeout_ms=timeout_ms,
        )
        facts: dict[str, JsonValue] = {
            "artifact_id": artifact.id,
            "artifact_sha256": artifact.sha256,
            "class_name": parsed.class_name,
            "source_chars": len(source),
        }
        raw = cast(JsonObject, {**facts, "source": source})
        preview = tuple(source.splitlines()[:20])
        return ToolExecutionOutput(
            summary=(
                f"Decompiled {parsed.class_name} with JADX {self._settings.jadx_expected_version}"
            ),
            facts=facts,
            raw_output=encode_json_object(raw)[0].encode("utf-8"),
            raw_mime_type="application/json",
            preview=preview,
            evidence=(
                ToolEvidenceDraft(
                    content=source,
                    locator=f"jadx:class:{parsed.class_name}",
                    note=(
                        f"JADX {self._settings.jadx_expected_version} decompiled "
                        f"{parsed.class_name} from APK Artifact {artifact.id}"
                    ),
                ),
            ),
        )

    def _verify_version(self, timeout_ms: int) -> None:
        result = self._run(arguments=["--version"], timeout_ms=timeout_ms)
        output = _decode_output(result).strip()
        version = output.splitlines()[0] if output else ""
        if result.exit_code != 0 or version != self._settings.jadx_expected_version:
            raise ToolExecutionError(
                code="reverse.jadx_version_mismatch",
                message="JADX version does not match the project lock",
            )

    def _decompile(
        self,
        *,
        artifact_path: Path,
        class_name: str,
        timeout_ms: int,
    ) -> str:
        output_root = self._working_directory / f".jadx-{uuid4().hex}"
        try:
            output_root.mkdir()
            source_path = output_root / "source.java"
            result = self._run(
                arguments=[
                    "-r",
                    "-d",
                    str(output_root),
                    "--log-level",
                    "ERROR",
                    "--single-class",
                    class_name,
                    "--single-class-output",
                    str(source_path),
                    str(artifact_path),
                ],
                timeout_ms=timeout_ms,
            )
            output = _decode_output(result).encode("utf-8")
            if result.exit_code != 0:
                raise ToolExecutionError(
                    code="reverse.jadx_failed",
                    message="JADX could not decompile the requested class",
                    raw_output=output,
                )
            if not source_path.is_file():
                raise ToolExecutionError(
                    code="reverse.jadx_class_not_found",
                    message="JADX did not produce source for the requested class",
                    raw_output=output,
                )
            if source_path.stat().st_size > self._settings.jadx_max_source_bytes:
                raise ToolExecutionError(
                    code="reverse.jadx_output_too_large",
                    message="JADX source exceeds the configured output limit",
                )
            source = source_path.read_text(encoding="utf-8", errors="replace").strip()
            if not source:
                raise ToolExecutionError(
                    code="reverse.jadx_class_not_found",
                    message="JADX returned empty source for the requested class",
                    raw_output=output,
                )
            return source
        except OSError as exc:
            raise ToolExecutionError(
                code="reverse.jadx_output_unreadable",
                message="JADX output could not be read",
            ) from exc
        finally:
            _remove_tree(output_root)

    def _run(
        self,
        *,
        arguments: list[str],
        timeout_ms: int,
    ) -> ExternalProcessResult:
        executable = self._settings.jadx_executable
        if executable is None:
            raise ToolExecutionError(
                code="reverse.jadx_not_configured",
                message="JADX executable is not configured",
            )
        result = self._runner.run(
            ExternalProcessRequest(
                executable=executable,
                arguments=arguments,
                cwd=self._working_directory,
                timeout_ms=timeout_ms,
                max_output_bytes=_MAX_PROCESS_OUTPUT_BYTES,
            )
        )
        if result.cancelled:
            raise ToolExecutionError(
                code="reverse.process_cancelled",
                message="JADX process was cancelled",
            )
        if result.timed_out:
            raise ToolExecutionError(
                code="reverse.process_timeout",
                message="JADX process timed out",
            )
        return result


def reverse_handlers(
    *,
    settings: ReverseSettings,
    runner: ReverseProcessRunner,
    artifacts: ArtifactStore,
    working_directory: Path,
) -> dict[tuple[str, str], ReverseToolHandler]:
    """Build registered reverse handlers."""

    return {
        ("reverse", "jadx_class"): JadxClassHandler(
            settings=settings,
            runner=runner,
            artifacts=artifacts,
            working_directory=working_directory,
        ),
    }


def _decode_output(result: ExternalProcessResult) -> str:
    return (result.stdout + result.stderr).decode("utf-8", errors="replace")


def _remove_tree(path: Path) -> None:
    if not path.exists():
        return
    try:
        for root, directories, files in os.walk(path):
            os.chmod(root, stat.S_IRWXU)
            for name in (*directories, *files):
                candidate = Path(root) / name
                candidate.chmod(stat.S_IRWXU)
        shutil.rmtree(path)
    except OSError:
        _LOGGER.exception("JADX temporary output could not be removed")

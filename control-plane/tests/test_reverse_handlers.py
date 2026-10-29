from hashlib import sha256
from pathlib import Path
from threading import Event

import pytest

from cobble.errors import ToolExecutionError
from cobble.settings import ReverseSettings, SettingsStore
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.migrations import MigrationRunner
from cobble.tools.catalog import ToolActionDefinition
from cobble.tools.contracts import (
    RiskLevel,
    ToolCallRequest,
    ToolLane,
    ToolName,
    ToolRole,
)
from cobble.tools.external_process import ExternalProcessRequest, ExternalProcessResult
from cobble.tools.reverse_handlers import JadxClassHandler
from cobble.tools.schemas import JadxClassArguments


class FakeRunner:
    def __init__(self, version: bytes = b"1.5.6\n") -> None:
        self._version = version
        self.requests: list[ExternalProcessRequest] = []

    def run(
        self,
        request: ExternalProcessRequest,
        *,
        cancel_event: Event | None = None,
    ) -> ExternalProcessResult:
        del cancel_event
        self.requests.append(request)
        if request.arguments == ["--version"]:
            return _result(self._version)
        output_path = Path(request.arguments[request.arguments.index("--single-class-output") + 1])
        output_path.write_text(
            "package com.example;\npublic class Target { int value; }\n",
            encoding="utf-8",
        )
        return _result(b"")


def _result(stdout: bytes, *, exit_code: int = 0) -> ExternalProcessResult:
    return ExternalProcessResult(
        exit_code=exit_code,
        stdout=stdout,
        stderr=b"",
        original_stdout_bytes=len(stdout),
        original_stderr_bytes=0,
        output_truncated=False,
        timed_out=False,
        cancelled=False,
        elapsed_ms=1,
    )


def _context(
    settings_store: SettingsStore,
) -> tuple[ArtifactStore, str, str]:
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    MigrationRunner(database, storage.migrations_path).apply_pending()
    cases = CaseRepository(database)
    artifacts = ArtifactStore(database, storage)
    case = cases.create(name="JADX", scope="CTF local sample")
    artifact = artifacts.put_bytes(
        case_id=case.id,
        content=b"apk",
        mime_type="application/vnd.android.package-archive",
        source_kind="sample.apk",
    )
    return artifacts, case.id, artifact.id


def _handler(
    work_tmp_path: Path,
    artifacts: ArtifactStore,
    *,
    version: bytes = b"1.5.6\n",
) -> tuple[JadxClassHandler, FakeRunner]:
    jadx = work_tmp_path / "jadx.cmd"
    jadx.write_bytes(b"fake-jadx")
    runner = FakeRunner(version)
    settings = ReverseSettings(
        jadx_executable=jadx,
        jadx_expected_version="1.5.6",
        jadx_max_source_bytes=1024 * 1024,
    )
    return (
        JadxClassHandler(
            settings=settings,
            runner=runner,
            artifacts=artifacts,
            working_directory=work_tmp_path,
        ),
        runner,
    )


def _definition() -> ToolActionDefinition:
    return ToolActionDefinition(
        tool=ToolName.reverse,
        action="jadx_class",
        risk=RiskLevel.r0,
        lane=ToolLane.static,
        writer=False,
        idempotent=True,
        arguments_model=JadxClassArguments,
        timeout_ms=30_000,
    )


def _request(case_id: str, artifact_id: str) -> ToolCallRequest:
    return ToolCallRequest(
        case_id=case_id,
        tool=ToolName.reverse,
        action="jadx_class",
        arguments={"artifact_id": artifact_id, "class_name": "com.example.Target"},
        requester="test",
        role=ToolRole.operator,
        idempotency_key="jadx-target",
    )


def test_jadx_class_returns_bounded_source(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    artifacts, case_id, artifact_id = _context(settings_store)
    handler, runner = _handler(work_tmp_path, artifacts)

    output = handler.execute(
        request=_request(case_id, artifact_id),
        definition=_definition(),
        arguments=JadxClassArguments(
            artifact_id=artifact_id,
            class_name="com.example.Target",
        ),
        run_id="tr_test",
    )

    assert output.facts["class_name"] == "com.example.Target"
    assert output.facts["artifact_sha256"] == sha256(b"apk").hexdigest()
    assert output.evidence[0].locator == "jadx:class:com.example.Target"
    assert "public class Target" in output.evidence[0].content
    assert len(runner.requests) == 2
    assert all(not path.name.startswith(".jadx-") for path in work_tmp_path.iterdir())


def test_jadx_class_rejects_version_drift(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    artifacts, case_id, artifact_id = _context(settings_store)
    handler, _ = _handler(work_tmp_path, artifacts, version=b"1.5.7\n")

    with pytest.raises(ToolExecutionError) as raised:
        handler.execute(
            request=_request(case_id, artifact_id),
            definition=_definition(),
            arguments=JadxClassArguments(
                artifact_id=artifact_id,
                class_name="com.example.Target",
            ),
            run_id="tr_test",
        )

    assert raised.value.code == "reverse.jadx_version_mismatch"

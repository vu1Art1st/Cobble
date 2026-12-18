import json
from hashlib import sha256
from pathlib import Path
from uuid import uuid4

import pytest

from cobble.errors import InvalidRequestError, ResourceNotFoundError, ToolExecutionError
from cobble.settings import DeviceSettings, SettingsStore
from cobble.storage.artifacts import ArtifactRecord
from cobble.storage.cases import CaseRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.leases import LeaseRepository
from cobble.storage.migrations import MigrationRunner
from cobble.tools.catalog import ToolCatalog
from cobble.tools.contracts import RiskLevel, ToolName
from cobble.tools.external_process import ExternalProcessRequest, ExternalProcessResult
from cobble.tools.frida_sessions import FridaSessionManager
from cobble.tools.frida_templates import FridaTemplateRegistry


class FakeManagedProcess:
    def __init__(self, pid: int = 9000) -> None:
        self._pid = pid
        self._running = True
        self._output = b""

    @property
    def pid(self) -> int:
        return self._pid

    def running(self) -> bool:
        return self._running

    def output(self) -> bytes:
        return self._output

    def set_output(self, output: bytes) -> None:
        self._output = output

    def truncated(self) -> bool:
        return False

    def stop(self) -> ExternalProcessResult:
        self._running = False
        return _result(b"stopped\n")

    def collect(self) -> ExternalProcessResult:
        self._running = False
        return _result(b"exited\n")


class FakeFridaRunner:
    def __init__(self) -> None:
        self.run_requests: list[ExternalProcessRequest] = []
        self.start_requests: list[ExternalProcessRequest] = []
        self.process = FakeManagedProcess()
        self.spawned_pid: int | None = None

    def run(self, request: ExternalProcessRequest) -> ExternalProcessResult:
        self.run_requests.append(request)
        if any("cobble.java_smoke" in argument for argument in request.arguments):
            return _result(b'{"type":"cobble.java_smoke"}\n')
        payload = [
            {
                "pid": 3612,
                "name": "TeslaMultiSCADA",
                "identifier": "multiprotocol.tesla.scada",
            }
        ]
        if self.spawned_pid is not None:
            payload.append(
                {
                    "pid": self.spawned_pid,
                    "name": "TeslaMultiSCADA",
                    "identifier": "multiprotocol.tesla.scada",
                }
            )
        return _result(json.dumps(payload).encode("utf-8"))

    def start(self, request: ExternalProcessRequest) -> FakeManagedProcess:
        self.start_requests.append(request)
        if "-f" in request.arguments:
            self.spawned_pid = 3886
        if any("cobble.java_smoke" in argument for argument in request.arguments):
            self.process.set_output(b'{"type":"cobble.java_smoke"}\n')
        return self.process


class FakeArtifactSink:
    def __init__(self) -> None:
        self.contents: list[bytes] = []

    def put_bytes(
        self,
        *,
        case_id: str,
        content: bytes,
        mime_type: str,
        source_kind: str,
    ) -> ArtifactRecord:
        self.contents.append(content)
        return ArtifactRecord(
            id=f"art_{uuid4().hex}",
            case_id=case_id,
            schema_version="1.0",
            sha256=sha256(content).hexdigest(),
            mime_type=mime_type,
            size_bytes=len(content),
            relative_path=f"artifacts/{uuid4().hex}",
            source_kind=source_kind,
            created_at="2026-10-26T00:00:00Z",
        )


class FakeRunLinker:
    def __init__(self) -> None:
        self.links: list[tuple[str, str, int]] = []

    def link_artifact(
        self,
        *,
        run_id: str,
        artifact_id: str,
        ordinal: int,
    ) -> None:
        self.links.append((run_id, artifact_id, ordinal))


def _result(stdout: bytes) -> ExternalProcessResult:
    return ExternalProcessResult(
        exit_code=0,
        stdout=stdout,
        stderr=b"",
        original_stdout_bytes=len(stdout),
        original_stderr_bytes=0,
        output_truncated=False,
        timed_out=False,
        cancelled=False,
        elapsed_ms=1,
    )


def _settings(work_tmp_path: Path) -> DeviceSettings:
    frida = work_tmp_path / "frida.exe"
    frida_ps = work_tmp_path / "frida-ps.exe"
    frida.write_bytes(b"frida")
    frida_ps.write_bytes(b"frida-ps")
    return DeviceSettings(
        frida_executable=frida,
        frida_ps_executable=frida_ps,
        frida_templates_path=(Path(__file__).resolve().parents[1] / "config" / "frida-templates"),
        frida_templates_lock_path=(
            Path(__file__).resolve().parents[1] / "config" / "frida-templates.lock.json"
        ),
        frida_expected_version="16.7.19",
        adb_server_host="127.0.0.1",
        adb_server_port=5037,
        emulator_host="127.0.0.1",
        emulator_port=16384,
        frida_server_port=47042,
        frida_session_ready_seconds=0.01,
        frida_session_lease_seconds=3600,
        frida_java_smoke_timeout_seconds=0.2,
    )


def _manager(
    *,
    work_tmp_path: Path,
    runner: FakeFridaRunner,
    leases: LeaseRepository,
) -> FridaSessionManager:
    settings = _settings(work_tmp_path)
    return FridaSessionManager(
        settings=settings,
        runner=runner,
        leases=leases,
        templates=FridaTemplateRegistry.load(settings),
        artifacts=None,
        runs=None,
        working_directory=work_tmp_path,
        max_output_bytes=1_048_576,
    )


def _leases(work_tmp_path: Path) -> tuple[LeaseRepository, str]:
    data_root = work_tmp_path / "data"
    migrations = Path(__file__).resolve().parents[1] / "migrations"
    database = SqliteDatabase(data_root / "cairnre.sqlite3", 2500)
    MigrationRunner(database, migrations).apply_pending()
    case = CaseRepository(database).create(name="Frida session", scope="CTF sample")
    return LeaseRepository(database), case.id


def test_attach_session_retains_and_releases_device_lease(
    work_tmp_path: Path,
) -> None:
    runner = FakeFridaRunner()
    leases, case_id = _leases(work_tmp_path)
    manager = _manager(work_tmp_path=work_tmp_path, runner=runner, leases=leases)

    started = manager.start_attach(
        case_id=case_id,
        task_id="task_test",
        run_id="tr_start",
        serial="127.0.0.1:16384",
        package_name="multiprotocol.tesla.scada",
        timeout_ms=5000,
    )
    listed = manager.list_sessions(case_id=case_id)
    loaded = manager.get_session(case_id=case_id, session_id=started.session_id)
    lease = leases.get("device")
    stopped = manager.stop(started.session_id)
    stopped_again = manager.stop(started.session_id)

    assert started.target_pid == 3612
    assert [session.session_id for session in listed] == [started.session_id]
    assert loaded.template_id == "heartbeat"
    assert "-p" in runner.start_requests[0].arguments
    assert lease.owner_run_id == "tr_start"
    assert stopped.status == "stopped"
    assert stopped_again == stopped
    with pytest.raises(ResourceNotFoundError):
        leases.get("device")


def test_spawn_session_uses_kill_on_exit(work_tmp_path: Path) -> None:
    runner = FakeFridaRunner()
    leases, case_id = _leases(work_tmp_path)
    manager = _manager(work_tmp_path=work_tmp_path, runner=runner, leases=leases)

    started = manager.start_spawn(
        case_id=case_id,
        task_id="task_test",
        run_id="tr_spawn",
        serial="127.0.0.1:16384",
        package_name="multiprotocol.tesla.scada",
        timeout_ms=5000,
    )
    arguments = runner.start_requests[0].arguments
    manager.stop(started.session_id)

    assert started.mode == "spawn"
    assert started.target_pid == 3886
    assert "--kill-on-exit" in arguments
    assert "-f" in arguments


def test_session_manager_allows_only_one_session_per_device(
    work_tmp_path: Path,
) -> None:
    runner = FakeFridaRunner()
    leases, case_id = _leases(work_tmp_path)
    manager = _manager(work_tmp_path=work_tmp_path, runner=runner, leases=leases)
    started = manager.start_spawn(
        case_id=case_id,
        task_id=None,
        run_id="tr_one",
        serial="127.0.0.1:16384",
        package_name="multiprotocol.tesla.scada",
        timeout_ms=5000,
    )

    with pytest.raises(ToolExecutionError) as raised:
        manager.start_spawn(
            case_id="case_two",
            task_id=None,
            run_id="tr_two",
            serial="127.0.0.1:16384",
            package_name="com.example.other",
            timeout_ms=5000,
        )

    assert raised.value.code == "device.frida_session_conflict"
    manager.stop(started.session_id)


def test_frida_stop_is_approval_gated_without_new_lease(
    settings_store: SettingsStore,
) -> None:
    catalog = ToolCatalog.load(settings_store.get_tools())
    action = catalog.resolve(ToolName.frida, "stop")
    spawn_template = catalog.resolve(ToolName.frida, "spawn_template")

    assert action.risk is RiskLevel.r2
    assert action.writer is False
    assert spawn_template.risk is RiskLevel.r2
    assert spawn_template.writer is True


def test_spawn_template_rejects_unknown_template(work_tmp_path: Path) -> None:
    runner = FakeFridaRunner()
    leases, case_id = _leases(work_tmp_path)
    manager = _manager(work_tmp_path=work_tmp_path, runner=runner, leases=leases)

    with pytest.raises(InvalidRequestError) as raised:
        manager.start_spawn(
            case_id=case_id,
            task_id=None,
            run_id="tr_unknown_template",
            serial="127.0.0.1:16384",
            package_name="multiprotocol.tesla.scada",
            timeout_ms=5000,
            template_id="arbitrary",
        )

    assert raised.value.code == "frida.template_unknown"


def test_java_smoke_waits_for_fixed_template_marker(work_tmp_path: Path) -> None:
    runner = FakeFridaRunner()
    leases, case_id = _leases(work_tmp_path)
    manager = _manager(work_tmp_path=work_tmp_path, runner=runner, leases=leases)

    started = manager.start_attach(
        case_id=case_id,
        task_id="task_test",
        run_id="tr_java_smoke",
        serial="127.0.0.1:16384",
        package_name="multiprotocol.tesla.scada",
        timeout_ms=5000,
        template_id="java_smoke",
        required_output=b"cobble.java_smoke",
    )
    manager.stop(started.session_id)

    assert started.template_id == "java_smoke"
    assert any("cobble.java_smoke" in argument for argument in runner.start_requests[0].arguments)


def test_session_output_is_captured_as_incremental_artifacts(
    work_tmp_path: Path,
) -> None:
    runner = FakeFridaRunner()
    leases, case_id = _leases(work_tmp_path)
    settings = _settings(work_tmp_path)
    artifacts = FakeArtifactSink()
    linker = FakeRunLinker()
    manager = FridaSessionManager(
        settings=settings,
        runner=runner,
        leases=leases,
        templates=FridaTemplateRegistry.load(settings),
        artifacts=artifacts,
        runs=linker,
        working_directory=work_tmp_path,
        max_output_bytes=1_048_576,
    )

    started = manager.start_attach(
        case_id=case_id,
        task_id=None,
        run_id="tr_artifacts",
        serial="127.0.0.1:16384",
        package_name="multiprotocol.tesla.scada",
        timeout_ms=5000,
        template_id="java_smoke",
        required_output=b"cobble.java_smoke",
    )
    manager.read_session(started.session_id)
    stopped = manager.stop(started.session_id)

    assert artifacts.contents
    assert b"cobble.java_smoke" in artifacts.contents[0]
    assert linker.links[0][0] == "tr_artifacts"
    assert linker.links[0][2] == 1
    assert stopped.artifact_ids

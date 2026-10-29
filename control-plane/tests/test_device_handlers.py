from collections.abc import Callable
from dataclasses import replace
from hashlib import sha256
from pathlib import Path
from threading import Event

import pytest
from pydantic import BaseModel

from cobble.errors import ToolExecutionError
from cobble.settings import DeviceSettings, SettingsStore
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
from cobble.tools.device_handlers import (
    AndroidToolchain,
    DeviceInfoHandler,
    DeviceInstallHandler,
    FridaPreflightHandler,
    FridaStartHandler,
)
from cobble.tools.external_process import ExternalProcessRequest, ExternalProcessResult
from cobble.tools.schemas import (
    DeviceInfoArguments,
    DeviceInstallArguments,
    FridaPreflightArguments,
    FridaStartArguments,
)

_ADB_DEVICES = (
    b"List of devices attached\n"
    b"127.0.0.1:16384 device product:AI2501 model:ROG_Phone_9 device:AI2501\n\n"
)
_DEVICE_PROPERTIES = (
    b"[ro.product.cpu.abi]: [x86_64]\n"
    b"[ro.build.version.release]: [12]\n"
    b"[ro.build.version.sdk]: [31]\n"
    b"[ro.product.manufacturer]: [Asus]\n"
    b"[ro.product.model]: [ROG Phone 9]\n"
)


class FakeProcessRunner:
    def __init__(self, responder: Callable[[ExternalProcessRequest], ExternalProcessResult]):
        self._responder = responder
        self.requests: list[ExternalProcessRequest] = []

    def run(
        self,
        request: ExternalProcessRequest,
        *,
        cancel_event: Event | None = None,
    ) -> ExternalProcessResult:
        del cancel_event
        self.requests.append(request)
        return self._responder(request)


def _result(
    stdout: bytes = b"",
    *,
    stderr: bytes = b"",
    exit_code: int = 0,
) -> ExternalProcessResult:
    return ExternalProcessResult(
        exit_code=exit_code,
        stdout=stdout,
        stderr=stderr,
        original_stdout_bytes=len(stdout),
        original_stderr_bytes=len(stderr),
        output_truncated=False,
        timed_out=False,
        cancelled=False,
        elapsed_ms=1,
    )


def _elf_header(machine: int = 62) -> bytes:
    header = bytearray(20)
    header[:4] = b"\x7fELF"
    header[4] = 2
    header[5] = 1
    header[18:20] = machine.to_bytes(2, "little")
    return bytes(header)


def _device_settings(work_tmp_path: Path, *, machine: int = 62) -> DeviceSettings:
    adb = work_tmp_path / "adb.exe"
    frida = work_tmp_path / "frida.exe"
    frida_ps = work_tmp_path / "frida-ps.exe"
    server = work_tmp_path / "frida-server"
    adb.write_bytes(b"fake-adb")
    frida.write_bytes(b"fake-frida")
    frida_ps.write_bytes(b"fake-frida-ps")
    server.write_bytes(_elf_header(machine))
    return DeviceSettings(
        adb_executable=adb,
        frida_executable=frida,
        frida_ps_executable=frida_ps,
        frida_server_path=server,
        frida_templates_path=Path(__file__).resolve().parents[1] / "config" / "frida-templates",
        frida_templates_lock_path=(
            Path(__file__).resolve().parents[1] / "config" / "frida-templates.lock.json"
        ),
        frida_server_sha256=sha256(server.read_bytes()).hexdigest(),
        default_serial="127.0.0.1:16384",
        frida_expected_version="16.7.19",
        adb_server_host="127.0.0.1",
        adb_server_port=5037,
        emulator_host="127.0.0.1",
        emulator_port=16384,
        frida_server_port=47042,
        frida_session_ready_seconds=0.1,
        frida_session_lease_seconds=3600,
        frida_java_smoke_timeout_seconds=0.2,
    )


def _definition(tool: ToolName, action: str, model: type[BaseModel]) -> ToolActionDefinition:
    return ToolActionDefinition(
        tool=tool,
        action=action,
        risk=RiskLevel.r1,
        lane=ToolLane.device,
        writer=False,
        idempotent=True,
        arguments_model=model,
        timeout_ms=5000,
    )


def _request(case_id: str, tool: ToolName, action: str) -> ToolCallRequest:
    return ToolCallRequest(
        case_id=case_id,
        tool=tool,
        action=action,
        arguments={},
        requester="test",
        role=ToolRole.operator,
        idempotency_key=f"{tool}.{action}",
    )


def _adb_arguments(request: ExternalProcessRequest) -> list[str]:
    arguments = request.arguments
    if arguments[:2] == ["-P", "5037"]:
        return arguments[2:]
    return arguments


def test_device_info_reads_properties_without_shell_exposure(work_tmp_path: Path) -> None:
    def responder(request: ExternalProcessRequest) -> ExternalProcessResult:
        if _adb_arguments(request) == ["devices", "-l"]:
            return _result(_ADB_DEVICES)
        return _result(_DEVICE_PROPERTIES)

    runner = FakeProcessRunner(responder)
    toolchain = AndroidToolchain(
        settings=_device_settings(work_tmp_path),
        runner=runner,
        working_directory=work_tmp_path,
    )
    handler = DeviceInfoHandler(toolchain)

    output = handler.execute(
        request=_request("case_test", ToolName.device, "info"),
        definition=_definition(ToolName.device, "info", DeviceInfoArguments),
        arguments=DeviceInfoArguments(),
        run_id="tr_test",
    )

    assert output.facts["abi"] == "x86_64"
    assert output.facts["model"] == "ROG Phone 9"
    assert "ROG Phone 9" in output.summary
    assert runner.requests[-1].arguments == [
        "-P",
        "5037",
        "-s",
        "127.0.0.1:16384",
        "shell",
        "getprop",
    ]


def test_device_install_uses_verified_artifact_path(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    MigrationRunner(database, storage.migrations_path).apply_pending()
    cases = CaseRepository(database)
    artifacts = ArtifactStore(database, storage)
    case = cases.create(name="Install", scope="CTF sample")
    artifact = artifacts.put_bytes(
        case_id=case.id,
        content=b"fake-apk",
        mime_type="application/vnd.android.package-archive",
        source_kind="sample.apk",
    )
    runner = FakeProcessRunner(
        lambda request: (
            _result(_ADB_DEVICES)
            if _adb_arguments(request) == ["devices", "-l"]
            else _result(b"Success\n")
        )
    )
    toolchain = AndroidToolchain(
        settings=_device_settings(work_tmp_path),
        runner=runner,
        working_directory=storage.data_root,
    )
    handler = DeviceInstallHandler(toolchain, artifacts)

    output = handler.execute(
        request=_request(case.id, ToolName.device, "install"),
        definition=_definition(ToolName.device, "install", DeviceInstallArguments),
        arguments=DeviceInstallArguments(artifact_id=artifact.id),
        run_id="tr_test",
    )

    assert output.facts["installed"] is True
    assert output.facts["artifact_sha256"] == artifact.sha256
    install_path = runner.requests[-1].arguments[-1]
    assert install_path.endswith(".apk")
    assert install_path != str(artifacts.path_for(case.id, artifact.id))


def test_device_install_failure_preserves_bounded_raw_output(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    MigrationRunner(database, storage.migrations_path).apply_pending()
    cases = CaseRepository(database)
    artifacts = ArtifactStore(database, storage)
    case = cases.create(name="Install failure", scope="CTF sample")
    artifact = artifacts.put_bytes(
        case_id=case.id,
        content=b"fake-apk",
        mime_type="application/vnd.android.package-archive",
        source_kind="sample.apk",
    )

    def responder(request: ExternalProcessRequest) -> ExternalProcessResult:
        if _adb_arguments(request) == ["devices", "-l"]:
            return _result(_ADB_DEVICES)
        return _result(b"Failure [INSTALL_PARSE_FAILED_NOT_APK]\n", exit_code=1)

    handler = DeviceInstallHandler(
        AndroidToolchain(
            settings=_device_settings(work_tmp_path),
            runner=FakeProcessRunner(responder),
            working_directory=storage.data_root,
        ),
        artifacts,
    )

    with pytest.raises(ToolExecutionError) as raised:
        handler.execute(
            request=_request(case.id, ToolName.device, "install"),
            definition=_definition(ToolName.device, "install", DeviceInstallArguments),
            arguments=DeviceInstallArguments(artifact_id=artifact.id),
            run_id="tr_test",
        )

    assert raised.value.code == "device.install_failed"
    assert raised.value.raw_output == b"Failure [INSTALL_PARSE_FAILED_NOT_APK]\n"
    assert not any(path.suffix == ".apk" for path in storage.data_root.rglob("*.apk"))


def test_frida_preflight_checks_hash_version_and_architecture(work_tmp_path: Path) -> None:
    def responder(request: ExternalProcessRequest) -> ExternalProcessResult:
        if _adb_arguments(request) == ["devices", "-l"]:
            return _result(_ADB_DEVICES)
        if _adb_arguments(request)[-1] == "getprop":
            return _result(_DEVICE_PROPERTIES)
        if request.executable.name == "frida.exe":
            return _result(b"16.7.19\n")
        return _result(exit_code=1)

    toolchain = AndroidToolchain(
        settings=_device_settings(work_tmp_path),
        runner=FakeProcessRunner(responder),
        working_directory=work_tmp_path,
    )
    handler = FridaPreflightHandler(toolchain)

    output = handler.execute(
        request=_request("case_test", ToolName.frida, "preflight"),
        definition=_definition(ToolName.frida, "preflight", FridaPreflightArguments),
        arguments=FridaPreflightArguments(),
        run_id="tr_test",
    )

    assert output.facts["frida_version"] == "16.7.19"
    assert output.facts["server_architecture"] == "x86_64"
    assert output.facts["abi"] == "x86_64"


def test_frida_preflight_rejects_architecture_mismatch(work_tmp_path: Path) -> None:
    def responder(request: ExternalProcessRequest) -> ExternalProcessResult:
        if _adb_arguments(request) == ["devices", "-l"]:
            return _result(_ADB_DEVICES)
        if _adb_arguments(request)[-1] == "getprop":
            return _result(_DEVICE_PROPERTIES)
        return _result(b"16.7.19\n")

    toolchain = AndroidToolchain(
        settings=_device_settings(work_tmp_path, machine=183),
        runner=FakeProcessRunner(responder),
        working_directory=work_tmp_path,
    )

    with pytest.raises(ToolExecutionError) as raised:
        toolchain.preflight(serial=None, package_name=None, timeout_ms=5000)

    assert raised.value.code == "device.frida_arch_mismatch"


def test_frida_preflight_rejects_server_hash_mismatch(work_tmp_path: Path) -> None:
    settings = _device_settings(work_tmp_path)
    server = settings.frida_server_path
    assert server is not None
    server.write_bytes(_elf_header(62) + b"tampered")

    def responder(request: ExternalProcessRequest) -> ExternalProcessResult:
        if _adb_arguments(request) == ["devices", "-l"]:
            return _result(_ADB_DEVICES)
        if _adb_arguments(request)[-1] == "getprop":
            return _result(_DEVICE_PROPERTIES)
        return _result(b"16.7.19\n")

    toolchain = AndroidToolchain(
        settings=settings,
        runner=FakeProcessRunner(responder),
        working_directory=work_tmp_path,
    )

    with pytest.raises(ToolExecutionError) as raised:
        toolchain.preflight(serial=None, package_name=None, timeout_ms=5000)

    assert raised.value.code == "device.frida_server_hash_mismatch"


def test_frida_start_pushes_launches_and_health_checks(work_tmp_path: Path) -> None:
    ps_calls = 0

    def responder(request: ExternalProcessRequest) -> ExternalProcessResult:
        nonlocal ps_calls
        arguments = _adb_arguments(request)
        if arguments == ["devices", "-l"]:
            return _result(_ADB_DEVICES)
        if arguments[-1] == "getprop":
            return _result(_DEVICE_PROPERTIES)
        if request.executable.name == "frida.exe":
            return _result(b"16.7.19\n")
        if arguments[-4:] == ["pm", "list", "packages", "com.example.target"]:
            return _result(b"package:com.example.target\n")
        if "ps" in arguments:
            ps_calls += 1
            if ps_calls == 1:
                return _result(b"USER PID NAME\nshell 111 fs19\n")
            return _result(b"USER PID NAME\nroot 4242 fs19\n")
        return _result(b"ok\n")

    runner = FakeProcessRunner(responder)
    toolchain = AndroidToolchain(
        settings=_device_settings(work_tmp_path),
        runner=runner,
        working_directory=work_tmp_path,
    )
    handler = FridaStartHandler(toolchain)

    output = handler.execute(
        request=_request("case_test", ToolName.frida, "start"),
        definition=replace(
            _definition(ToolName.frida, "start", FridaStartArguments),
            writer=True,
            risk=RiskLevel.r2,
        ),
        arguments=FridaStartArguments(package_name="com.example.target"),
        run_id="tr_test",
    )

    commands = [_adb_arguments(request) for request in runner.requests]
    push_command = [
        "-s",
        "127.0.0.1:16384",
        "push",
        str(work_tmp_path / "frida-server"),
        "/data/local/tmp/fs19",
    ]
    assert push_command in commands
    assert ["-s", "127.0.0.1:16384", "shell", "kill", "111"] in commands
    assert any(
        "su -c 'nohup /data/local/tmp/fs19" in argument
        for command in commands
        for argument in command
    )
    assert output.facts["forward_port"] == 47042
    assert output.facts["server_running"] is True
    assert output.facts["already_running"] is False


def test_frida_start_rejects_persistent_spawn(work_tmp_path: Path) -> None:
    toolchain = AndroidToolchain(
        settings=_device_settings(work_tmp_path),
        runner=FakeProcessRunner(lambda request: _result()),
        working_directory=work_tmp_path,
    )
    handler = FridaStartHandler(toolchain)

    with pytest.raises(ToolExecutionError) as raised:
        handler.execute(
            request=_request("case_test", ToolName.frida, "start"),
            definition=_definition(ToolName.frida, "start", FridaStartArguments),
            arguments=FridaStartArguments(
                package_name="com.example.target",
                spawn=True,
            ),
            run_id="tr_test",
        )

    assert raised.value.code == "device.frida_spawn_not_supported"


def test_frida_start_reuses_running_server(work_tmp_path: Path) -> None:
    def responder(request: ExternalProcessRequest) -> ExternalProcessResult:
        arguments = _adb_arguments(request)
        if arguments == ["devices", "-l"]:
            return _result(_ADB_DEVICES)
        if arguments[-1] == "getprop":
            return _result(_DEVICE_PROPERTIES)
        if request.executable.name == "frida.exe":
            return _result(b"16.7.19\n")
        if arguments[-4:] == ["pm", "list", "packages", "com.example.target"]:
            return _result(b"package:com.example.target\n")
        if "ps" in arguments:
            return _result(b"USER PID NAME\nroot 4242 fs19\n")
        return _result(b"ok\n")

    runner = FakeProcessRunner(responder)
    toolchain = AndroidToolchain(
        settings=_device_settings(work_tmp_path),
        runner=runner,
        working_directory=work_tmp_path,
    )

    result = toolchain.start_frida_server(
        serial=None,
        package_name="com.example.target",
        timeout_ms=5000,
    )

    assert result.already_running is True
    assert all("push" not in _adb_arguments(request) for request in runner.requests)

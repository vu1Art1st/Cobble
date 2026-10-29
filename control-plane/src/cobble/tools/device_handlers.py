"""ADB and Frida handlers behind ToolBroker."""

import re
import shutil
from dataclasses import dataclass
from hashlib import sha256
from pathlib import Path
from threading import Event
from time import sleep
from typing import Protocol, cast
from uuid import uuid4

from pydantic import BaseModel, JsonValue

from cobble.errors import ToolExecutionError
from cobble.settings import DeviceSettings
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.json_values import JsonObject, encode_json_object
from cobble.tools.catalog import ToolActionDefinition
from cobble.tools.contracts import ToolCallRequest, ToolExecutionOutput
from cobble.tools.external_process import (
    ExternalProcessRequest,
    ExternalProcessResult,
)
from cobble.tools.schemas import (
    DeviceInfoArguments,
    DeviceInstallArguments,
    FridaPreflightArguments,
    FridaStartArguments,
)

_APK_MIME_TYPES = frozenset(
    {
        "application/vnd.android.package-archive",
        "application/octet-stream",
    }
)
_MAX_OUTPUT_BYTES = 1_048_576
_PROPERTY_PATTERN = re.compile(r"^\[(?P<name>[^\]]+)\]: \[(?P<value>.*)\]$")
_SERVER_REMOTE_PATH = "/data/local/tmp/fs19"


class ProcessRunner(Protocol):
    """Minimal process runner contract used by device handlers."""

    def run(
        self,
        request: ExternalProcessRequest,
        *,
        cancel_event: Event | None = None,
    ) -> ExternalProcessResult: ...


class AndroidToolHandler(Protocol):
    """Semantic handler contract used by the device registry."""

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput: ...


@dataclass(frozen=True, slots=True)
class AdbDevice:
    """One connected or discovered ADB device."""

    serial: str
    state: str
    details: str


@dataclass(frozen=True, slots=True)
class DeviceSnapshot:
    """Bounded device properties used by handlers."""

    serial: str
    state: str
    properties: dict[str, str]

    @property
    def abi(self) -> str:
        """Return the primary Android ABI."""

        return self.properties.get("ro.product.cpu.abi", "unknown")


@dataclass(frozen=True, slots=True)
class FridaServerInfo:
    """Verified local Android Frida server metadata."""

    path: Path
    sha256: str
    architecture: str


@dataclass(frozen=True, slots=True)
class FridaPreflightResult:
    """Deterministic Frida compatibility result."""

    snapshot: DeviceSnapshot
    frida_version: str
    server: FridaServerInfo
    package_installed: bool | None


@dataclass(frozen=True, slots=True)
class FridaStartResult:
    """Result of starting the Frida server on a device."""

    preflight: FridaPreflightResult
    forward_port: int
    output: str
    already_running: bool


@dataclass(frozen=True, slots=True)
class AdbProcess:
    """One device process visible through ADB."""

    user: str
    pid: str
    name: str


class AndroidToolchain:
    """Run fixed ADB and Frida commands through the external process boundary."""

    def __init__(
        self,
        *,
        settings: DeviceSettings,
        runner: ProcessRunner,
        working_directory: Path,
    ) -> None:
        self._settings = settings
        self._runner = runner
        self._working_directory = working_directory

    def resolve_serial(self, requested: str | None, timeout_ms: int) -> str:
        """Resolve and validate one explicit or uniquely connected device."""

        devices = self.list_devices(timeout_ms)
        serial = requested or self._settings.default_serial
        emulator_serial = f"{self._settings.emulator_host}:{self._settings.emulator_port}"
        if serial is None:
            connected = [device for device in devices if device.state == "device"]
            if len(connected) == 1:
                return connected[0].serial
            if any(device.serial == emulator_serial for device in connected):
                serial = emulator_serial
            else:
                serial = None
        if serial is None:
            if not connected:
                raise ToolExecutionError(
                    code="device.not_connected",
                    message="No ADB device is connected",
                    hint="Start MuMu and verify adb devices before retrying",
                )
            raise ToolExecutionError(
                code="device.serial_required",
                message="More than one ADB device is connected",
            )
        matched = next((device for device in devices if device.serial == serial), None)
        if matched is None:
            raise ToolExecutionError(
                code="device.not_connected",
                message="The requested ADB device is not connected",
            )
        if matched.state != "device":
            raise ToolExecutionError(
                code="device.not_ready",
                message="The requested ADB device is not ready",
                hint=f"Current ADB state is {matched.state}",
            )
        return serial

    def list_devices(self, timeout_ms: int) -> tuple[AdbDevice, ...]:
        """List ADB devices without invoking a host shell."""

        output = self._run_adb(
            ["devices", "-l"],
            timeout_ms=timeout_ms,
            code="device.adb_devices_failed",
            message="ADB device enumeration failed",
        )
        return _parse_adb_devices(output)

    def snapshot(self, serial: str, timeout_ms: int) -> DeviceSnapshot:
        """Read bounded Android properties from one device."""

        output = self._run_adb(
            ["-s", serial, "shell", "getprop"],
            timeout_ms=timeout_ms,
            code="device.adb_getprop_failed",
            message="ADB property read failed",
        )
        return DeviceSnapshot(
            serial=serial,
            state="device",
            properties=_parse_properties(output),
        )

    def package_installed(self, serial: str, package_name: str, timeout_ms: int) -> bool:
        """Check whether a package is visible through the package manager."""

        output = self._run_adb(
            ["-s", serial, "shell", "pm", "list", "packages", package_name],
            timeout_ms=timeout_ms,
            code="device.adb_package_query_failed",
            message="ADB package query failed",
        )
        expected = f"package:{package_name}"
        return any(line.strip() == expected for line in output.splitlines())

    def install_apk(self, *, serial: str, artifact_path: Path, timeout_ms: int) -> str:
        """Install one verified local APK with replacement enabled."""

        result = self._run_raw(
            executable=self._adb_executable(),
            arguments=self._adb_arguments(["-s", serial, "install", "-r", str(artifact_path)]),
            timeout_ms=timeout_ms,
        )
        output = _decode_output(result)
        if result.cancelled:
            raise ToolExecutionError(
                code="device.process_cancelled",
                message="ADB install was cancelled",
                raw_output=output.encode("utf-8"),
            )
        if result.timed_out:
            raise ToolExecutionError(
                code="device.process_timeout",
                message="ADB install timed out",
                raw_output=output.encode("utf-8"),
            )
        if result.exit_code != 0 or "success" not in output.lower():
            raise ToolExecutionError(
                code="device.install_failed",
                message="ADB install command failed",
                raw_output=output.encode("utf-8"),
            )
        return output

    def preflight(
        self,
        *,
        serial: str | None,
        package_name: str | None,
        timeout_ms: int,
    ) -> FridaPreflightResult:
        """Verify Frida CLI, server hash, architecture, and optional package."""

        resolved = self.resolve_serial(serial, timeout_ms)
        snapshot = self.snapshot(resolved, timeout_ms)
        frida_version = self._frida_version(timeout_ms)
        server = self._frida_server_info()
        expected_architecture = _device_architecture(snapshot.abi)
        if expected_architecture != server.architecture:
            raise ToolExecutionError(
                code="device.frida_arch_mismatch",
                message="Frida server architecture does not match the connected device",
                hint=f"Device ABI is {snapshot.abi}",
            )
        package_installed = (
            None
            if package_name is None
            else self.package_installed(resolved, package_name, timeout_ms)
        )
        return FridaPreflightResult(
            snapshot=snapshot,
            frida_version=frida_version,
            server=server,
            package_installed=package_installed,
        )

    def start_frida_server(
        self,
        *,
        serial: str | None,
        package_name: str,
        timeout_ms: int,
    ) -> FridaStartResult:
        """Push, launch, forward, and health-check the configured Frida server."""

        preflight = self.preflight(
            serial=serial,
            package_name=package_name,
            timeout_ms=timeout_ms,
        )
        if preflight.package_installed is not True:
            raise ToolExecutionError(
                code="device.package_not_installed",
                message="The requested package is not installed",
            )
        resolved = preflight.snapshot.serial
        port = self._settings.frida_server_port
        existing = self._server_process(resolved, timeout_ms)
        if existing is not None and existing.user == "root":
            forward_output = self._run_adb(
                ["-s", resolved, "forward", f"tcp:{port}", f"tcp:{port}"],
                timeout_ms=timeout_ms,
                code="device.frida_forward_failed",
                message="ADB Frida port forwarding failed",
            )
            return FridaStartResult(
                preflight=preflight,
                forward_port=port,
                output=forward_output,
                already_running=True,
            )
        if existing is not None:
            self._stop_server(resolved, existing.pid, timeout_ms)
        push_output = self._run_adb(
            ["-s", resolved, "push", str(preflight.server.path), _SERVER_REMOTE_PATH],
            timeout_ms=timeout_ms,
            code="device.frida_push_failed",
            message="Frida server push failed",
        )
        chmod_output = self._run_adb(
            ["-s", resolved, "shell", "chmod", "755", _SERVER_REMOTE_PATH],
            timeout_ms=timeout_ms,
            code="device.frida_chmod_failed",
            message="Frida server permission update failed",
        )
        forward_output = self._run_adb(
            ["-s", resolved, "forward", f"tcp:{port}", f"tcp:{port}"],
            timeout_ms=timeout_ms,
            code="device.frida_forward_failed",
            message="ADB Frida port forwarding failed",
        )
        launch_command = (
            f"su -c 'nohup {_SERVER_REMOTE_PATH} -l 127.0.0.1:{port} >/dev/null 2>&1 &'"
        )
        launch_output = self._run_adb(
            ["-s", resolved, "shell", launch_command],
            timeout_ms=timeout_ms,
            code="device.frida_launch_failed",
            message="Frida server launch failed",
        )
        if not self._wait_for_root_server_process(resolved, timeout_ms):
            raise ToolExecutionError(
                code="device.frida_start_failed",
                message="Frida server did not remain running as root",
            )
        output = "".join((push_output, chmod_output, forward_output, launch_output))
        return FridaStartResult(
            preflight=preflight,
            forward_port=port,
            output=output,
            already_running=False,
        )

    def _frida_version(self, timeout_ms: int) -> str:
        executable = self._settings.frida_executable
        if executable is None:
            raise ToolExecutionError(
                code="device.frida_not_configured",
                message="Frida CLI is not configured",
            )
        output = self._run_checked(
            executable=executable,
            arguments=["--version"],
            timeout_ms=timeout_ms,
            code="device.frida_unavailable",
            message="Frida CLI could not be executed",
        )
        version = output.strip().splitlines()[0] if output.strip() else ""
        if version != self._settings.frida_expected_version:
            raise ToolExecutionError(
                code="device.frida_version_mismatch",
                message="Frida CLI version does not match the project lock",
            )
        return version

    def _frida_server_info(self) -> FridaServerInfo:
        path = self._settings.frida_server_path
        if path is None:
            raise ToolExecutionError(
                code="device.frida_server_not_configured",
                message="Frida Android server is not configured",
            )
        if not path.is_file():
            raise ToolExecutionError(
                code="device.frida_server_missing",
                message="Frida Android server file is missing",
            )
        actual_sha256 = _hash_file(path)
        expected_sha256 = self._settings.frida_server_sha256
        if expected_sha256 is not None and actual_sha256 != expected_sha256:
            raise ToolExecutionError(
                code="device.frida_server_hash_mismatch",
                message="Frida Android server hash does not match the project lock",
            )
        return FridaServerInfo(
            path=path,
            sha256=actual_sha256,
            architecture=_elf_architecture(path),
        )

    def _wait_for_root_server_process(self, serial: str, timeout_ms: int) -> bool:
        for _ in range(5):
            process = self._server_process(serial, timeout_ms)
            if process is not None and process.user == "root":
                return True
            sleep(0.2)
        return False

    def _server_process(self, serial: str, timeout_ms: int) -> AdbProcess | None:
        result = self._run_raw(
            executable=self._adb_executable(),
            arguments=self._adb_arguments(
                ["-s", serial, "shell", "ps", "-A", "-o", "USER,PID,NAME"]
            ),
            timeout_ms=timeout_ms,
        )
        if result.exit_code != 0:
            return None
        output = result.stdout.decode("utf-8", errors="replace")
        for line in output.splitlines():
            parts = line.split()
            if len(parts) >= 3 and parts[-1] == "fs19":
                return AdbProcess(user=parts[0], pid=parts[1], name=parts[2])
        return None

    def _stop_server(self, serial: str, process_id: str, timeout_ms: int) -> None:
        self._run_adb(
            ["-s", serial, "shell", "kill", process_id],
            timeout_ms=timeout_ms,
            code="device.frida_stop_failed",
            message="Non-root Frida server could not be stopped",
        )

    def _run_adb(
        self,
        arguments: list[str],
        *,
        timeout_ms: int,
        code: str = "device.adb_failed",
        message: str = "ADB command failed",
    ) -> str:
        return self._run_checked(
            executable=self._adb_executable(),
            arguments=self._adb_arguments(arguments),
            timeout_ms=timeout_ms,
            code=code,
            message=message,
        )

    def _adb_arguments(self, arguments: list[str]) -> list[str]:
        return ["-P", str(self._settings.adb_server_port), *arguments]

    def _adb_executable(self) -> Path:
        executable = self._settings.adb_executable
        if executable is None:
            raise ToolExecutionError(
                code="device.adb_not_configured",
                message="ADB executable is not configured",
            )
        return executable

    def _run_checked(
        self,
        *,
        executable: Path,
        arguments: list[str],
        timeout_ms: int,
        code: str,
        message: str,
    ) -> str:
        result = self._run_raw(
            executable=executable,
            arguments=arguments,
            timeout_ms=timeout_ms,
        )
        if result.cancelled:
            raise ToolExecutionError(
                code="device.process_cancelled",
                message="External device process was cancelled",
            )
        if result.timed_out:
            raise ToolExecutionError(
                code="device.process_timeout",
                message="External device process timed out",
            )
        if result.exit_code != 0:
            raise ToolExecutionError(code=code, message=message)
        return _decode_output(result)

    def _run_raw(
        self,
        *,
        executable: Path,
        arguments: list[str],
        timeout_ms: int,
    ) -> ExternalProcessResult:
        return self._runner.run(
            ExternalProcessRequest(
                executable=executable,
                arguments=arguments,
                cwd=self._working_directory,
                timeout_ms=timeout_ms,
                max_output_bytes=_MAX_OUTPUT_BYTES,
            )
        )


class DeviceInfoHandler:
    """Return bounded ADB device properties."""

    def __init__(self, toolchain: AndroidToolchain) -> None:
        self._toolchain = toolchain

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del request, run_id
        parsed = DeviceInfoArguments.model_validate(arguments.model_dump())
        timeout_ms = _timeout_ms(None, definition)
        serial = self._toolchain.resolve_serial(parsed.serial, timeout_ms)
        snapshot = self._toolchain.snapshot(serial, timeout_ms)
        properties = snapshot.properties
        facts: dict[str, JsonValue] = {
            "serial": snapshot.serial,
            "abi": snapshot.abi,
            "android_release": properties.get("ro.build.version.release"),
            "sdk": properties.get("ro.build.version.sdk"),
            "manufacturer": properties.get("ro.product.manufacturer"),
            "model": properties.get("ro.product.model"),
        }
        raw = cast(JsonObject, {"serial": serial, "properties": properties})
        summary = (
            f"{facts['manufacturer'] or 'Android'} {facts['model'] or 'device'} "
            f"({snapshot.abi}, Android {facts['android_release'] or 'unknown'})"
        )
        return _json_output(
            summary=summary,
            raw=raw,
            facts=facts,
            preview=(
                f"serial: {serial}",
                f"abi: {snapshot.abi}",
                f"sdk: {facts['sdk'] or 'unknown'}",
            ),
        )


class DeviceInstallHandler:
    """Install one case-scoped APK Artifact through ADB."""

    def __init__(self, toolchain: AndroidToolchain, artifacts: ArtifactStore) -> None:
        self._toolchain = toolchain
        self._artifacts = artifacts

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del run_id
        parsed = DeviceInstallArguments.model_validate(arguments.model_dump())
        artifact = self._artifacts.get(request.case_id, parsed.artifact_id)
        if artifact.mime_type not in _APK_MIME_TYPES:
            raise ToolExecutionError(
                code="device.artifact_not_apk",
                message="Artifact MIME type is not installable as an APK",
            )
        artifact_path = self._artifacts.path_for(request.case_id, parsed.artifact_id)
        timeout_ms = _timeout_ms(request.timeout_ms, definition)
        serial = self._toolchain.resolve_serial(parsed.serial, timeout_ms)
        temporary_apk = artifact_path.with_name(f".{artifact.id}.{uuid4().hex}.apk")
        try:
            shutil.copyfile(artifact_path, temporary_apk)
            output = self._toolchain.install_apk(
                serial=serial,
                artifact_path=temporary_apk,
                timeout_ms=timeout_ms,
            )
        finally:
            temporary_apk.unlink(missing_ok=True)
        facts: dict[str, JsonValue] = {
            "serial": serial,
            "artifact_id": artifact.id,
            "artifact_sha256": artifact.sha256,
            "size_bytes": artifact.size_bytes,
            "installed": True,
        }
        raw = cast(
            JsonObject,
            {
                **facts,
                "output": output,
            },
        )
        return _json_output(
            summary=f"Installed APK Artifact {artifact.id} on {serial}",
            raw=raw,
            facts=facts,
            preview=(f"artifact: {artifact.id}", f"serial: {serial}", "install: success"),
        )


class FridaPreflightHandler:
    """Validate Frida CLI, server, device ABI, and optional package."""

    def __init__(self, toolchain: AndroidToolchain) -> None:
        self._toolchain = toolchain

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del request, run_id
        parsed = FridaPreflightArguments.model_validate(arguments.model_dump())
        timeout_ms = _timeout_ms(None, definition)
        result = self._toolchain.preflight(
            serial=parsed.serial,
            package_name=parsed.package_name,
            timeout_ms=timeout_ms,
        )
        facts = _frida_facts(result)
        raw = cast(
            JsonObject,
            {
                **facts,
                "device_properties": result.snapshot.properties,
            },
        )
        return _json_output(
            summary=(
                f"Frida {result.frida_version} is compatible with "
                f"{result.snapshot.serial} ({result.snapshot.abi})"
            ),
            raw=raw,
            facts=facts,
            preview=(
                f"serial: {result.snapshot.serial}",
                f"abi: {result.snapshot.abi}",
                f"frida: {result.frida_version}",
                f"server: {result.server.architecture}",
            ),
        )


class FridaStartHandler:
    """Start the locked Frida Android server for one package."""

    def __init__(self, toolchain: AndroidToolchain) -> None:
        self._toolchain = toolchain

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del run_id
        parsed = FridaStartArguments.model_validate(arguments.model_dump())
        if parsed.spawn:
            raise ToolExecutionError(
                code="device.frida_spawn_not_supported",
                message="Persistent spawn sessions are not supported by this handler",
                hint="Start Frida server first; spawn support requires a managed session",
            )
        timeout_ms = _timeout_ms(request.timeout_ms, definition)
        result = self._toolchain.start_frida_server(
            serial=parsed.serial,
            package_name=parsed.package_name,
            timeout_ms=timeout_ms,
        )
        facts = _frida_facts(result.preflight)
        facts.update(
            {
                "forward_port": result.forward_port,
                "server_running": True,
                "already_running": result.already_running,
            }
        )
        raw = cast(
            JsonObject,
            {
                **facts,
                "output": result.output,
            },
        )
        return _json_output(
            summary=(
                f"Frida server {result.preflight.frida_version} started on "
                f"{result.preflight.snapshot.serial}:{result.forward_port}"
            ),
            raw=raw,
            facts=facts,
            preview=(
                f"serial: {result.preflight.snapshot.serial}",
                f"package: {parsed.package_name}",
                f"port: {result.forward_port}",
            ),
        )


def device_handlers(
    *,
    settings: DeviceSettings,
    runner: ProcessRunner,
    artifacts: ArtifactStore,
    working_directory: Path,
) -> dict[tuple[str, str], AndroidToolHandler]:
    """Build ADB and Frida handlers for ToolBroker registration."""

    toolchain = AndroidToolchain(
        settings=settings,
        runner=runner,
        working_directory=working_directory,
    )
    return {
        ("device", "info"): DeviceInfoHandler(toolchain),
        ("device", "install"): DeviceInstallHandler(toolchain, artifacts),
        ("frida", "preflight"): FridaPreflightHandler(toolchain),
        ("frida", "start"): FridaStartHandler(toolchain),
    }


def _parse_adb_devices(output: str) -> tuple[AdbDevice, ...]:
    devices: list[AdbDevice] = []
    for line in output.splitlines():
        stripped = line.strip()
        if not stripped or stripped.startswith("List of devices"):
            continue
        parts = stripped.split(maxsplit=2)
        if len(parts) < 2:
            continue
        devices.append(
            AdbDevice(
                serial=parts[0],
                state=parts[1],
                details=parts[2] if len(parts) == 3 else "",
            )
        )
    return tuple(devices)


def _parse_properties(output: str) -> dict[str, str]:
    properties: dict[str, str] = {}
    for line in output.splitlines():
        matched = _PROPERTY_PATTERN.match(line.strip())
        if matched is not None:
            properties[matched.group("name")] = matched.group("value")
    return properties


def _device_architecture(abi: str) -> str:
    if abi == "x86_64":
        return "x86_64"
    if abi == "x86":
        return "x86"
    if abi == "arm64-v8a":
        return "AArch64"
    if abi == "armeabi-v7a":
        return "ARM"
    raise ToolExecutionError(
        code="device.abi_unsupported",
        message="Connected device ABI is not supported",
    )


def _elf_architecture(path: Path) -> str:
    try:
        with path.open("rb") as file_handle:
            header = file_handle.read(20)
    except OSError as exc:
        raise ToolExecutionError(
            code="device.frida_server_unreadable",
            message="Frida Android server could not be read",
        ) from exc
    if len(header) < 20 or header[:4] != b"\x7fELF":
        raise ToolExecutionError(
            code="device.frida_server_invalid",
            message="Frida Android server is not an ELF file",
        )
    machine = int.from_bytes(header[18:20], "little")
    return {
        3: "x86",
        40: "ARM",
        62: "x86_64",
        183: "AArch64",
    }.get(machine, "unknown")


def _hash_file(path: Path) -> str:
    digest = sha256()
    try:
        with path.open("rb") as file_handle:
            for block in iter(lambda: file_handle.read(1024 * 1024), b""):
                digest.update(block)
    except OSError as exc:
        raise ToolExecutionError(
            code="device.frida_server_unreadable",
            message="Frida Android server could not be read",
        ) from exc
    return digest.hexdigest()


def _decode_output(result: ExternalProcessResult) -> str:
    combined = result.stdout + result.stderr
    return combined.decode("utf-8", errors="replace")


def _frida_facts(result: FridaPreflightResult) -> dict[str, JsonValue]:
    return {
        "serial": result.snapshot.serial,
        "abi": result.snapshot.abi,
        "frida_version": result.frida_version,
        "server_architecture": result.server.architecture,
        "server_sha256": result.server.sha256,
        "package_installed": result.package_installed,
    }


def _timeout_ms(request_timeout_ms: int | None, definition: ToolActionDefinition) -> int:
    return request_timeout_ms or definition.timeout_ms


def _json_output(
    *,
    summary: str,
    raw: JsonObject,
    facts: dict[str, JsonValue],
    preview: tuple[str, ...],
) -> ToolExecutionOutput:
    raw_json = encode_json_object(raw)[0].encode("utf-8")
    return ToolExecutionOutput(
        summary=summary,
        facts=facts,
        raw_output=raw_json,
        raw_mime_type="application/json",
        preview=preview,
    )

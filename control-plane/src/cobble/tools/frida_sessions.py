"""Managed Frida attach and spawn sessions."""

import json
import re
import time
from dataclasses import dataclass
from pathlib import Path
from threading import Lock, RLock, Thread
from typing import Literal, Protocol, cast
from uuid import uuid4

from pydantic import BaseModel, JsonValue

from cobble.errors import ToolExecutionError
from cobble.settings import DeviceSettings
from cobble.storage.artifacts import ArtifactRecord
from cobble.storage.json_values import JsonObject, encode_json_object
from cobble.storage.leases import LeaseRepository
from cobble.storage.values import utc_now_text
from cobble.tools.catalog import ToolActionDefinition
from cobble.tools.contracts import ToolCallRequest, ToolExecutionOutput
from cobble.tools.device_handlers import AndroidToolchain
from cobble.tools.external_process import (
    ExternalProcessRequest,
    ExternalProcessResult,
)
from cobble.tools.frida_templates import FridaTemplateRegistry
from cobble.tools.schemas import (
    FridaAttachArguments,
    FridaJavaSmokeArguments,
    FridaPsArguments,
    FridaSessionArguments,
    FridaSpawnArguments,
    FridaSpawnTemplateArguments,
    FridaStopArguments,
)

_LANE = "device"
_SMOKE_PID_PATTERN = re.compile(r"'pid'\s*:\s*(\d+)")


@dataclass(frozen=True, slots=True)
class FridaProcessInfo:
    """One application visible through frida-ps."""

    pid: int
    name: str
    identifier: str


class FridaToolHandler(Protocol):
    """Semantic handler contract used by the Frida session registry."""

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput: ...


class ManagedProcess(Protocol):
    """Long-running process contract used by Frida sessions."""

    @property
    def pid(self) -> int: ...

    def running(self) -> bool: ...

    def output(self) -> bytes: ...

    def truncated(self) -> bool: ...

    def stop(self) -> ExternalProcessResult: ...

    def collect(self) -> ExternalProcessResult: ...


class FridaProcessRunner(Protocol):
    """Process runner contract used by Frida sessions."""

    def run(self, request: ExternalProcessRequest) -> ExternalProcessResult: ...

    def start(self, request: ExternalProcessRequest) -> ManagedProcess: ...


class SessionArtifactSink(Protocol):
    """Case-scoped artifact writer used for incremental session output."""

    def put_bytes(
        self,
        *,
        case_id: str,
        content: bytes,
        mime_type: str,
        source_kind: str,
    ) -> ArtifactRecord: ...


class SessionRunLinker(Protocol):
    """Tool Run artifact linker used by session streaming."""

    def link_artifact(
        self,
        *,
        run_id: str,
        artifact_id: str,
        ordinal: int,
    ) -> None: ...


@dataclass(slots=True)
class FridaSession:
    """Live managed Frida CLI session."""

    session_id: str
    case_id: str
    task_id: str | None
    mode: Literal["attach", "spawn"]
    template_id: str
    package_name: str
    serial: str
    target_pid: int | None
    lease_owner_run_id: str
    started_at: str
    process: ManagedProcess
    log_path: Path
    capture_lock: Lock
    output_offset: int = 0
    artifact_ordinal: int = 1
    artifact_ids: tuple[str, ...] = ()


@dataclass(frozen=True, slots=True)
class FridaSessionSnapshot:
    """Bounded session state returned by handlers."""

    session_id: str
    case_id: str
    task_id: str | None
    mode: str
    template_id: str
    package_name: str
    serial: str
    target_pid: int | None
    process_pid: int
    status: str
    output: str
    output_truncated: bool
    reused: bool
    artifact_ids: tuple[str, ...]
    started_at: str


class FridaSessionManager:
    """Own long-running Frida CLI processes and their DeviceLane leases."""

    def __init__(
        self,
        *,
        settings: DeviceSettings,
        runner: FridaProcessRunner,
        leases: LeaseRepository,
        templates: FridaTemplateRegistry,
        artifacts: SessionArtifactSink | None,
        runs: SessionRunLinker | None,
        working_directory: Path,
        max_output_bytes: int,
    ) -> None:
        self._settings = settings
        self._runner = runner
        self._leases = leases
        self._templates = templates
        self._artifacts = artifacts
        self._runs = runs
        self._working_directory = working_directory
        self._max_output_bytes = max_output_bytes
        self._lock = RLock()
        self._sessions: dict[str, FridaSession] = {}
        self._stopped: dict[str, FridaSessionSnapshot] = {}
        self._closed = False

    @property
    def working_directory(self) -> Path:
        """Return the allowlisted Frida process working directory."""

        return self._working_directory

    @property
    def max_output_bytes(self) -> int:
        """Return the configured bounded process output size."""

        return self._max_output_bytes

    @property
    def frida_host(self) -> str:
        """Return the configured loopback Frida server endpoint."""

        return self._frida_host()

    def list_applications(self, timeout_ms: int) -> tuple[FridaProcessInfo, ...]:
        """List applications through the running Frida server."""

        executable = self._settings.frida_ps_executable
        if executable is None:
            raise ToolExecutionError(
                code="device.frida_ps_not_configured",
                message="frida-ps executable is not configured",
            )
        result = self._runner.run(
            ExternalProcessRequest(
                executable=executable,
                arguments=[
                    "-H",
                    self._frida_host(),
                    "-a",
                    "-j",
                    "-e",
                ],
                cwd=self._working_directory,
                timeout_ms=timeout_ms,
                max_output_bytes=self._max_output_bytes,
            )
        )
        if result.timed_out:
            raise ToolExecutionError(
                code="device.frida_ps_timeout",
                message="Frida application enumeration timed out",
            )
        if result.exit_code != 0:
            raise ToolExecutionError(
                code="device.frida_server_unavailable",
                message="Frida server is not reachable",
                hint="Run frida.start before opening a session",
            )
        return _parse_applications(result.stdout)

    def start_spawn(
        self,
        *,
        case_id: str,
        task_id: str | None,
        run_id: str,
        serial: str,
        package_name: str,
        timeout_ms: int,
        template_id: str = "heartbeat",
        required_output: bytes | None = None,
    ) -> FridaSessionSnapshot:
        """Spawn a package under a managed Frida CLI session."""

        return self._start(
            case_id=case_id,
            task_id=task_id,
            run_id=run_id,
            serial=serial,
            package_name=package_name,
            template_id=template_id,
            mode="spawn",
            timeout_ms=timeout_ms,
            required_output=required_output,
        )

    def start_attach(
        self,
        *,
        case_id: str,
        task_id: str | None,
        run_id: str,
        serial: str,
        package_name: str,
        timeout_ms: int,
        template_id: str = "heartbeat",
        required_output: bytes | None = None,
    ) -> FridaSessionSnapshot:
        """Attach to an already running package under Frida CLI control."""

        return self._start(
            case_id=case_id,
            task_id=task_id,
            run_id=run_id,
            serial=serial,
            package_name=package_name,
            template_id=template_id,
            mode="attach",
            timeout_ms=timeout_ms,
            required_output=required_output,
        )

    def stop(self, session_id: str) -> FridaSessionSnapshot:
        """Stop one session and release its retained lease."""

        with self._lock:
            stopped = self._stopped.get(session_id)
            if stopped is not None:
                return stopped
            session = self._sessions.pop(session_id, None)
        if session is None:
            raise ToolExecutionError(
                code="device.frida_session_not_found",
                message="Managed Frida session was not found",
            )
        result = session.process.stop()
        self._capture_output(session)
        session.log_path.unlink(missing_ok=True)
        self._release_lease(session)
        snapshot = _session_result(session, result, status="stopped", reused=False)
        with self._lock:
            self._stopped[session_id] = snapshot
        return snapshot

    def read_session(self, session_id: str) -> FridaSessionSnapshot:
        """Return current session status and incrementally captured output."""

        with self._lock:
            stopped = self._stopped.get(session_id)
            if stopped is not None:
                return stopped
            session = self._sessions.get(session_id)
        if session is None:
            raise ToolExecutionError(
                code="device.frida_session_not_found",
                message="Managed Frida session was not found",
            )
        self._capture_output(session)
        return _session_result(
            session,
            None,
            status="running" if session.process.running() else "exited",
            reused=False,
        )

    def list_sessions(self, *, case_id: str) -> tuple[FridaSessionSnapshot, ...]:
        """List active and stopped sessions inside one case."""

        with self._lock:
            snapshots = {
                snapshot.session_id: snapshot
                for snapshot in self._stopped.values()
                if snapshot.case_id == case_id
            }
            for session in self._sessions.values():
                if session.case_id == case_id:
                    snapshots[session.session_id] = _session_result(
                        session,
                        None,
                        status="running" if session.process.running() else "exited",
                        reused=False,
                    )
        return tuple(
            sorted(
                snapshots.values(),
                key=lambda snapshot: (snapshot.started_at, snapshot.session_id),
                reverse=True,
            )
        )

    def get_session(self, *, case_id: str, session_id: str) -> FridaSessionSnapshot:
        """Read one case-scoped session without triggering new output capture."""

        with self._lock:
            stopped = self._stopped.get(session_id)
            if stopped is not None and stopped.case_id == case_id:
                return stopped
            session = self._sessions.get(session_id)
        if session is None or session.case_id != case_id:
            raise ToolExecutionError(
                code="device.frida_session_not_found",
                message="Managed Frida session was not found in this case",
            )
        self._capture_output(session)
        return _session_result(
            session,
            None,
            status="running" if session.process.running() else "exited",
            reused=False,
        )

    def close(self) -> None:
        """Stop all live sessions and release their leases."""

        with self._lock:
            if self._closed:
                return
            self._closed = True
            session_ids = tuple(self._sessions)
        for session_id in session_ids:
            try:
                self.stop(session_id)
            except ToolExecutionError:
                continue

    def _start(
        self,
        *,
        case_id: str,
        task_id: str | None,
        run_id: str,
        serial: str,
        package_name: str,
        template_id: str,
        mode: Literal["attach", "spawn"],
        timeout_ms: int,
        required_output: bytes | None,
    ) -> FridaSessionSnapshot:
        applications = self.list_applications(timeout_ms)
        existing = self._find_existing(
            case_id=case_id,
            serial=serial,
            package_name=package_name,
            template_id=template_id,
            mode=mode,
        )
        if existing is not None:
            return _session_result(
                existing,
                None,
                status="running",
                reused=True,
            )
        self._assert_serial_available(serial)
        known_pids = {
            application.pid
            for application in applications
            if application.identifier == package_name
        }
        target_pid = _find_application(applications, package_name).pid if mode == "attach" else None
        executable = self._settings.frida_executable
        if executable is None:
            raise ToolExecutionError(
                code="device.frida_not_configured",
                message="Frida CLI is not configured",
            )
        session_id = f"fs_{uuid4().hex}"
        log_path = self._session_log_path(session_id)
        arguments = self._session_arguments(
            mode=mode,
            package_name=package_name,
            target_pid=target_pid,
            template_id=template_id,
            log_path=log_path,
        )
        self._leases.acquire(
            lane_key=_LANE,
            owner_run_id=run_id,
            case_id=case_id,
            ttl_ms=self._settings.frida_session_lease_seconds * 1000,
        )
        process: ManagedProcess | None = None
        try:
            process = self._runner.start(
                ExternalProcessRequest(
                    executable=executable,
                    arguments=arguments,
                    cwd=self._working_directory,
                    timeout_ms=timeout_ms,
                    max_output_bytes=self._max_output_bytes,
                )
            )
            self._wait_until_stable(process)
            if required_output is not None:
                self._wait_for_output(process, required_output)
            if mode == "spawn":
                target_pid = self._spawned_target_pid(
                    package_name=package_name,
                    known_pids=known_pids,
                    timeout_ms=timeout_ms,
                )
        except ToolExecutionError:
            if process is not None and process.running():
                process.stop()
            self._leases.release(lane_key=_LANE, owner_run_id=run_id)
            raise
        if process is None:
            self._leases.release(lane_key=_LANE, owner_run_id=run_id)
            raise ToolExecutionError(
                code="device.frida_session_start_failed",
                message="Frida session process was not created",
            )
        session = FridaSession(
            session_id=session_id,
            case_id=case_id,
            task_id=task_id,
            mode=mode,
            template_id=template_id,
            package_name=package_name,
            serial=serial,
            target_pid=target_pid,
            lease_owner_run_id=run_id,
            started_at=utc_now_text(),
            process=process,
            log_path=log_path,
            capture_lock=Lock(),
        )
        with self._lock:
            self._sessions[session_id] = session
        Thread(
            target=self._watch_session,
            args=(session_id,),
            daemon=True,
            name=f"frida-session-{session_id}",
        ).start()
        return _session_result(session, None, status="running", reused=False)

    def _spawned_target_pid(
        self,
        *,
        package_name: str,
        known_pids: set[int],
        timeout_ms: int,
    ) -> int | None:
        try:
            applications = self.list_applications(timeout_ms)
        except ToolExecutionError:
            return None
        new_pids = {
            application.pid
            for application in applications
            if application.identifier == package_name and application.pid not in known_pids
        }
        return next(iter(new_pids)) if len(new_pids) == 1 else None

    def _watch_session(self, session_id: str) -> None:
        while True:
            with self._lock:
                if self._closed:
                    return
                session = self._sessions.get(session_id)
            if session is None:
                return
            self._capture_output(session)
            if session.process.running():
                time.sleep(0.25)
                continue
            with self._lock:
                current = self._sessions.pop(session_id, None)
            if current is None:
                return
            result = current.process.collect()
            self._capture_output(current)
            current.log_path.unlink(missing_ok=True)
            self._release_lease(current)
            with self._lock:
                self._stopped[session_id] = _session_result(
                    current,
                    result,
                    status="exited",
                    reused=False,
                )
            return

    def _capture_output(self, session: FridaSession) -> None:
        with session.capture_lock:
            output = _session_output_bytes(session)
            if len(output) <= session.output_offset:
                return
            delta = output[session.output_offset :]
            if self._artifacts is None or self._runs is None:
                session.output_offset = len(output)
                return
            artifact = self._artifacts.put_bytes(
                case_id=session.case_id,
                content=delta,
                mime_type="text/plain",
                source_kind="frida.session",
            )
            self._runs.link_artifact(
                run_id=session.lease_owner_run_id,
                artifact_id=artifact.id,
                ordinal=session.artifact_ordinal,
            )
            session.output_offset = len(output)
            session.artifact_ordinal += 1
            session.artifact_ids = (*session.artifact_ids, artifact.id)

    def _wait_until_stable(self, process: ManagedProcess) -> None:
        deadline = time.monotonic() + self._settings.frida_session_ready_seconds
        while time.monotonic() < deadline:
            if not process.running():
                result = process.collect()
                output = _decode_output(result.stdout, result.stderr)
                raise ToolExecutionError(
                    code="device.frida_session_exited",
                    message="Frida session exited before becoming ready",
                    hint=output[:500] or None,
                )
            time.sleep(0.05)

    def _wait_for_output(
        self,
        process: ManagedProcess,
        required_output: bytes,
    ) -> None:
        deadline = time.monotonic() + self._settings.frida_java_smoke_timeout_seconds
        while time.monotonic() < deadline:
            if required_output in process.output():
                return
            if not process.running():
                break
            time.sleep(0.05)
        raise ToolExecutionError(
            code="device.frida_smoke_failed",
            message="Frida smoke script did not report its expected marker",
        )

    def _session_arguments(
        self,
        *,
        mode: Literal["attach", "spawn"],
        package_name: str,
        target_pid: int | None,
        template_id: str,
        log_path: Path,
    ) -> list[str]:
        script = self._templates.load_script(template_id)
        common = [
            "-H",
            self._frida_host(),
            "-o",
            str(log_path),
            "-e",
            script,
            "--exit-on-error",
            "--no-auto-reload",
        ]
        if mode == "attach":
            if target_pid is None:
                raise ToolExecutionError(
                    code="device.package_not_running",
                    message="The requested package is not running",
                )
            return [*common[:2], "-p", str(target_pid), *common[2:]]
        return [
            *common[:2],
            "-f",
            package_name,
            "--kill-on-exit",
            *common[2:],
        ]

    def _session_log_path(self, session_id: str) -> Path:
        log_directory = self._working_directory / "frida-sessions"
        log_directory.mkdir(parents=True, exist_ok=True)
        return log_directory / f"{session_id}.log"

    def _find_existing(
        self,
        *,
        case_id: str,
        serial: str,
        package_name: str,
        mode: Literal["attach", "spawn"],
        template_id: str,
    ) -> FridaSession | None:
        with self._lock:
            for session in self._sessions.values():
                if (
                    session.case_id == case_id
                    and session.serial == serial
                    and session.package_name == package_name
                    and session.mode == mode
                    and session.template_id == template_id
                ):
                    return session
        return None

    def _assert_serial_available(self, serial: str) -> None:
        with self._lock:
            if any(session.serial == serial for session in self._sessions.values()):
                raise ToolExecutionError(
                    code="device.frida_session_conflict",
                    message="Another Frida session already owns this device",
                )

    def _release_lease(self, session: FridaSession) -> None:
        self._leases.release(
            lane_key=_LANE,
            owner_run_id=session.lease_owner_run_id,
        )

    def _frida_host(self) -> str:
        return f"{self._settings.emulator_host}:{self._settings.frida_server_port}"


class FridaPsHandler:
    """List applications visible through the running Frida server."""

    def __init__(self, toolchain: AndroidToolchain, manager: FridaSessionManager) -> None:
        self._toolchain = toolchain
        self._manager = manager

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del request, run_id
        parsed = FridaPsArguments.model_validate(arguments.model_dump())
        serial = self._toolchain.resolve_serial(parsed.serial, definition.timeout_ms)
        applications = self._manager.list_applications(definition.timeout_ms)
        raw_items: list[JsonValue] = [
            {
                "pid": application.pid,
                "name": application.name,
                "identifier": application.identifier,
            }
            for application in applications
        ]
        facts: dict[str, JsonValue] = {
            "serial": serial,
            "application_count": len(applications),
        }
        return _json_output(
            summary=f"Frida listed {len(applications)} applications",
            raw={"applications": raw_items},
            facts=facts,
            preview=tuple(
                f"{application.pid} {application.identifier}" for application in applications[:20]
            ),
        )


class FridaSpawnHandler:
    """Start one managed Frida spawn session."""

    def __init__(self, toolchain: AndroidToolchain, manager: FridaSessionManager) -> None:
        self._toolchain = toolchain
        self._manager = manager

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        parsed = FridaSpawnArguments.model_validate(arguments.model_dump())
        serial = self._toolchain.resolve_serial(parsed.serial, definition.timeout_ms)
        self._toolchain.preflight(
            serial=serial,
            package_name=parsed.package_name,
            timeout_ms=definition.timeout_ms,
        )
        session = self._manager.start_spawn(
            case_id=request.case_id,
            task_id=request.task_id,
            run_id=run_id,
            serial=serial,
            package_name=parsed.package_name,
            timeout_ms=definition.timeout_ms,
        )
        return _session_output(session, retain_lease=not session.reused)


class FridaAttachHandler:
    """Start one managed Frida attach session."""

    def __init__(self, toolchain: AndroidToolchain, manager: FridaSessionManager) -> None:
        self._toolchain = toolchain
        self._manager = manager

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        parsed = FridaAttachArguments.model_validate(arguments.model_dump())
        serial = self._toolchain.resolve_serial(parsed.serial, definition.timeout_ms)
        self._toolchain.preflight(
            serial=serial,
            package_name=parsed.package_name,
            timeout_ms=definition.timeout_ms,
        )
        session = self._manager.start_attach(
            case_id=request.case_id,
            task_id=request.task_id,
            run_id=run_id,
            serial=serial,
            package_name=parsed.package_name,
            timeout_ms=definition.timeout_ms,
        )
        return _session_output(session, retain_lease=not session.reused)


class FridaSpawnTemplateHandler:
    """Start one managed spawn session from a locked template."""

    def __init__(self, toolchain: AndroidToolchain, manager: FridaSessionManager) -> None:
        self._toolchain = toolchain
        self._manager = manager

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        parsed = FridaSpawnTemplateArguments.model_validate(arguments.model_dump())
        serial = self._toolchain.resolve_serial(parsed.serial, definition.timeout_ms)
        self._toolchain.preflight(
            serial=serial,
            package_name=parsed.package_name,
            timeout_ms=definition.timeout_ms,
        )
        session = self._manager.start_spawn(
            case_id=request.case_id,
            task_id=request.task_id,
            run_id=run_id,
            serial=serial,
            package_name=parsed.package_name,
            timeout_ms=definition.timeout_ms,
            template_id=parsed.template_id,
        )
        return _session_output(session, retain_lease=not session.reused)


class FridaStopHandler:
    """Stop one managed Frida session."""

    def __init__(self, manager: FridaSessionManager) -> None:
        self._manager = manager

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del request, definition, run_id
        parsed = FridaStopArguments.model_validate(arguments.model_dump())
        session = self._manager.stop(parsed.session_id)
        return _session_output(session, retain_lease=False)


class FridaSessionHandler:
    """Return current status and incrementally captured session output."""

    def __init__(self, manager: FridaSessionManager) -> None:
        self._manager = manager

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del request, definition, run_id
        parsed = FridaSessionArguments.model_validate(arguments.model_dump())
        session = self._manager.read_session(parsed.session_id)
        return _session_output(session, retain_lease=False)


class FridaJavaSmokeHandler:
    """Run one bounded smoke script with the fixed Java template."""

    def __init__(
        self,
        toolchain: AndroidToolchain,
        manager: FridaSessionManager,
        runner: FridaProcessRunner,
        settings: DeviceSettings,
        templates: FridaTemplateRegistry,
    ) -> None:
        self._toolchain = toolchain
        self._manager = manager
        self._runner = runner
        self._settings = settings
        self._templates = templates

    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        parsed = FridaJavaSmokeArguments.model_validate(arguments.model_dump())
        serial = self._toolchain.resolve_serial(parsed.serial, definition.timeout_ms)
        self._toolchain.preflight(
            serial=serial,
            package_name=parsed.package_name,
            timeout_ms=definition.timeout_ms,
        )
        target_pid = (
            _find_application(
                self._manager.list_applications(definition.timeout_ms),
                parsed.package_name,
            ).pid
            if parsed.mode == "attach"
            else None
        )
        process_arguments = self._smoke_arguments(
            mode=parsed.mode,
            package_name=parsed.package_name,
            target_pid=target_pid,
        )
        executable = self._settings.frida_executable
        if executable is None:
            raise ToolExecutionError(
                code="device.frida_not_configured",
                message="Frida CLI is not configured",
            )
        result = self._runner.run(
            ExternalProcessRequest(
                executable=executable,
                arguments=process_arguments,
                cwd=self._manager.working_directory,
                timeout_ms=definition.timeout_ms,
                max_output_bytes=self._manager.max_output_bytes,
            )
        )
        output = _decode_output(result.stdout, result.stderr)
        if result.timed_out:
            raise ToolExecutionError(
                code="device.frida_smoke_timeout",
                message="Frida Java smoke timed out",
            )
        if result.exit_code != 0:
            raise ToolExecutionError(
                code="device.frida_smoke_failed",
                message="Frida Java smoke process failed",
                hint=output[-500:] or None,
            )
        if "cobble.java_smoke" not in output:
            raise ToolExecutionError(
                code="device.frida_smoke_failed",
                message="Frida Java smoke did not report its expected marker",
                hint=output[-500:] or None,
            )
        target_pid = target_pid or _smoke_pid(output)
        facts: dict[str, JsonValue] = {
            "mode": parsed.mode,
            "package_name": parsed.package_name,
            "serial": serial,
            "target_pid": target_pid,
            "smoke_marker": "cobble.java_smoke",
        }
        return _json_output(
            summary=f"Java smoke passed for {parsed.package_name}",
            raw=cast(JsonObject, {**facts, "output": output}),
            facts=facts,
            preview=(
                f"package: {parsed.package_name}",
                f"mode: {parsed.mode}",
                "java-smoke: passed",
            ),
        )

    def _smoke_arguments(
        self,
        *,
        mode: str,
        package_name: str,
        target_pid: int | None,
    ) -> list[str]:
        executable = self._settings.frida_executable
        if executable is None:
            raise ToolExecutionError(
                code="device.frida_not_configured",
                message="Frida CLI is not configured",
            )
        script = self._templates.load_script("java_smoke")
        arguments = [
            "-H",
            self._manager.frida_host,
            "-q",
            "-t",
            f"{self._settings.frida_java_smoke_timeout_seconds:.1f}",
        ]
        if mode == "attach":
            if target_pid is None:
                raise ToolExecutionError(
                    code="device.package_not_running",
                    message="The requested package is not running",
                )
            arguments.extend(["-p", str(target_pid)])
        else:
            arguments.extend(["-f", package_name, "--kill-on-exit"])
        arguments.extend(
            [
                "-e",
                script,
                "--exit-on-error",
                "--no-auto-reload",
            ]
        )
        return arguments


def frida_session_handlers(
    *,
    toolchain: AndroidToolchain,
    manager: FridaSessionManager,
    runner: FridaProcessRunner,
    settings: DeviceSettings,
    templates: FridaTemplateRegistry,
) -> dict[tuple[str, str], FridaToolHandler]:
    """Build semantic Frida session handlers."""

    return {
        ("frida", "ps"): FridaPsHandler(toolchain, manager),
        ("frida", "spawn"): FridaSpawnHandler(toolchain, manager),
        ("frida", "attach"): FridaAttachHandler(toolchain, manager),
        ("frida", "spawn_template"): FridaSpawnTemplateHandler(toolchain, manager),
        ("frida", "stop"): FridaStopHandler(manager),
        ("frida", "session"): FridaSessionHandler(manager),
        ("frida", "java_smoke"): FridaJavaSmokeHandler(
            toolchain,
            manager,
            runner,
            settings,
            templates,
        ),
    }


def _parse_applications(content: bytes) -> tuple[FridaProcessInfo, ...]:
    try:
        loaded = cast(object, json.loads(content.decode("utf-8")))
    except (UnicodeDecodeError, json.JSONDecodeError) as exc:
        raise ToolExecutionError(
            code="device.frida_ps_invalid",
            message="frida-ps returned invalid JSON",
        ) from exc
    if not isinstance(loaded, list):
        raise ToolExecutionError(
            code="device.frida_ps_invalid",
            message="frida-ps returned an unexpected payload",
        )
    applications: list[FridaProcessInfo] = []
    for item in loaded:
        if not isinstance(item, dict):
            continue
        pid = item.get("pid")
        name = item.get("name")
        identifier = item.get("identifier")
        if isinstance(pid, int) and isinstance(name, str) and isinstance(identifier, str):
            applications.append(FridaProcessInfo(pid=pid, name=name, identifier=identifier))
    return tuple(applications)


def _find_application(
    applications: tuple[FridaProcessInfo, ...],
    package_name: str,
) -> FridaProcessInfo:
    for application in applications:
        if application.identifier == package_name:
            return application
    raise ToolExecutionError(
        code="device.package_not_running",
        message="The requested package is not running",
    )


def _session_result(
    session: FridaSession,
    result: ExternalProcessResult | None,
    *,
    status: str,
    reused: bool,
) -> FridaSessionSnapshot:
    output = (
        _decode_output(_session_output_bytes(session), b"")[-4000:]
        if result is None
        else _decode_output(result.stdout, result.stderr)
    )
    return FridaSessionSnapshot(
        session_id=session.session_id,
        case_id=session.case_id,
        task_id=session.task_id,
        mode=session.mode,
        template_id=session.template_id,
        package_name=session.package_name,
        serial=session.serial,
        target_pid=session.target_pid,
        process_pid=session.process.pid,
        status=status,
        output=output,
        output_truncated=(
            session.process.truncated() if result is None else result.output_truncated
        ),
        reused=reused,
        artifact_ids=session.artifact_ids,
        started_at=session.started_at,
    )


def _session_output(
    session: FridaSessionSnapshot,
    *,
    retain_lease: bool,
) -> ToolExecutionOutput:
    facts: dict[str, JsonValue] = {
        "session_id": session.session_id,
        "mode": session.mode,
        "template_id": session.template_id,
        "package_name": session.package_name,
        "serial": session.serial,
        "target_pid": session.target_pid,
        "process_pid": session.process_pid,
        "status": session.status,
        "reused": session.reused,
        "artifact_ids": list(session.artifact_ids),
    }
    return ToolExecutionOutput(
        summary=(
            f"Frida {session.mode} session {session.session_id} is "
            f"{session.status} for {session.package_name}"
        ),
        facts=facts,
        raw_output=encode_json_object(cast(JsonObject, {**facts, "output": session.output}))[
            0
        ].encode("utf-8"),
        raw_mime_type="application/json",
        preview=(
            f"session: {session.session_id}",
            f"mode: {session.mode}",
            f"package: {session.package_name}",
        ),
        retain_writer_lease=retain_lease,
    )


def _decode_output(stdout: bytes, stderr: bytes) -> str:
    return (stdout + stderr).decode("utf-8", errors="replace")


def _session_output_bytes(session: FridaSession) -> bytes:
    log_output = session.log_path.read_bytes() if session.log_path.is_file() else b""
    process_output = session.process.output()
    return log_output if len(log_output) >= len(process_output) else process_output


def _smoke_pid(output: str) -> int | None:
    matched = _SMOKE_PID_PATTERN.search(output)
    return None if matched is None else int(matched.group(1))


def _json_output(
    *,
    summary: str,
    raw: JsonObject,
    facts: dict[str, JsonValue],
    preview: tuple[str, ...],
) -> ToolExecutionOutput:
    return ToolExecutionOutput(
        summary=summary,
        facts=facts,
        raw_output=encode_json_object(raw)[0].encode("utf-8"),
        raw_mime_type="application/json",
        preview=preview,
    )

"""Bounded external process execution without a shell."""

import os
import signal
import subprocess
import sys
import time
from contextlib import suppress
from dataclasses import dataclass
from pathlib import Path
from threading import Event, Lock, Thread
from typing import IO

from pydantic import BaseModel, ConfigDict, Field, field_validator

from cobble.errors import InvalidRequestError, ToolExecutionError


class ExternalProcessRequest(BaseModel):
    """Exact executable, argv, cwd, timeout, and output limit."""

    model_config = ConfigDict(extra="forbid")

    executable: Path
    arguments: list[str] = Field(max_length=128)
    cwd: Path
    timeout_ms: int = Field(ge=100, le=300_000)
    max_output_bytes: int = Field(ge=1024, le=16 * 1024 * 1024)

    @field_validator("arguments")
    @classmethod
    def validate_arguments(cls, values: list[str]) -> list[str]:
        """Reject NUL bytes and oversized individual arguments."""

        for value in values:
            if "\x00" in value or len(value) > 8192:
                raise ValueError("process arguments must be bounded and NUL-free")
        return values


@dataclass(frozen=True, slots=True)
class ExternalProcessResult:
    """Captured and bounded process outcome."""

    exit_code: int | None
    stdout: bytes
    stderr: bytes
    original_stdout_bytes: int
    original_stderr_bytes: int
    output_truncated: bool
    timed_out: bool
    cancelled: bool
    elapsed_ms: int


class ExternalProcessRunner:
    """Run only explicitly allowlisted executables from allowed roots."""

    def __init__(
        self,
        *,
        allowed_executables: frozenset[Path],
        allowed_cwd_roots: tuple[Path, ...],
    ) -> None:
        self._allowed_executables = frozenset(
            executable.resolve() for executable in allowed_executables
        )
        self._allowed_cwd_roots = tuple(root.resolve() for root in allowed_cwd_roots)

    def run(
        self,
        request: ExternalProcessRequest,
        *,
        cancel_event: Event | None = None,
    ) -> ExternalProcessResult:
        """Run one process with timeout, output cap, and process-tree cleanup."""

        executable = self._validate_executable(request.executable)
        cwd = self._validate_cwd(request.cwd)
        started = time.monotonic()
        try:
            process = subprocess.Popen(
                [str(executable), *request.arguments],
                cwd=cwd,
                stdin=subprocess.DEVNULL,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                shell=False,
                env=_minimal_environment(),
                start_new_session=sys.platform != "win32",
                creationflags=(
                    getattr(subprocess, "CREATE_NEW_PROCESS_GROUP", 0)
                    if sys.platform == "win32"
                    else 0
                ),
            )
        except OSError as exc:
            raise ToolExecutionError(
                code="tool.process_start_failed",
                message="External process could not be started",
            ) from exc
        budget = _OutputBudget(request.max_output_bytes)
        stdout_reader = _start_reader(process.stdout, budget)
        stderr_reader = _start_reader(process.stderr, budget)
        deadline = started + request.timeout_ms / 1000
        cancelled = False
        timed_out = False
        while process.poll() is None:
            if cancel_event is not None and cancel_event.is_set():
                cancelled = True
                self._terminate_tree(process)
                break
            if time.monotonic() >= deadline:
                timed_out = True
                self._terminate_tree(process)
                break
            time.sleep(0.025)
        exit_code = process.wait()
        stdout, stdout_total = stdout_reader.join()
        stderr, stderr_total = stderr_reader.join()
        elapsed_ms = int((time.monotonic() - started) * 1000)
        return ExternalProcessResult(
            exit_code=exit_code,
            stdout=stdout,
            stderr=stderr,
            original_stdout_bytes=stdout_total,
            original_stderr_bytes=stderr_total,
            output_truncated=budget.truncated,
            timed_out=timed_out,
            cancelled=cancelled,
            elapsed_ms=elapsed_ms,
        )

    def start(self, request: ExternalProcessRequest) -> "ManagedExternalProcess":
        """Start one managed process without waiting for its terminal state."""

        executable = self._validate_executable(request.executable)
        cwd = self._validate_cwd(request.cwd)
        try:
            process = subprocess.Popen(
                [str(executable), *request.arguments],
                cwd=cwd,
                stdin=subprocess.PIPE,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                shell=False,
                env=_minimal_environment(),
                start_new_session=sys.platform != "win32",
                creationflags=(
                    getattr(subprocess, "CREATE_NEW_PROCESS_GROUP", 0)
                    if sys.platform == "win32"
                    else 0
                ),
            )
        except OSError as exc:
            raise ToolExecutionError(
                code="tool.process_start_failed",
                message="Managed external process could not be started",
            ) from exc
        budget = _OutputBudget(request.max_output_bytes)
        return ManagedExternalProcess(
            process=process,
            stdout_reader=_start_reader(process.stdout, budget),
            stderr_reader=_start_reader(process.stderr, budget),
            budget=budget,
            started=time.monotonic(),
        )

    def _validate_executable(self, executable: Path) -> Path:
        try:
            resolved = executable.resolve(strict=True)
        except OSError as exc:
            raise InvalidRequestError(
                code="tool.executable_invalid",
                message="External executable is not available",
            ) from exc
        if resolved not in self._allowed_executables:
            raise InvalidRequestError(
                code="tool.executable_not_allowed",
                message="External executable is not allowlisted",
            )
        return resolved

    def _validate_cwd(self, cwd: Path) -> Path:
        try:
            resolved = cwd.resolve(strict=True)
        except OSError as exc:
            raise InvalidRequestError(
                code="tool.cwd_invalid",
                message="External process working directory is not available",
            ) from exc
        if not resolved.is_dir() or not any(
            resolved.is_relative_to(root) for root in self._allowed_cwd_roots
        ):
            raise InvalidRequestError(
                code="tool.cwd_not_allowed",
                message="External process working directory is not allowlisted",
            )
        return resolved

    def _terminate_tree(self, process: subprocess.Popen[bytes]) -> None:
        _terminate_process_tree(process)


class ManagedExternalProcess:
    """One long-running process with bounded asynchronous output capture."""

    def __init__(
        self,
        *,
        process: subprocess.Popen[bytes],
        stdout_reader: "_StreamReader",
        stderr_reader: "_StreamReader",
        budget: "_OutputBudget",
        started: float,
    ) -> None:
        self._process = process
        self._stdout_reader = stdout_reader
        self._stderr_reader = stderr_reader
        self._budget = budget
        self._started = started
        self._termination_requested = False
        self._stdin = process.stdin

    @property
    def pid(self) -> int:
        """Return the managed process ID."""

        return self._process.pid

    def running(self) -> bool:
        """Return whether the managed process is still alive."""

        return self._process.poll() is None

    def output(self) -> bytes:
        """Return bounded stdout and stderr captured so far."""

        stdout, _ = self._stdout_reader.snapshot()
        stderr, _ = self._stderr_reader.snapshot()
        return stdout + stderr

    def truncated(self) -> bool:
        """Return whether captured output exceeded its budget."""

        return self._budget.truncated

    def stop(self) -> ExternalProcessResult:
        """Terminate the process tree and return captured terminal state."""

        if self._process.poll() is None:
            self._termination_requested = True
            self._request_graceful_exit()
            try:
                self._process.wait(timeout=0.5)
            except subprocess.TimeoutExpired:
                _terminate_process_tree(self._process)
        return self.collect()

    def collect(self) -> ExternalProcessResult:
        """Wait for a terminal process and join its output readers."""

        try:
            exit_code = self._process.wait(timeout=5)
        except subprocess.TimeoutExpired:
            _terminate_process_tree(self._process)
            exit_code = self._process.wait(timeout=5)
        stdout, stdout_total = self._stdout_reader.join()
        stderr, stderr_total = self._stderr_reader.join()
        return ExternalProcessResult(
            exit_code=exit_code,
            stdout=stdout,
            stderr=stderr,
            original_stdout_bytes=stdout_total,
            original_stderr_bytes=stderr_total,
            output_truncated=self._budget.truncated,
            timed_out=False,
            cancelled=self._termination_requested,
            elapsed_ms=int((time.monotonic() - self._started) * 1000),
        )

    def _request_graceful_exit(self) -> None:
        stdin = self._stdin
        if stdin is None or stdin.closed:
            return
        try:
            stdin.write(b"exit\n")
            stdin.flush()
            stdin.close()
        except OSError:
            return


class _OutputBudget:
    def __init__(self, limit: int) -> None:
        self._remaining = limit
        self._lock = Lock()
        self.truncated = False

    def consume(self, content: bytes) -> bytes:
        with self._lock:
            if self._remaining <= 0:
                self.truncated = True
                return b""
            captured = content[: self._remaining]
            self._remaining -= len(captured)
            if len(captured) < len(content):
                self.truncated = True
            return captured


class _StreamReader:
    def __init__(self, stream: IO[bytes] | None, budget: _OutputBudget) -> None:
        self._captured = bytearray()
        self._total = 0
        self._budget = budget
        self._lock = Lock()
        self._thread = Thread(
            target=self._read,
            args=(stream,),
            daemon=True,
        )
        self._thread.start()

    def join(self) -> tuple[bytes, int]:
        self._thread.join(timeout=5)
        if self._thread.is_alive():
            raise ToolExecutionError(
                code="tool.process_output_timeout",
                message="External process output streams did not close",
            )
        return self.snapshot()

    def snapshot(self) -> tuple[bytes, int]:
        """Return a consistent bounded output snapshot."""

        with self._lock:
            return bytes(self._captured), self._total

    def _read(self, stream: IO[bytes] | None) -> None:
        if stream is None:
            return
        readable = stream
        while True:
            chunk = readable.read(4096)
            if not chunk:
                return
            captured = self._budget.consume(chunk)
            with self._lock:
                self._total += len(chunk)
                self._captured.extend(captured)


def _terminate_process_tree(process: subprocess.Popen[bytes]) -> None:
    if sys.platform == "win32":
        with suppress(OSError, subprocess.TimeoutExpired):
            subprocess.run(
                ["taskkill", "/PID", str(process.pid), "/T", "/F"],
                stdin=subprocess.DEVNULL,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                shell=False,
                timeout=5,
                check=False,
            )
        if process.poll() is None:
            process.kill()
        return
    try:
        os.killpg(process.pid, signal.SIGKILL)
    except ProcessLookupError:
        return


def _start_reader(stream: IO[bytes] | None, budget: _OutputBudget) -> _StreamReader:
    return _StreamReader(stream, budget)


def _minimal_environment() -> dict[str, str]:
    allowed_names = ("PATH", "SYSTEMROOT", "WINDIR", "TEMP", "TMP")
    environment = {name: os.environ[name] for name in allowed_names if name in os.environ}
    environment["PYTHONUNBUFFERED"] = "1"
    return environment

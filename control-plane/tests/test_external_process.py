import sys
import time
from pathlib import Path
from threading import Event, Timer

from cobble.tools.external_process import ExternalProcessRequest, ExternalProcessRunner


def _runner(cwd: Path) -> ExternalProcessRunner:
    return ExternalProcessRunner(
        allowed_executables=frozenset({Path(sys.executable).resolve()}),
        allowed_cwd_roots=(cwd.resolve(),),
    )


def _request(
    cwd: Path,
    code: str,
    *,
    timeout_ms: int = 5000,
    max_output_bytes: int = 1_048_576,
) -> ExternalProcessRequest:
    return ExternalProcessRequest(
        executable=Path(sys.executable),
        arguments=["-c", code],
        cwd=cwd,
        timeout_ms=timeout_ms,
        max_output_bytes=max_output_bytes,
    )


def test_external_process_captures_success(work_tmp_path: Path) -> None:
    result = _runner(work_tmp_path).run(_request(work_tmp_path, "print('cobble-process-ok')"))

    assert result.exit_code == 0
    assert result.stdout == b"cobble-process-ok\r\n" or result.stdout == b"cobble-process-ok\n"
    assert result.stderr == b""
    assert result.timed_out is False
    assert result.cancelled is False


def test_external_process_truncates_total_output(work_tmp_path: Path) -> None:
    result = _runner(work_tmp_path).run(
        _request(
            work_tmp_path,
            "import sys; sys.stdout.write('x' * 10000)",
            max_output_bytes=1024,
        )
    )

    assert result.exit_code == 0
    assert len(result.stdout) <= 1024
    assert result.original_stdout_bytes == 10_000
    assert result.output_truncated is True


def test_external_process_times_out_and_reaps(work_tmp_path: Path) -> None:
    result = _runner(work_tmp_path).run(
        _request(
            work_tmp_path,
            "import time; time.sleep(5)",
            timeout_ms=200,
        )
    )

    assert result.timed_out is True
    assert result.cancelled is False
    assert result.elapsed_ms < 5000


def test_external_process_cancellation_is_forwarded(work_tmp_path: Path) -> None:
    cancel_event = Event()
    timer = Timer(0.2, cancel_event.set)
    timer.start()
    try:
        result = _runner(work_tmp_path).run(
            _request(work_tmp_path, "import time; time.sleep(5)"),
            cancel_event=cancel_event,
        )
    finally:
        timer.cancel()

    assert result.cancelled is True
    assert result.timed_out is False


def test_external_process_returns_nonzero_exit(work_tmp_path: Path) -> None:
    result = _runner(work_tmp_path).run(_request(work_tmp_path, "raise SystemExit(7)"))

    assert result.exit_code == 7
    assert result.timed_out is False


def test_managed_external_process_can_be_stopped(work_tmp_path: Path) -> None:
    process = _runner(work_tmp_path).start(_request(work_tmp_path, "import time; time.sleep(30)"))

    assert process.running() is True
    result = process.stop()

    assert process.running() is False
    assert result.cancelled is True


def test_managed_external_process_collects_natural_exit(work_tmp_path: Path) -> None:
    process = _runner(work_tmp_path).start(_request(work_tmp_path, "print('managed-exit')"))
    deadline = time.monotonic() + 5
    while process.running() and time.monotonic() < deadline:
        time.sleep(0.02)

    result = process.collect()

    assert result.exit_code == 0
    assert result.cancelled is False
    assert b"managed-exit" in result.stdout

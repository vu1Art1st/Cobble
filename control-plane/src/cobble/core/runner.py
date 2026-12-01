"""Shared subprocess runner for the Cobble core command verbs.

Every BFF-to-core call speaks the same protocol: one JSON object on stdout on
success, one machine-readable error envelope on stderr on failure. This module
owns that protocol so each typed client only contributes its verbs and its
error-code mapping.
"""

from __future__ import annotations

import json
import os
import subprocess
import tempfile
from dataclasses import dataclass
from pathlib import Path
from typing import NoReturn, cast

from cobble.errors import StorageError

_REPO_ROOT = Path(__file__).resolve().parents[4]
DEFAULT_BINARY = _REPO_ROOT / "bin" / "cobble"
DEFAULT_DB_PATH = _REPO_ROOT / "var" / "data" / "cobble.db"


@dataclass(frozen=True, slots=True)
class CoreRunner:
    """Run one `cobble` verb and decode its JSON protocol."""

    binary: Path
    db_path: Path
    timeout_seconds: float = 60.0

    @classmethod
    def from_environment(cls) -> CoreRunner:
        """Resolve the core binary and database from the process environment."""

        binary = Path(os.environ.get("COBBLE_BINARY", str(DEFAULT_BINARY)))
        db_path = Path(os.environ.get("COBBLE_DB", str(DEFAULT_DB_PATH)))
        return cls(binary=binary, db_path=db_path)

    def _run(
        self,
        verb: str,
        *,
        environment: str | None = None,
        source: Path | None = None,
        extra: tuple[str, ...] = (),
        process_environment: dict[str, str] | None = None,
    ) -> dict[str, object]:
        if not self.binary.exists():
            raise StorageError(
                f"Cobble core binary not found at {self.binary}",
                hint="Build it with ./start.sh build (or `go build ./cmd/cobble`).",
            )
        command = [str(self.binary), "-db", str(self.db_path), verb]
        if environment is not None:
            command += ["--environment", environment]
        if source is not None:
            command += ["--file", str(source)]
        command += list(extra)
        # A verb that spawns a peer (MCP) needs the peer's own environment, which
        # the BFF holds as secret references; it travels in the child environment
        # rather than in argv so it never appears in `ps`.
        child_environment = (
            None
            if process_environment is None
            else {**os.environ, **process_environment}
        )
        try:
            completed = subprocess.run(
                command,
                capture_output=True,
                text=True,
                timeout=self.timeout_seconds,
                check=False,
                env=child_environment,
            )
        except subprocess.TimeoutExpired as exc:
            raise StorageError(
                f"Cobble core {verb} timed out after {self.timeout_seconds:g}s"
            ) from exc
        except OSError as exc:
            raise StorageError(f"Cobble core {verb} could not start: {exc}") from exc
        if completed.returncode != 0:
            self._raise_failure(completed.stderr, completed.returncode, verb)
        try:
            decoded = json.loads(completed.stdout)
        except json.JSONDecodeError as exc:
            raise StorageError(
                f"Cobble core {verb} returned malformed JSON",
                hint=completed.stdout.strip()[:200] or None,
            ) from exc
        if not isinstance(decoded, dict):
            raise StorageError(f"Cobble core {verb} returned a non-object payload")
        return cast(dict[str, object], decoded)

    def _run_with_payload(
        self,
        verb: str,
        payload: dict[str, object],
        *,
        environment: str | None = None,
        extra: tuple[str, ...] = (),
        process_environment: dict[str, str] | None = None,
    ) -> dict[str, object]:
        handle = tempfile.NamedTemporaryFile(  # noqa: SIM115 - closed in finally
            "w", suffix=".json", prefix="cobble-core-", delete=False, encoding="utf-8"
        )
        path = Path(handle.name)
        try:
            with handle:
                json.dump(payload, handle, ensure_ascii=False)
            return self._run(
                verb,
                environment=environment,
                source=path,
                extra=extra,
                process_environment=process_environment,
            )
        finally:
            path.unlink(missing_ok=True)

    def _raise_failure(self, stderr: str, returncode: int, verb: str) -> NoReturn:
        """Turn a core error envelope into a BFF error, or a generic one."""

        for line in reversed(stderr.splitlines()):
            candidate = line.strip()
            if not candidate.startswith("{"):
                continue
            try:
                envelope = json.loads(candidate)
            except json.JSONDecodeError:
                continue
            if not isinstance(envelope, dict):
                continue
            error = cast(dict[str, object], envelope).get("error")
            if isinstance(error, dict):
                details = cast(dict[str, object], error)
                self._map_error(
                    str(details.get("code", "core_error")),
                    str(details.get("message", "cobble core rejected the request")),
                )
        raise StorageError(
            f"Cobble core {verb} exited with status {returncode}",
            hint=stderr.strip()[:200] or None,
        )

    def _map_error(self, code: str, message: str) -> NoReturn:
        raise StorageError(message, hint=f"cobble core reported {code}")

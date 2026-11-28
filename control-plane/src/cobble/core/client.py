"""Typed client for the Cobble core Workbench domain commands.

Phase 3A moves Project/Challenge ownership into Cobble core. The BFF reaches core
through the ``cobble wb-*`` verbs, which print exactly one JSON object on stdout
and a machine-readable error envelope on stderr. This module is the single place
in the BFF allowed to speak that protocol; routes must call it instead of
authoring Project/Challenge facts themselves.
"""

from __future__ import annotations

import json
import os
import subprocess
import tempfile
from dataclasses import dataclass
from pathlib import Path
from typing import Literal, NoReturn, cast

from cobble.errors import (
    ConflictError,
    InvalidRequestError,
    ResourceNotFoundError,
    StorageError,
)

Environment = Literal["production", "test"]

_REPO_ROOT = Path(__file__).resolve().parents[4]
DEFAULT_BINARY = _REPO_ROOT / "bin" / "cobble"
DEFAULT_DB_PATH = _REPO_ROOT / "var" / "data" / "cobble.db"

_SCHEMA_CONFLICT_HINT = (
    "Core keeps the stored row. Re-import the original payload, or use a new "
    "source_id when the upstream content genuinely changed."
)


def _raise_core_error(code: str, message: str) -> NoReturn:
    """Map a Cobble core error code onto the BFF error taxonomy."""

    match code:
        case "source_hash_conflict":
            raise ConflictError(
                code="workbench.core.source_hash_conflict",
                message=message,
                hint=_SCHEMA_CONFLICT_HINT,
            )
        case "identity_conflict":
            raise ConflictError(
                code="workbench.core.identity_conflict",
                message=message,
                hint="That stable id or source identity is already bound to another record.",
            )
        case "revision_conflict":
            raise ConflictError(
                code="workbench.core.revision_conflict",
                message=message,
                hint="Re-read the resource and retry with its current revision (If-Match).",
            )
        case "unknown_project" | "unknown_challenge":
            raise ResourceNotFoundError(code=f"workbench.core.{code}", message=message)
        case "invalid_input":
            raise InvalidRequestError(code="workbench.core.invalid_input", message=message)
        case _:
            raise StorageError(message, hint=f"cobble core reported {code}")


@dataclass(frozen=True, slots=True)
class CoreProjectChallengeClient:
    """Invoke the Cobble core Project/Challenge domain verbs."""

    binary: Path
    db_path: Path
    timeout_seconds: float = 60.0

    @classmethod
    def from_environment(cls) -> CoreProjectChallengeClient:
        """Resolve the core binary and database from the process environment."""

        binary = Path(os.environ.get("COBBLE_BINARY", str(DEFAULT_BINARY)))
        db_path = Path(os.environ.get("COBBLE_DB", str(DEFAULT_DB_PATH)))
        return cls(binary=binary, db_path=db_path)

    def status(self, environment: Environment) -> dict[str, int]:
        """Return per-table projection counts."""

        payload = self._run("wb-status", environment)
        counts = payload.get("counts")
        if not isinstance(counts, dict):
            raise StorageError("Cobble core did not return projection counts")
        result: dict[str, int] = {}
        for key, value in cast(dict[str, object], counts).items():
            if isinstance(value, bool) or not isinstance(value, int):
                raise StorageError(f"Cobble core returned a non-integer count for {key!r}")
            result[key] = value
        return result

    def export(self, environment: Environment) -> dict[str, object]:
        """Return the full replayable domain export of one environment."""

        return self._run("wb-export", environment)

    def import_payload(
        self, environment: Environment, payload: dict[str, object]
    ) -> dict[str, object]:
        """Idempotently apply a full export or a single ``{project, challenge}`` bundle.

        Re-running the same payload creates nothing and emits no event. A payload
        whose ``source_hash`` differs from the stored row is refused.
        """

        return self._run_with_payload("wb-import", environment, payload)

    def rebuild(self, environment: Environment, payload: dict[str, object]) -> dict[str, object]:
        """Delete the projection and replay a full export, reporting before/after."""

        return self._run_with_payload("wb-rebuild", environment, payload)

    def events(
        self, environment: Environment, *, after_seq: int = 0, limit: int = 500
    ) -> tuple[list[dict[str, object]], int]:
        """Read new core domain events after a cursor, with the next cursor."""

        payload = self._run(
            "wb-events",
            environment,
            extra=("--since", str(after_seq), "--limit", str(limit)),
        )
        events = payload.get("events")
        if not isinstance(events, list) or not all(isinstance(item, dict) for item in events):
            raise StorageError("Cobble core returned a malformed event list")
        next_cursor = payload.get("next")
        if isinstance(next_cursor, bool) or not isinstance(next_cursor, int):
            raise StorageError("Cobble core returned a malformed event cursor")
        return [dict(item) for item in events], next_cursor

    def apply(
        self, environment: Environment, operations: list[dict[str, object]]
    ) -> dict[str, object]:
        """Run the ordered create/update/archive write protocol against core.

        Operations apply in order and fail fast. Each one is individually durable,
        so a refusal reports the failing operation in the message while every
        earlier operation stays committed.
        """

        return self._run_with_payload("wb-apply", environment, {"operations": operations})

    def _run_with_payload(
        self, verb: str, environment: Environment, payload: dict[str, object]
    ) -> dict[str, object]:
        handle = tempfile.NamedTemporaryFile(  # noqa: SIM115 - closed in finally
            "w", suffix=".json", prefix="cobble-wb-", delete=False, encoding="utf-8"
        )
        path = Path(handle.name)
        try:
            with handle:
                json.dump(payload, handle, ensure_ascii=False)
            return self._run(verb, environment, source=path)
        finally:
            path.unlink(missing_ok=True)

    def _run(
        self,
        verb: str,
        environment: Environment,
        *,
        source: Path | None = None,
        extra: tuple[str, ...] = (),
    ) -> dict[str, object]:
        if not self.binary.exists():
            raise StorageError(
                f"Cobble core binary not found at {self.binary}",
                hint="Build it with ./start.sh build (or `go build ./cmd/cobble`).",
            )
        command = [str(self.binary), "-db", str(self.db_path), verb, "--environment", environment]
        if source is not None:
            command += ["--file", str(source)]
        command += list(extra)
        try:
            completed = subprocess.run(
                command,
                capture_output=True,
                text=True,
                timeout=self.timeout_seconds,
                check=False,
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

    @staticmethod
    def _raise_failure(stderr: str, returncode: int, verb: str) -> None:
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
                _raise_core_error(
                    str(details.get("code", "workbench_error")),
                    str(details.get("message", "cobble core rejected the request")),
                )
        raise StorageError(
            f"Cobble core {verb} exited with status {returncode}",
            hint=stderr.strip()[:200] or None,
        )

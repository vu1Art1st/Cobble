"""Typed client for the Cobble core Workbench domain commands.

Phase 3A moves Project/Challenge ownership into Cobble core. The BFF reaches core
through the ``cobble wb-*`` verbs, which print exactly one JSON object on stdout
and a machine-readable error envelope on stderr. This module is the single place
in the BFF allowed to speak that protocol; routes must call it instead of
authoring Project/Challenge facts themselves.
"""

from __future__ import annotations

import json
from collections.abc import Mapping
from dataclasses import dataclass
from typing import Literal, NoReturn, cast

from cobble.core.runner import DEFAULT_BINARY, DEFAULT_DB_PATH, CoreRunner
from cobble.errors import (
    ConflictError,
    DependencyError,
    InvalidRequestError,
    ResourceNotFoundError,
    StorageError,
)

__all__ = ["DEFAULT_BINARY", "DEFAULT_DB_PATH", "CoreProjectChallengeClient", "Environment"]

Environment = Literal["production", "test"]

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
        case "unknown_project" | "unknown_challenge" | "unknown_candidate":
            raise ResourceNotFoundError(code=f"workbench.core.{code}", message=message)
        case "invalid_input":
            raise InvalidRequestError(code="workbench.core.invalid_input", message=message)
        case "candidate_source_required":
            raise InvalidRequestError(
                code="candidate.source_required",
                message=message,
                hint=(
                    "Name the fact id the literal was derived from; "
                    "a candidate without provenance is a guess."
                ),
            )
        case "candidate_not_grounded":
            raise ConflictError(code="candidate.not_grounded", message=message)
        case "candidate_rejected":
            raise ConflictError(code="candidate.rejected", message=message)
        case "candidate_already_decided":
            raise ConflictError(code="candidate.already_decided", message=message)
        case "submission_duplicate":
            raise ConflictError(code="submission.duplicate", message=message)
        case "mcp.unreachable":
            raise DependencyError(
                code="mcp.unreachable",
                message=message + " — the MCP server process could not be started",
            )
        case "mcp.protocol_incompatible":
            raise DependencyError(
                code="mcp.protocol_incompatible",
                message=message + " — the peer does not speak the MCP revision core implements",
            )
        case "mcp.timeout":
            raise DependencyError(code="mcp.timeout", message=message)
        case "mcp.response_too_large":
            raise DependencyError(code="mcp.response_too_large", message=message)
        case "mcp.tool_failed":
            raise DependencyError(code="mcp.tool_failed", message=message)
        case "mcp.invalid_arguments":
            raise InvalidRequestError(code="mcp_tool.arguments_invalid", message=message)
        case "mcp.call_failed":
            raise StorageError(message, hint="cobble core reported mcp.call_failed")
        case "submission_provider_unavailable":
            raise DependencyError(
                code="submission.provider_unavailable",
                message=message,
                hint="Configure the contest platform; core reports the platform's own verdict.",
            )
        case "graph_unknown_challenge":
            raise ResourceNotFoundError(code="graph.challenge_not_found", message=message)
        case "graph_invalid_edge":
            raise InvalidRequestError(code="graph.invalid_edge", message=message)
        case "graph_node_missing":
            raise InvalidRequestError(code="graph.node_missing", message=message)
        case "graph_invalid_asset":
            raise InvalidRequestError(code="graph.invalid_asset", message=message)
        case "graph_invalid_limit":
            raise InvalidRequestError(code="graph.invalid_limit", message=message)
        case "graph_invalid_cursor":
            raise InvalidRequestError(code="graph.invalid_cursor", message=message)
        case "graph_cursor_stale":
            raise ConflictError(code="graph.cursor_stale", message=message)
        case "challenge_unknown":
            raise ResourceNotFoundError(code="challenge.not_found", message=message)
        case "challenge_not_solved":
            raise ConflictError(code="challenge.not_solved", message=message)
        case "challenge_archived":
            raise ConflictError(code="challenge.archived", message=message)
        case "challenge_reopen_reason_required":
            raise InvalidRequestError(code="challenge.reopen_reason_required", message=message)
        case "challenge_reopen_source_invalid":
            raise InvalidRequestError(code="challenge.reopen_source_invalid", message=message)
        case _:
            raise StorageError(message, hint=f"cobble core reported {code}")


@dataclass(frozen=True, slots=True)
class CoreProjectChallengeClient(CoreRunner):
    """Invoke the Cobble core Project/Challenge domain verbs."""

    @classmethod
    def from_environment(cls) -> CoreProjectChallengeClient:
        """Resolve the core binary and database from the process environment."""

        resolved = CoreRunner.from_environment()
        return cls(binary=resolved.binary, db_path=resolved.db_path)

    def _map_error(self, code: str, message: str) -> NoReturn:
        _raise_core_error(code, message)

    def status(self, environment: Environment) -> dict[str, int]:
        """Return per-table projection counts."""

        payload = self._run("wb-status", environment=environment)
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

        return self._run("wb-export", environment=environment)

    def import_payload(
        self, environment: Environment, payload: dict[str, object]
    ) -> dict[str, object]:
        """Idempotently apply a full export or a single ``{project, challenge}`` bundle.

        Re-running the same payload creates nothing and emits no event. A payload
        whose ``source_hash`` differs from the stored row is refused.
        """

        return self._run_with_payload("wb-import", payload, environment=environment)

    def rebuild(self, environment: Environment, payload: dict[str, object]) -> dict[str, object]:
        """Delete the projection and replay a full export, reporting before/after."""

        return self._run_with_payload("wb-rebuild", payload, environment=environment)

    def events(
        self, environment: Environment, *, after_seq: int = 0, limit: int = 500
    ) -> tuple[list[dict[str, object]], int]:
        """Read new core domain events after a cursor, with the next cursor."""

        payload = self._run(
            "wb-events",
            environment=environment,
            extra=("--since", str(after_seq), "--limit", str(limit)),
        )
        events = payload.get("events")
        if not isinstance(events, list) or not all(isinstance(item, dict) for item in events):
            raise StorageError("Cobble core returned a malformed event list")
        next_cursor = payload.get("next")
        if isinstance(next_cursor, bool) or not isinstance(next_cursor, int):
            raise StorageError("Cobble core returned a malformed event cursor")
        return [dict(item) for item in events], next_cursor

    def candidates(self, challenge_id: str, *, limit: int = 200) -> dict[str, object]:
        """Read one challenge's flag ledger: candidates, derivations, submissions.

        Cobble core owns these rows. The BFF reads them verbatim and never
        persists a second copy.
        """

        return self._run(
            "wb-candidates",
            extra=("--challenge", challenge_id, "--limit", str(limit)),
        )

    def candidate_create(
        self, *, challenge_id: str, source_fact_id: int, flag: str, body: str
    ) -> dict[str, object]:
        """Record one operator-proposed candidate flag in core's ledger."""

        return self._run(
            "wb-candidate-create",
            extra=(
                "--challenge",
                challenge_id,
                "--source-fact-id",
                str(source_fact_id),
                "--flag",
                flag,
                "--body",
                body,
            ),
        )

    def candidate_ground(self, *, challenge_id: str, candidate_id: int) -> dict[str, object]:
        """Ask core's verification path to ground one candidate."""

        return self._run(
            "wb-candidate-ground",
            extra=("--challenge", challenge_id, "--candidate-id", str(candidate_id)),
        )

    def candidate_reject(
        self, *, challenge_id: str, candidate_id: int, reason: str
    ) -> dict[str, object]:
        """Record an operator rejection with its reason."""

        return self._run(
            "wb-candidate-reject",
            extra=(
                "--challenge",
                challenge_id,
                "--candidate-id",
                str(candidate_id),
                "--reason",
                reason,
            ),
        )

    def submission_create(
        self, *, challenge_id: str, candidate_id: int, flag: str
    ) -> dict[str, object]:
        """Submit one grounded candidate and read back the platform's own verdict."""

        return self._run(
            "wb-submission-create",
            extra=(
                "--challenge",
                challenge_id,
                "--candidate-id",
                str(candidate_id),
                "--flag",
                flag,
            ),
        )

    def graph(
        self,
        challenge_id: str,
        *,
        limit: int | None = None,
        cursor: str | None = None,
    ) -> dict[str, object]:
        """Read core's challenge-scoped graph projection (read-only)."""

        extra: list[str] = ["--challenge", challenge_id]
        if limit is not None:
            extra += ["--limit", str(limit)]
        if cursor is not None:
            extra += ["--cursor", cursor]
        return self._run("wb-graph", extra=tuple(extra))

    def hint_add(
        self, *, challenge_id: str, content: str, author: str = "operator"
    ) -> dict[str, object]:
        """Append one operator hint in core; hints never create graph edges."""

        return self._run(
            "wb-hint-add",
            extra=(
                "--challenge",
                challenge_id,
                "--content",
                content,
                "--author",
                author,
            ),
        )

    def mcp_call(
        self,
        *,
        command: tuple[str, ...],
        tool: str,
        arguments: Mapping[str, object],
        timeout_seconds: float,
        environment_variables: dict[str, str] | None = None,
    ) -> dict[str, object]:
        """Execute one approved MCP tool through core's stdio client.

        Core owns the protocol work (`internal/mcp`); the BFF only supplies the
        command and the arguments. The server environment travels in the child
        process environment, never in argv.
        """

        return self._run(
            "mcp-call",
            extra=(
                "--command-json",
                json.dumps(list(command)),
                "--tool",
                tool,
                "--arguments",
                json.dumps(arguments, ensure_ascii=False),
                "--timeout-ms",
                str(max(1000, int(timeout_seconds * 1000))),
            ),
            process_environment=environment_variables,
        )

    def apply(
        self, environment: Environment, operations: list[dict[str, object]]
    ) -> dict[str, object]:
        """Run the ordered create/update/archive write protocol against core.

        Operations apply in order and fail fast. Each one is individually durable,
        so a refusal reports the failing operation in the message while every
        earlier operation stays committed.
        """

        return self._run_with_payload(
            "wb-apply", {"operations": operations}, environment=environment
        )

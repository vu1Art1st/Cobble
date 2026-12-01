"""Projection of Cobble core's flag ledger for one Challenge.

Cobble core owns candidate flags, their grounding derivations and the submission
ledger. This service reads them through the core CLI and returns them typed; it
never persists a copy, so there is exactly one writer for these facts.

Phase 4 adds the write half. The BFF still decides nothing: it forwards the
operator's intent to core and returns core's own verdict, including the score a
submission received. Grounding in particular is core's verification path
(``internal/state/flag_verification.go``); there is no second implementation
here.
"""

from dataclasses import dataclass
from typing import cast

from cobble.core.client import CoreProjectChallengeClient
from cobble.errors import StorageError
from cobble.storage.projects import ProjectChallengeRepository

DEFAULT_LEDGER_LIMIT = 200


@dataclass(frozen=True, slots=True)
class FlagDerivation:
    """One reproducible evidence path that grounds a candidate flag."""

    id: int
    challenge_id: str
    candidate_id: int
    fact_id: int
    intent_id: int
    artifact_id: str
    mode: str
    script_sha256: str
    input_sha256: str
    output_sha256: str
    status: str
    detail: str


@dataclass(frozen=True, slots=True)
class CandidateFlag:
    """One proposed flag literal, with the grounding core recorded for it."""

    id: int
    challenge_id: str
    source_fact_id: int
    flag: str
    body: str
    status: str
    direct_verified: bool
    derivations: tuple[FlagDerivation, ...]


@dataclass(frozen=True, slots=True)
class Submission:
    """One row of the submission ledger."""

    id: int
    challenge_id: str
    flag: str
    status: str
    score: int


@dataclass(frozen=True, slots=True)
class CandidateGrounding:
    """One grounding decision core made, with the row it now holds."""

    candidate: CandidateFlag
    grounded: bool
    status: str


@dataclass(frozen=True, slots=True)
class FlagLedger:
    """The flag ledger of one Challenge, read from core."""

    challenge_id: str
    candidates: tuple[CandidateFlag, ...]
    submissions: tuple[Submission, ...]


class ChallengeFlagService:
    """Read the flag ledger of a Challenge that core knows about."""

    def __init__(
        self,
        *,
        core: CoreProjectChallengeClient,
        challenges: ProjectChallengeRepository,
    ) -> None:
        self._core = core
        self._challenges = challenges

    def create_candidate(
        self,
        challenge_id: str,
        *,
        source_fact_id: int,
        flag: str,
        body: str = "",
    ) -> tuple[CandidateFlag, bool]:
        """Record one operator-proposed candidate flag in core.

        Returns the authoritative row and whether this call created it. A repeat
        of the same literal is core's idempotent replay, not a second fact.
        """

        self._challenges.get_challenge(challenge_id)
        payload = self._core.candidate_create(
            challenge_id=challenge_id,
            source_fact_id=source_fact_id,
            flag=flag,
            body=body,
        )
        created = payload.get("created")
        if not isinstance(created, bool):
            raise StorageError("Cobble core did not report whether the candidate was created")
        return _candidate(payload.get("candidate")), created

    def ground_candidate(self, challenge_id: str, candidate_id: int) -> CandidateGrounding:
        """Ask core's verification path to ground one candidate."""

        self._challenges.get_challenge(challenge_id)
        payload = self._core.candidate_ground(
            challenge_id=challenge_id, candidate_id=candidate_id
        )
        return CandidateGrounding(
            candidate=_candidate(payload.get("candidate")),
            grounded=_bool(payload, "grounded"),
            status=_text(payload, "status"),
        )

    def reject_candidate(
        self, challenge_id: str, candidate_id: int, *, reason: str
    ) -> CandidateFlag:
        """Record an operator rejection; the reason is kept in the ledger."""

        self._challenges.get_challenge(challenge_id)
        payload = self._core.candidate_reject(
            challenge_id=challenge_id, candidate_id=candidate_id, reason=reason
        )
        return _candidate(payload.get("candidate"))

    def create_submission(
        self, challenge_id: str, candidate_id: int, *, flag: str
    ) -> Submission:
        """Submit one grounded candidate and return the platform's own outcome."""

        self._challenges.get_challenge(challenge_id)
        payload = self._core.submission_create(
            challenge_id=challenge_id, candidate_id=candidate_id, flag=flag
        )
        return _submission(payload.get("submission"))

    def ledger(self, challenge_id: str, *, limit: int = DEFAULT_LEDGER_LIMIT) -> FlagLedger:
        """Read core's ledger for one Challenge.

        The Challenge is resolved through the BFF projection first so an unknown
        or unimported Challenge is a clean 404 rather than a silent empty ledger.
        """

        self._challenges.get_challenge(challenge_id)
        payload = self._core.candidates(challenge_id, limit=limit)
        return _ledger_from_core(challenge_id, payload)


def _ledger_from_core(challenge_id: str, payload: dict[str, object]) -> FlagLedger:
    raw_candidates = payload.get("candidates")
    if not isinstance(raw_candidates, list):
        raise StorageError("Cobble core did not return a candidate list")
    raw_submissions = payload.get("submissions")
    if not isinstance(raw_submissions, list):
        raise StorageError("Cobble core did not return a submission list")
    return FlagLedger(
        challenge_id=challenge_id,
        candidates=tuple(_candidate(item) for item in cast(list[object], raw_candidates)),
        submissions=tuple(_submission(item) for item in cast(list[object], raw_submissions)),
    )


def _candidate(item: object) -> CandidateFlag:
    row = _object(item, "candidate")
    raw_derivations = row.get("derivations")
    if not isinstance(raw_derivations, list):
        raise StorageError("Cobble core returned a candidate without derivations")
    return CandidateFlag(
        id=_int(row, "id"),
        challenge_id=_text(row, "challenge_id"),
        source_fact_id=_int(row, "source_fact_id"),
        flag=_text(row, "flag"),
        body=_text(row, "body"),
        status=_text(row, "status"),
        direct_verified=_bool(row, "direct_verified"),
        derivations=tuple(_derivation(entry) for entry in cast(list[object], raw_derivations)),
    )


def _derivation(item: object) -> FlagDerivation:
    row = _object(item, "derivation")
    return FlagDerivation(
        id=_int(row, "id"),
        challenge_id=_text(row, "challenge_id"),
        candidate_id=_int(row, "candidate_id"),
        fact_id=_int(row, "fact_id"),
        intent_id=_int(row, "intent_id"),
        artifact_id=_text(row, "artifact_id"),
        mode=_text(row, "mode"),
        script_sha256=_text(row, "script_sha256"),
        input_sha256=_text(row, "input_sha256"),
        output_sha256=_text(row, "output_sha256"),
        status=_text(row, "status"),
        detail=_text(row, "detail"),
    )


def _submission(item: object) -> Submission:
    row = _object(item, "submission")
    return Submission(
        id=_int(row, "id"),
        challenge_id=_text(row, "challenge_id"),
        flag=_text(row, "flag"),
        status=_text(row, "status"),
        score=_int(row, "score"),
    )


def _object(item: object, what: str) -> dict[str, object]:
    if not isinstance(item, dict):
        raise StorageError(f"Cobble core returned a malformed {what}")
    return cast(dict[str, object], item)


def _text(row: dict[str, object], key: str) -> str:
    value = row.get(key)
    if not isinstance(value, str):
        raise StorageError(f"Cobble core omitted a string field {key!r}")
    return value


def _int(row: dict[str, object], key: str) -> int:
    value = row.get(key)
    if isinstance(value, bool) or not isinstance(value, int):
        raise StorageError(f"Cobble core omitted an integer field {key!r}")
    return value


def _bool(row: dict[str, object], key: str) -> bool:
    value = row.get(key)
    if not isinstance(value, bool):
        raise StorageError(f"Cobble core omitted a boolean field {key!r}")
    return value

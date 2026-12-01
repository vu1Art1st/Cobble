"""Candidate flag, derivation and submission contracts.

These project Cobble core's flag ledger. Identifiers stay the core integer ids
rather than a `flag_` string prefix: core is the owner and the contract's prefix
vocabulary applies to entities core keys by string.

Phase 4 adds the write requests. Every request is `extra="forbid"`: the operator
says what they propose and which fact it came from, and core decides the rest.
"""

from pydantic import BaseModel, ConfigDict, Field

from cobble.components.challenge_flags import (
    CandidateFlag,
    CandidateGrounding,
    FlagDerivation,
    FlagLedger,
    Submission,
)


class FlagDerivationResponse(BaseModel):
    """One reproducible evidence path grounding a candidate flag."""

    model_config = ConfigDict(extra="forbid")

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

    @classmethod
    def from_record(cls, record: FlagDerivation) -> FlagDerivationResponse:
        """Project one stored derivation."""

        return cls(
            id=record.id,
            challenge_id=record.challenge_id,
            candidate_id=record.candidate_id,
            fact_id=record.fact_id,
            intent_id=record.intent_id,
            artifact_id=record.artifact_id,
            mode=record.mode,
            script_sha256=record.script_sha256,
            input_sha256=record.input_sha256,
            output_sha256=record.output_sha256,
            status=record.status,
            detail=record.detail,
        )


class CandidateFlagResponse(BaseModel):
    """One proposed flag literal with its grounding."""

    model_config = ConfigDict(extra="forbid")

    id: int
    challenge_id: str
    source_fact_id: int
    flag: str
    body: str
    status: str
    direct_verified: bool
    derivations: list[FlagDerivationResponse]

    @classmethod
    def from_record(cls, record: CandidateFlag) -> CandidateFlagResponse:
        """Project one stored candidate row."""

        return cls(
            id=record.id,
            challenge_id=record.challenge_id,
            source_fact_id=record.source_fact_id,
            flag=record.flag,
            body=record.body,
            status=record.status,
            direct_verified=record.direct_verified,
            derivations=[
                FlagDerivationResponse.from_record(item) for item in record.derivations
            ],
        )


class SubmissionResponse(BaseModel):
    """One submission ledger row."""

    model_config = ConfigDict(extra="forbid")

    id: int
    challenge_id: str
    flag: str
    status: str
    score: int

    @classmethod
    def from_record(cls, record: Submission) -> SubmissionResponse:
        """Project one stored submission."""

        return cls(
            id=record.id,
            challenge_id=record.challenge_id,
            flag=record.flag,
            status=record.status,
            score=record.score,
        )


class FlagLedgerResponse(BaseModel):
    """The flag ledger of one Challenge."""

    model_config = ConfigDict(extra="forbid")

    challenge_id: str
    candidates: list[CandidateFlagResponse]
    submissions: list[SubmissionResponse]

    @classmethod
    def from_ledger(cls, ledger: FlagLedger) -> FlagLedgerResponse:
        """Project core's ledger for the wire."""

        return cls(
            challenge_id=ledger.challenge_id,
            candidates=[CandidateFlagResponse.from_record(record) for record in ledger.candidates],
            submissions=[SubmissionResponse.from_record(item) for item in ledger.submissions],
        )


class CandidateCreateRequest(BaseModel):
    """Propose one candidate flag literal with the fact it came from."""

    model_config = ConfigDict(extra="forbid")

    # Zero is accepted here only so core can answer with its typed
    # `candidate.source_required` refusal instead of a generic 422.
    source_fact_id: int = Field(default=0, ge=0)
    flag: str = Field(min_length=1, max_length=1024)
    body: str = Field(default="", max_length=1000)


class CandidateRejectRequest(BaseModel):
    """Reject one candidate flag, recording why."""

    model_config = ConfigDict(extra="forbid")

    reason: str = Field(default="", max_length=1000)


class CandidateGroundingResponse(BaseModel):
    """One grounding decision and the candidate row it produced."""

    model_config = ConfigDict(extra="forbid")

    grounded: bool
    status: str
    candidate: CandidateFlagResponse

    @classmethod
    def from_record(cls, record: CandidateGrounding) -> CandidateGroundingResponse:
        """Project one grounding decision."""

        return cls(
            grounded=record.grounded,
            status=record.status,
            candidate=CandidateFlagResponse.from_record(record.candidate),
        )


class SubmissionCreateRequest(BaseModel):
    """Submit one grounded candidate flag."""

    model_config = ConfigDict(extra="forbid")

    candidate_id: int = Field(ge=1)
    flag: str = Field(default="", max_length=1024)

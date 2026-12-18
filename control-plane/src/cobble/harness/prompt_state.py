"""Atomic Prompt state bridge between Cobble and the local DSH plugin."""

import logging
import os
import tempfile
from dataclasses import dataclass
from hashlib import sha256
from pathlib import Path

from cobble.context.planner import ContextPlanResult
from cobble.errors import InvalidRequestError, StorageError
from cobble.prompts.registry import PromptRegistry, PromptRole
from cobble.storage.json_values import JsonObject, encode_json_object

_LOGGER = logging.getLogger(__name__)


@dataclass(frozen=True, slots=True)
class PromptStateRecord:
    """One atomically published DSH Prompt state."""

    path: Path
    plan_id: str
    role: PromptRole
    stable_prefix_sha256: str
    dynamic_context_sha256: str


class PromptStateWriter:
    """Publish the exact stable prefix and selected dynamic context for DSH."""

    def __init__(self, *, prompts: PromptRegistry, state_path: Path) -> None:
        self._prompts = prompts
        self._state_path = state_path.resolve()

    @classmethod
    def from_runtime(
        cls,
        *,
        prompts: PromptRegistry,
        dsh_home: Path,
    ) -> PromptStateWriter:
        """Build the default Cobble-managed state path under DSH home.

        ADR-0032: the new directory wins. An existing legacy state file is
        still read so an upgraded installation does not look empty.
        """

        current = dsh_home / "cobble-prompt" / "state.json"
        legacy = dsh_home / "cairn-prompt" / "state.json"
        if not current.exists() and legacy.exists():
            _LOGGER.warning(
                "using legacy prompt state path %s; migrate to %s",
                legacy,
                current,
            )
            return cls(prompts=prompts, state_path=legacy)
        return cls(prompts=prompts, state_path=current)

    def write(self, *, plan: ContextPlanResult, role: PromptRole) -> PromptStateRecord:
        """Atomically publish one sendable plan for the DSH plugin."""

        if plan.record.role != role.value:
            raise InvalidRequestError(
                code="context.plan_role_mismatch",
                message="Context Plan role does not match Prompt state role",
            )
        if not plan.record.sendable:
            raise InvalidRequestError(
                code="context.plan_blocked",
                message="Blocked Context Plan must not be published to DSH",
            )
        dynamic_context = _render_dynamic_context(self._prompts, role, plan)
        stable_prefix = self._prompts.stable_prefix(role)
        template_id, prompt_version = self._prompts.template_identity(role)
        state: JsonObject = {
            "schema_version": "1.0",
            "role": role.value,
            "prompt_version_id": f"{template_id}@{prompt_version}",
            "plan_id": plan.record.id,
            "plan_sha256": plan.record.plan_sha256,
            "stable_prefix_material": self._prompts.stable_prefix_material(role),
            "stable_prefix_sha256": self._prompts.stable_prefix_sha256(role),
            "stable_prefix_text": stable_prefix,
            "stable_prefix_text_sha256": sha256(stable_prefix.encode("utf-8")).hexdigest(),
            "dynamic_context": dynamic_context,
            "dynamic_context_sha256": sha256(dynamic_context.encode("utf-8")).hexdigest(),
            "estimated_tokens": plan.record.estimated_tokens,
            "input_budget_tokens": plan.record.input_budget_tokens,
        }
        encoded, _ = encode_json_object(state)
        _atomic_write(self._state_path, encoded)
        return PromptStateRecord(
            path=self._state_path,
            plan_id=plan.record.id,
            role=role,
            stable_prefix_sha256=str(state["stable_prefix_sha256"]),
            dynamic_context_sha256=str(state["dynamic_context_sha256"]),
        )


def _render_dynamic_context(
    prompts: PromptRegistry,
    role: PromptRole,
    plan: ContextPlanResult,
) -> str:
    case_parts: list[str] = []
    evidence_parts: list[str] = []
    user_request = ""
    for segment in plan.segments:
        if segment.kind == "user_request":
            user_request = segment.content
        elif segment.kind == "case_context" or segment.kind.startswith("summary:"):
            case_parts.append(segment.content)
        else:
            evidence_parts.append(segment.content)
    if not user_request:
        raise InvalidRequestError(
            code="context.user_request_missing",
            message="Context Plan does not contain a user request",
        )
    rendered = prompts.render(
        role,
        {
            "case_context": "\n\n".join(case_parts),
            "recent_evidence": "\n\n".join(evidence_parts),
            "user_request": user_request,
        },
    )
    return rendered.dynamic_context


def _atomic_write(path: Path, content: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    temporary_path: Path | None = None
    try:
        with tempfile.NamedTemporaryFile(
            mode="w",
            encoding="utf-8",
            newline="\n",
            dir=path.parent,
            prefix=f".{path.name}.",
            suffix=".tmp",
            delete=False,
        ) as temporary:
            temporary.write(content)
            temporary.flush()
            os.fsync(temporary.fileno())
            temporary_path = Path(temporary.name)
        temporary_path.replace(path)
    except OSError as exc:
        if temporary_path is not None:
            temporary_path.unlink(missing_ok=True)
        raise StorageError("Prompt state could not be published") from exc

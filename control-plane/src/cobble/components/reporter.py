"""Read-only Reporter turn adapters. DSH performs model inference only."""

import json
from collections.abc import Callable
from dataclasses import dataclass, field
from typing import Protocol

from cobble.components.configuration import ConfigurationRecord
from cobble.components.model_resolution import (
    ResolvedModel,
    dsh_provider_environment,
    resolve_profile,
)
from cobble.errors import ModelTurnError
from cobble.harness.dsh_runtime import DshRuntimeAdapter, DshRuntimeConfig
from cobble.settings import MODEL_ONLY_PATCH, HarnessSettings
from cobble.storage.json_values import JsonObject


@dataclass(frozen=True, slots=True)
class ReporterTurnInput:
    model: ConfigurationRecord = field(repr=False)
    agent: ConfigurationRecord = field(repr=False)
    title: str
    bounded_input: JsonObject
    budget_tokens: int
    timeout_seconds: float
    resolved: ResolvedModel | None = None


@dataclass(frozen=True, slots=True)
class ReporterTurnOutput:
    markdown: str
    generation_mode: str


class ReporterRunner(Protocol):
    @property
    def mode(self) -> str: ...

    def run(self, request: ReporterTurnInput) -> ReporterTurnOutput: ...


class DshReporterRunner:
    """Execute one model-only DSH turn with the configured Reporter profile."""

    def __init__(
        self,
        settings: HarnessSettings,
        *,
        runtime_factory: Callable[[DshRuntimeConfig], DshRuntimeAdapter] | None = None,
    ) -> None:
        self._settings = settings
        self._runtime_factory = runtime_factory or DshRuntimeAdapter

    @property
    def mode(self) -> str:
        return "model"

    def run(self, request: ReporterTurnInput) -> ReporterTurnOutput:
        runtime = self._runtime_factory(self._runtime_config(request))
        try:
            runtime.start()
            result = runtime.run(_prompt(request))
        finally:
            runtime.close()
        if result.error_code is not None:
            raise ModelTurnError(
                result.error_message or "Reporter provider turn failed",
                code=result.error_code,
            )
        return ReporterTurnOutput(markdown=result.final_response, generation_mode="model")

    def _runtime_config(self, request: ReporterTurnInput) -> DshRuntimeConfig:
        # Resolve once: the DSH runtime receives explicit fields and never
        # re-derives defaults from the harness settings.
        resolved = request.resolved or resolve_profile(
            request.model, profile_source="model_profile"
        )
        spec = resolved.spec
        max_tokens = max(1, min(resolved.max_tokens, request.budget_tokens))
        environment = dsh_provider_environment(resolved)
        patches = tuple(dict.fromkeys((*self._settings.effective_patches, MODEL_ONLY_PATCH)))
        return DshRuntimeConfig(
            profile=self._settings.profile,
            patches=patches,
            dsh_home=self._settings.dsh_home,
            workspace=self._settings.workspace,
            provider=spec.dsh_provider,
            model=resolved.model,
            reasoning_effort=resolved.runtime_reasoning_effort,
            max_tokens=max_tokens,
            env=environment,
            api_format=resolved.format,
            base_url=resolved.base_url,
            api_key=resolved.api_key,
            initialize_timeout_seconds=self._settings.initialize_timeout_seconds,
            request_timeout_seconds=min(
                request.timeout_seconds, max(1.0, resolved.request_timeout_seconds)
            ),
            shutdown_timeout_seconds=self._settings.shutdown_timeout_seconds,
        )


class DeterministicReporterRunner:
    """Explicit test/fallback reporter. The Report records this generation mode."""

    @property
    def mode(self) -> str:
        return "deterministic_fallback"

    def run(self, request: ReporterTurnInput) -> ReporterTurnOutput:
        evidence = request.bounded_input.get("evidence_ids")
        evidence_ids = evidence if isinstance(evidence, list) else []
        challenge = request.bounded_input.get("challenge")
        task = request.bounded_input.get("task")
        challenge_title = (
            str(challenge.get("title", request.title))
            if isinstance(challenge, dict)
            else request.title
        )
        task_goal = str(task.get("goal", "")) if isinstance(task, dict) else ""
        lines = [
            f"# {request.title}",
            "",
            "## Challenge",
            "",
            f"- {challenge_title}",
            "",
            "## Task",
            "",
            f"- {task_goal}" if task_goal else "- No task summary.",
            "",
            "## Evidence",
            "",
        ]
        lines.extend(f"- `{item}`" for item in evidence_ids if isinstance(item, str))
        if not evidence_ids:
            lines.append("- No evidence IDs were supplied.")
        lines.extend(
            [
                "",
                "## Assessment",
                "",
                "Deterministic fallback output. Verify every claim against the cited Evidence IDs.",
                "",
            ]
        )
        return ReporterTurnOutput(
            markdown="\n".join(lines),
            generation_mode="deterministic_fallback",
        )


def _prompt(request: ReporterTurnInput) -> str:
    system_prompt = request.agent.config.get("system_prompt")
    system = system_prompt if isinstance(system_prompt, str) else ""
    bounded = json.dumps(
        request.bounded_input,
        ensure_ascii=False,
        sort_keys=True,
        separators=(",", ":"),
    )
    return (
        f"{system}\n\n"
        "You are a read-only report agent. Do not call tools, shell, network, filesystem, or MCP. "
        "Return only a non-empty Markdown report with at least one heading. "
        "Use only the bounded input below. Do not invent evidence or credentials.\n\n"
        f"Report title: {request.title}\n"
        f"Bounded input JSON:\n{bounded}\n"
    )


def _text(value: object, default: str) -> str:
    return value if isinstance(value, str) and value else default


def _optional(value: object) -> str | None:
    return value if isinstance(value, str) and value else None


def _integer(value: object, default: int) -> int:
    if isinstance(value, int) and not isinstance(value, bool) and value > 0:
        return value
    return default

"""Layered model resolution: override > Agent > project default > global default."""

from __future__ import annotations

from dataclasses import dataclass

from pydantic import JsonValue

from cobble.components.configuration import ConfigurationRecord, ConfigurationService
from cobble.components.model_resolution import (
    OVERRIDE_FIELDS,
    ResolvedModel,
    resolve_profile,
)
from cobble.errors import (
    ConflictError,
    InvalidRequestError,
    ResourceNotFoundError,
)
from cobble.storage.agent_sessions import AgentSessionRepository
from cobble.storage.cases import CaseRepository
from cobble.storage.json_values import JsonObject
from cobble.storage.model_overrides import ModelOverrideRecord, ModelOverrideRepository
from cobble.storage.projects import ProjectChallengeRepository, ProjectRecord
from cobble.storage.tasks import TaskRepository

_ALLOWED_OVERRIDE_KEYS = frozenset(("model_profile_id", *OVERRIDE_FIELDS))
_MISSING_PROFILE_CODES = {
    "session_override": "model.override_model_missing",
    "task_override": "model.override_model_missing",
    "agent_profile": "model.agent_model_missing",
    "project_default": "model.project_default_missing",
    "global_default": "model.global_default_missing",
}


@dataclass(frozen=True, slots=True)
class ModelResolutionOutcome:
    """Resolved model plus the context and layer documents used to build it."""

    model: ResolvedModel
    environment: str
    project_id: str | None
    task_id: str | None
    session_id: str | None
    agent_profile_id: str | None
    layers: dict[str, dict[str, JsonValue]]


class ModelResolutionService:
    """Resolve one effective model and manage partial task/session overrides."""

    def __init__(
        self,
        *,
        configurations: ConfigurationService,
        tasks: TaskRepository,
        sessions: AgentSessionRepository,
        cases: CaseRepository,
        projects: ProjectChallengeRepository,
        overrides: ModelOverrideRepository,
    ) -> None:
        self._configurations = configurations
        self._tasks = tasks
        self._sessions = sessions
        self._cases = cases
        self._projects = projects
        self._overrides = overrides

    def resolve(
        self,
        *,
        environment: str | None = None,
        project_id: str | None = None,
        task_id: str | None = None,
        session_id: str | None = None,
        agent_profile_id: str | None = None,
    ) -> ModelResolutionOutcome:
        """Resolve one explicit effective model without copying whole profiles."""

        resolved_environment = environment
        derived_task_id = task_id
        if session_id is not None:
            session = self._sessions.get(session_id)
            if derived_task_id is not None and derived_task_id != session.task_id:
                raise InvalidRequestError(
                    code="model.resolution_scope_mismatch",
                    message="Session does not belong to the requested Task",
                )
            derived_task_id = session.task_id
        if derived_task_id is not None:
            task = self._tasks.get(derived_task_id)
            case = self._cases.get(task.case_id)
            if project_id is not None and project_id != case.project_id:
                raise InvalidRequestError(
                    code="model.resolution_scope_mismatch",
                    message="Task does not belong to the requested Project",
                )
            project_id = case.project_id
            if resolved_environment is not None and resolved_environment != case.environment:
                raise InvalidRequestError(
                    code="model.environment_mismatch",
                    message="Task belongs to another environment",
                )
            resolved_environment = case.environment
        if project_id is not None:
            project = self._projects.get_project(project_id)
            if resolved_environment is None:
                resolved_environment = project.environment
            elif resolved_environment != project.environment:
                raise InvalidRequestError(
                    code="model.environment_mismatch",
                    message="Project belongs to another environment",
                )
        else:
            project = None
        session_override = (
            self._overrides.get("session", session_id) if session_id is not None else None
        )
        task_override = (
            self._overrides.get("task", derived_task_id) if derived_task_id is not None else None
        )
        selected_agent_id = agent_profile_id or (
            project.default_agent_id if project is not None and project.default_agent_id else None
        )
        agent: ConfigurationRecord | None = None
        if selected_agent_id is not None:
            agent = self._load_agent(selected_agent_id)
            if (agent.project_id is not None or agent.scope == "project") and project is None:
                project = self._projects.get_project(agent.project_id or "")
                if resolved_environment is None:
                    resolved_environment = project.environment
            if resolved_environment is None:
                resolved_environment = agent.environment
            elif agent.environment != resolved_environment:
                raise InvalidRequestError(
                    code="model.agent_environment_mismatch",
                    message="AgentProfile belongs to another environment",
                )
        if resolved_environment is None:
            resolved_environment = "production"

        layers: dict[str, dict[str, JsonValue]] = {}
        if session_override is not None:
            layers["session_override"] = _filtered(session_override.overrides)
        if task_override is not None:
            layers["task_override"] = _filtered(task_override.overrides)
        if agent is not None:
            agent_overrides = agent.config.get("model_overrides")
            if isinstance(agent_overrides, dict):
                filtered = _filtered(agent_overrides)
                if filtered:
                    layers["agent_override"] = filtered

        profile_id, profile_source = self._select_profile_reference(
            environment=resolved_environment,
            project=project,
            agent=agent,
            session_override=session_override,
            task_override=task_override,
        )
        if profile_id is None or profile_source is None:
            raise ResourceNotFoundError(
                code="model.default_missing",
                message=(
                    "No ModelProfile is selected for this scope; set a global default, "
                    "a project default, or a task/session override"
                ),
            )
        if agent is not None:
            layers["agent_profile"] = {
                "model_profile_id": str(agent.config.get("model_profile_id"))
            }
        if project is not None and project.default_model_id:
            layers["project_default"] = {"model_profile_id": project.default_model_id}
        if profile_source == "global_default":
            layers["global_default"] = {"model_profile_id": profile_id}
        profile = self._load_profile(
            profile_id, environment=resolved_environment, source=profile_source
        )
        overrides: list[tuple[str, dict[str, JsonValue]]] = []
        for layer in ("session_override", "task_override", "agent_override"):
            if layer in layers:
                overrides.append((layer, layers[layer]))
        resolved = resolve_profile(profile, profile_source=profile_source, overrides=overrides)
        return ModelResolutionOutcome(
            model=resolved,
            environment=resolved_environment,
            project_id=project_id,
            task_id=derived_task_id,
            session_id=session_id,
            agent_profile_id=selected_agent_id,
            layers=layers,
        )

    def get_override(self, scope_type: str, scope_id: str) -> ModelOverrideRecord:
        self._require_scope_target(scope_type, scope_id)
        record = self._overrides.get(scope_type, scope_id)
        if record is None:
            raise ResourceNotFoundError(
                code="model.override_not_found",
                message="No model override exists for this scope",
            )
        return record

    def set_override(
        self, scope_type: str, scope_id: str, overrides: JsonObject
    ) -> ModelOverrideRecord:
        self._require_scope_target(scope_type, scope_id)
        filtered = _filtered(overrides)
        if not filtered:
            raise InvalidRequestError(
                code="model.override_empty",
                message="A model override must set at least one field",
            )
        return self._overrides.upsert(scope_type, scope_id, filtered)

    def clear_override(self, scope_type: str, scope_id: str) -> None:
        self._require_scope_target(scope_type, scope_id)
        self._overrides.delete(scope_type, scope_id)

    def _require_scope_target(self, scope_type: str, scope_id: str) -> None:
        if scope_type == "task":
            self._tasks.get(scope_id)
        elif scope_type == "session":
            self._sessions.get(scope_id)
        else:
            raise InvalidRequestError(
                code="model.override_scope_invalid",
                message="Model overrides only support task or session scope",
            )

    def _select_profile_reference(
        self,
        *,
        environment: str,
        project: ProjectRecord | None,
        agent: ConfigurationRecord | None,
        session_override: ModelOverrideRecord | None,
        task_override: ModelOverrideRecord | None,
    ) -> tuple[str | None, str | None]:
        for layer, record in (
            ("session_override", session_override),
            ("task_override", task_override),
        ):
            if record is not None:
                value = record.overrides.get("model_profile_id")
                if isinstance(value, str) and value:
                    return value, layer
        if agent is not None:
            value = agent.config.get("model_profile_id")
            if isinstance(value, str) and value:
                return value, "agent_profile"
        if project is not None and project.default_model_id:
            return project.default_model_id, "project_default"
        default_profile = self._configurations.default_model_profile(environment)
        if default_profile is not None:
            return default_profile.id, "global_default"
        return None, None

    def _load_agent(self, agent_profile_id: str) -> ConfigurationRecord:
        try:
            agent = self._configurations.get(agent_profile_id)
        except ResourceNotFoundError as exc:
            raise ResourceNotFoundError(
                code="model.agent_profile_missing",
                message=f"AgentProfile {agent_profile_id} was not found",
            ) from exc
        if agent.kind != "agent_profile":
            raise InvalidRequestError(
                code="model.agent_profile_invalid",
                message="The selected Agent layer is not an AgentProfile",
            )
        if not agent.enabled:
            raise ConflictError(
                code="model.agent_profile_disabled",
                message=f"AgentProfile {agent_profile_id} is disabled",
            )
        return agent

    def _load_profile(
        self, profile_id: str, *, environment: str, source: str
    ) -> ConfigurationRecord:
        try:
            profile = self._configurations.get(profile_id)
        except ResourceNotFoundError as exc:
            raise ResourceNotFoundError(
                code=_MISSING_PROFILE_CODES.get(source, "model.profile_missing"),
                message=f"ModelProfile {profile_id} selected by {source} was not found",
            ) from exc
        if profile.kind != "model_profile":
            raise InvalidRequestError(
                code="model.profile_invalid",
                message=f"Resource {profile_id} is not a ModelProfile",
            )
        if not profile.enabled:
            raise ConflictError(
                code="model.profile_disabled",
                message=f"ModelProfile {profile_id} selected by {source} is disabled",
            )
        if profile.environment != environment:
            raise InvalidRequestError(
                code="model.profile_environment_mismatch",
                message=f"ModelProfile {profile_id} belongs to another environment",
            )
        # The execution boundary needs the write-only credential; the public
        # resolution document never includes it.
        return self._configurations.with_resolved_secrets(profile)


def _filtered(source: object) -> dict[str, JsonValue]:
    if not isinstance(source, dict):
        return {}
    result: dict[str, JsonValue] = {}
    for key, value in source.items():
        if key not in _ALLOWED_OVERRIDE_KEYS or value is None:
            continue
        result[str(key)] = value
    return result

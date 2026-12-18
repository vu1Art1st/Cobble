"""Typed access to control-plane components on application state."""

from fastapi import Request

from cobble.components.agent_orchestrator import AgentOrchestrator
from cobble.components.agent_turn import AgentTurnCoordinator
from cobble.components.artifact_catalog import ArtifactCatalog
from cobble.components.audit_log import AuditLog
from cobble.components.case_catalog import CaseCatalog
from cobble.components.challenge_flags import ChallengeFlagService
from cobble.components.configuration import ConfigurationService
from cobble.components.evidence_catalog import EvidenceCatalog
from cobble.components.harness_control import HarnessControl
from cobble.components.model_resolution_service import ModelResolutionService
from cobble.components.projects import ProjectChallengeService
from cobble.components.reports import ReportService
from cobble.components.task_catalog import TaskCatalog
from cobble.components.task_events import TaskEventLog
from cobble.components.task_execution import TaskExecutionJournal
from cobble.components.task_recovery import TaskRecoveryCoordinator
from cobble.components.tool_review import ToolReview
from cobble.components.workbench import WorkbenchService
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.components.workbench_graph import WorkbenchGraphService
from cobble.components.workbench_sessions import WorkbenchSessionService
from cobble.components.workspace_settings import WorkspaceSettingsService
from cobble.context import ContextPolicyCatalog
from cobble.context.compactor import ContextCompactor
from cobble.context.planner import ContextPlanner
from cobble.harness.prompt_state import PromptStateWriter
from cobble.harness.session_mirror import SessionMirror
from cobble.prompts import PromptRegistry
from cobble.settings import EventStreamSettings, SettingsStore, StorageSettings
from cobble.storage.usage import UsageLedgerRepository
from cobble.storage.workbench_turns import WorkbenchTurnRepository
from cobble.tools.broker import ToolBroker
from cobble.tools.catalog import ToolCatalog
from cobble.tools.frida_sessions import FridaSessionManager
from cobble.tools.frida_templates import FridaTemplateRegistry


def get_artifact_catalog(request: Request) -> ArtifactCatalog:
    """Return the case-scoped Artifact catalog."""

    catalog: ArtifactCatalog = request.app.state.artifact_catalog
    return catalog


def get_storage_settings(request: Request) -> StorageSettings:
    """Return validated storage settings."""

    store: SettingsStore = request.app.state.settings_store
    return store.get_storage()


def get_case_catalog(request: Request) -> CaseCatalog:
    """Return the application case catalog."""

    catalog: CaseCatalog = request.app.state.case_catalog
    return catalog


def get_task_catalog(request: Request) -> TaskCatalog:
    """Return the application task catalog."""

    catalog: TaskCatalog = request.app.state.task_catalog
    return catalog


def get_task_execution_journal(request: Request) -> TaskExecutionJournal:
    """Return the task transition journal."""

    journal: TaskExecutionJournal = request.app.state.task_execution_journal
    return journal


def get_challenge_flag_service(request: Request) -> ChallengeFlagService:
    """Return the read-only view of core's flag ledger."""

    service: ChallengeFlagService = request.app.state.challenge_flag_service
    return service


def get_workbench_graph_service(request: Request) -> WorkbenchGraphService:
    """Return the read-only dual-graph projection service."""

    service: WorkbenchGraphService = request.app.state.workbench_graph_service
    return service


def get_workbench_session_service(request: Request) -> WorkbenchSessionService:
    """Return the Session read model."""

    service: WorkbenchSessionService = request.app.state.workbench_session_service
    return service


def get_workspace_settings_service(request: Request) -> WorkspaceSettingsService:
    """Return the workspace settings fact owner."""

    service: WorkspaceSettingsService = request.app.state.workspace_settings_service
    return service


def get_workbench_turn_repository(request: Request) -> WorkbenchTurnRepository:
    """Return the persisted turn history."""

    turns: WorkbenchTurnRepository = request.app.state.workbench_turn_repository
    return turns


def get_task_event_log(request: Request) -> TaskEventLog:
    """Return the append-only task event log."""

    event_log: TaskEventLog = request.app.state.task_event_log
    return event_log


def get_evidence_catalog(request: Request) -> EvidenceCatalog:
    """Return the application evidence catalog."""

    catalog: EvidenceCatalog = request.app.state.evidence_catalog
    return catalog


def get_event_settings(request: Request) -> EventStreamSettings:
    """Return validated task streaming settings."""

    store: SettingsStore = request.app.state.settings_store
    return store.get_events()


def get_tool_review(request: Request) -> ToolReview:
    """Return the tool run review component."""

    review: ToolReview = request.app.state.tool_review
    return review


def get_tool_broker(request: Request) -> ToolBroker:
    """Return the single registered tool execution boundary."""

    broker: ToolBroker = request.app.state.tool_broker
    return broker


def get_tool_catalog(request: Request) -> ToolCatalog:
    """Return the checksum-locked static tool catalog."""

    catalog: ToolCatalog = request.app.state.tool_catalog
    return catalog


def get_audit_log(request: Request) -> AuditLog:
    """Return the case audit component."""

    audit: AuditLog = request.app.state.audit_log
    return audit


def get_harness_control(request: Request) -> HarnessControl:
    """Return the managed DSH runtime controller."""

    control: HarnessControl = request.app.state.harness_control
    return control


def get_session_mirror(request: Request) -> SessionMirror:
    """Return the DSH Session mirror component."""

    mirror: SessionMirror = request.app.state.session_mirror
    return mirror


def get_prompt_registry(request: Request) -> PromptRegistry:
    """Return the verified Prompt registry."""

    registry: PromptRegistry = request.app.state.prompt_registry
    return registry


def get_context_policy_catalog(request: Request) -> ContextPolicyCatalog:
    """Return the active Context Policy catalog."""

    catalog: ContextPolicyCatalog = request.app.state.context_policy_catalog
    return catalog


def get_context_planner(request: Request) -> ContextPlanner:
    """Return the deterministic Context Planner."""

    planner: ContextPlanner = request.app.state.context_planner
    return planner


def get_context_compactor(request: Request) -> ContextCompactor:
    """Return the deterministic Context Compactor."""

    compactor: ContextCompactor = request.app.state.context_compactor
    return compactor


def get_prompt_state_writer(request: Request) -> PromptStateWriter:
    """Return the DSH Prompt state publisher."""

    writer: PromptStateWriter = request.app.state.prompt_state_writer
    return writer


def get_agent_turn_coordinator(request: Request) -> AgentTurnCoordinator:
    """Return the serialized prompt-bound turn coordinator."""

    coordinator: AgentTurnCoordinator = request.app.state.agent_turn_coordinator
    return coordinator


def get_workbench_service(request: Request) -> WorkbenchService:
    """Return the read-only workbench projection service."""

    service: WorkbenchService = request.app.state.workbench_service
    return service


def get_task_recovery_coordinator(request: Request) -> TaskRecoveryCoordinator:
    """Return the serialized manual checkpoint/recovery component."""

    coordinator: TaskRecoveryCoordinator = request.app.state.task_recovery_coordinator
    return coordinator


def get_configuration_service(request: Request) -> ConfigurationService:
    """Return the versioned backend configuration service."""

    service: ConfigurationService = request.app.state.configuration_service
    return service


def get_model_resolution_service(request: Request) -> ModelResolutionService:
    """Return the layered model resolution service."""

    service: ModelResolutionService = request.app.state.model_resolution_service
    return service


def get_usage_ledger_repository(request: Request) -> UsageLedgerRepository:
    """Return the persistent Usage Ledger repository."""

    usage: UsageLedgerRepository = request.app.state.usage_ledger_repository
    return usage


def get_agent_orchestrator(request: Request) -> AgentOrchestrator:
    """Return the planner/worker orchestration component."""

    orchestrator: AgentOrchestrator = request.app.state.agent_orchestrator
    return orchestrator


def get_frida_session_manager(request: Request) -> FridaSessionManager:
    """Return the process-local managed Frida session registry."""

    manager: FridaSessionManager = request.app.state.frida_session_manager
    return manager


def get_frida_templates(request: Request) -> FridaTemplateRegistry:
    """Return the verified Frida template allowlist."""

    templates: FridaTemplateRegistry = request.app.state.frida_templates
    return templates


def get_report_service(request: Request) -> ReportService:
    """Return the durable Markdown report service."""

    service: ReportService = request.app.state.report_service
    return service


def get_project_challenge_service(request: Request) -> ProjectChallengeService:
    """Return the persistent Project/Challenge domain service."""

    service: ProjectChallengeService = request.app.state.project_challenge_service
    return service


def get_workbench_event_log(request: Request) -> WorkbenchEventLog:
    """Return the append-only Workbench event log."""

    event_log: WorkbenchEventLog = request.app.state.workbench_event_log
    return event_log

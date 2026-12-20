"""FastAPI application entry point."""

import hashlib
import logging
import os
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager
from pathlib import Path
from typing import Literal

from fastapi import FastAPI, Request
from fastapi.responses import FileResponse
from fastapi.staticfiles import StaticFiles
from pydantic import BaseModel, ConfigDict

from cobble.api.errors import register_error_handling
from cobble.api.routers.agent_turns import router as agent_turns_router
from cobble.api.routers.agent_runtime import router as agent_runtime_router
from cobble.api.routers.artifacts import router as artifacts_router
from cobble.api.routers.auth import legal_router as legal_router
from cobble.api.routers.auth import router as auth_router
from cobble.api.routers.audit import router as audit_router
from cobble.api.routers.cases import router as cases_router
from cobble.api.routers.challenge_flags import router as challenge_flags_router
from cobble.api.routers.configuration import router as configuration_router
from cobble.api.routers.context import router as context_router
from cobble.api.routers.context_policy import router as context_policy_router
from cobble.api.routers.events import router as events_router
from cobble.api.routers.evidence import router as evidence_router
from cobble.api.routers.frida import router as frida_router
from cobble.api.routers.harness import router as harness_router
from cobble.api.routers.harness_diagnostics import router as harness_diagnostics_router
from cobble.api.routers.mcp_tools import router as mcp_tools_router
from cobble.api.routers.model_aliases import router as model_aliases_router
from cobble.api.routers.model_resolution import router as model_resolution_router
from cobble.api.routers.orchestration import router as orchestration_router
from cobble.api.routers.projects import router as projects_router
from cobble.api.routers.prompts import router as prompts_router
from cobble.api.routers.reports import router as reports_router
from cobble.api.routers.sessions import router as sessions_router
from cobble.api.routers.tasks import router as tasks_router
from cobble.api.routers.tool_calls import router as tool_calls_router
from cobble.api.routers.tool_definitions import router as tool_definitions_router
from cobble.api.routers.tool_readiness import router as tool_readiness_router
from cobble.api.routers.tool_review import router as tool_review_router
from cobble.api.routers.turns import router as turns_router
from cobble.api.routers.usage import router as usage_router
from cobble.api.routers.workbench import router as workbench_router
from cobble.api.routers.workbench_graph import router as workbench_graph_router
from cobble.api.routers.workspace_settings import router as workspace_settings_router
from cobble.audit.exporter import AuditExporter
from cobble.auth.middleware import install_security_gateway
from cobble.auth.service import AuthService
from cobble.components.agent_orchestrator import AgentOrchestrator
from cobble.components.agent_turn import AgentTurnCoordinator
from cobble.components.artifact_catalog import ArtifactCatalog
from cobble.components.audit_log import AuditLog
from cobble.components.case_catalog import CaseCatalog
from cobble.components.challenge_flags import ChallengeFlagService
from cobble.components.configuration import ConfigurationService
from cobble.components.evidence_catalog import EvidenceCatalog
from cobble.components.harness_control import HarnessControl
from cobble.components.idempotency import IdempotencyService
from cobble.components.model_resolution_service import ModelResolutionService
from cobble.components.projects import ProjectChallengeService
from cobble.components.reporter import (
    DeterministicReporterRunner,
    DshReporterRunner,
    ReporterRunner,
)
from cobble.components.reports import ReportService
from cobble.components.task_catalog import TaskCatalog
from cobble.components.task_events import TaskEventLog
from cobble.components.task_execution import TaskExecutionJournal
from cobble.components.task_recovery import TaskRecoveryCoordinator
from cobble.components.tool_review import ToolReview
from cobble.components.workbench import WorkbenchService
from cobble.components.workbench_core_events import CoreEventProjector
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.components.workbench_graph import WorkbenchGraphService
from cobble.components.workbench_sessions import WorkbenchSessionService
from cobble.components.workspace_settings import WorkspaceSettingsService
from cobble.context import ContextPolicyCatalog
from cobble.context.compactor import ContextCompactor
from cobble.context.planner import ContextPlanner
from cobble.core.client import CoreProjectChallengeClient
from cobble.core.secrets import CoreSecretClient
from cobble.harness.prompt_state import PromptStateWriter
from cobble.harness.session_mirror import SessionMirror
from cobble.prompts import PromptRegistry
from cobble.settings import SettingsStore
from cobble.storage.agent_sessions import AgentSessionRepository
from cobble.storage.approvals import ApprovalRepository
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.audit import AuditRepository, GlobalAuditRepository
from cobble.storage.auth import AuthRepository
from cobble.storage.cases import CaseRepository
from cobble.storage.context_policies import ContextPolicyRepository
from cobble.storage.context_records import ContextPlanRepository, ContextSummaryRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.dsh_sessions import DshSessionRepository
from cobble.storage.events import TaskEventRepository
from cobble.storage.evidence import EvidenceStore
from cobble.storage.intents import TaskIntentRepository
from cobble.storage.leases import LeaseRepository
from cobble.storage.migrations import MigrationRunner
from cobble.storage.model_overrides import ModelOverrideRepository
from cobble.storage.projects import ProjectChallengeRepository
from cobble.storage.prompts import PromptVersionRepository
from cobble.storage.task_checkpoints import TaskCheckpointRepository
from cobble.storage.tasks import TaskRepository
from cobble.storage.tool_runs import ToolRunRepository
from cobble.storage.usage import UsageLedgerRepository
from cobble.storage.workbench_core_events import CoreEventCursorRepository
from cobble.storage.workbench_events import WorkbenchEventRepository
from cobble.storage.workbench_turns import WorkbenchTurnRepository
from cobble.storage.workspace_settings import WorkspaceSettingsRepository
from cobble.tools.automation_handlers import automation_handlers
from cobble.tools.broker import ToolBroker
from cobble.tools.catalog import ToolCatalog
from cobble.tools.external_process import ExternalProcessRunner
from cobble.tools.frida_sessions import FridaSessionManager
from cobble.tools.frida_templates import FridaTemplateRegistry
from cobble.tools.handlers import default_handlers
from cobble.tools.mcp_tools import McpToolHandler
from cobble.tools.readiness import OfflineToolReadiness
from cobble.tools.web_client import SafeWebClient


_AUTH_LOGGER = logging.getLogger(__name__)


def _env_flag(name: str) -> bool:
    return os.environ.get(name, "").strip().lower() in {"1", "true", "yes", "on"}


def _env_int(name: str, default: int) -> int:
    raw = os.environ.get(name, "").strip()
    if not raw:
        return default
    try:
        value = int(raw)
    except ValueError:
        return default
    return value if value > 0 else default


def _build_id() -> str:
    explicit = os.environ.get("COBBLE_BUILD_ID", "").strip()
    if explicit:
        return explicit
    frontend_index = Path(__file__).resolve().parents[3] / "frontend" / "dist" / "index.html"
    try:
        stat = frontend_index.stat()
        digest = hashlib.sha256(
            f"{frontend_index}:{stat.st_size}:{stat.st_mtime_ns}".encode()
        ).hexdigest()[:16]
    except OSError:
        digest = "dev"
    return digest


class HealthResponse(BaseModel):
    """Health response exposed to local clients."""

    model_config = ConfigDict(extra="forbid")

    status: Literal["ok"]
    service: Literal["cobble"]


def create_app(
    settings_store: SettingsStore | None = None,
    *,
    harness_control_override: HarnessControl | None = None,
    session_mirror_override: SessionMirror | None = None,
    tool_readiness_override: OfflineToolReadiness | None = None,
    report_runner_override: ReporterRunner | None = None,
    core_project_challenge: CoreProjectChallengeClient | None = None,
) -> FastAPI:
    """Build the local control plane with validated dependencies."""

    store = settings_store or SettingsStore.load()
    storage_settings = store.get_storage()
    database = SqliteDatabase.from_settings(storage_settings)
    migrations = MigrationRunner(database, storage_settings.migrations_path)
    case_repository = CaseRepository(database)
    audit_repository = AuditRepository(database)
    auth_service = AuthService(
        AuthRepository(database),
        disabled=_env_flag("COBBLE_AUTH_DISABLED"),
        idle_seconds=_env_int("COBBLE_AUTH_IDLE_SECONDS", 12 * 3600),
        absolute_seconds=_env_int("COBBLE_AUTH_ABSOLUTE_SECONDS", 7 * 24 * 3600),
        max_failures=_env_int("COBBLE_AUTH_MAX_FAILURES", 5),
        failure_window_seconds=_env_int("COBBLE_AUTH_FAILURE_WINDOW_SECONDS", 15 * 60),
        max_ip_failures=_env_int("COBBLE_AUTH_MAX_IP_FAILURES", 30),
    )
    app_version = os.environ.get("COBBLE_VERSION", "0.1.0")
    build_id = _build_id()
    audit_log = AuditLog(
        audit=audit_repository,
        exporter=AuditExporter(
            audit=audit_repository,
            cases=case_repository,
            data_root=storage_settings.data_root,
        ),
        cases=case_repository,
        global_audit=GlobalAuditRepository(database),
    )
    event_repository = TaskEventRepository(database)
    task_event_log = TaskEventLog(event_repository)
    artifact_store = ArtifactStore(database, storage_settings)
    task_repository = TaskRepository(database)
    evidence_store = EvidenceStore(database, artifact_store, storage_settings)
    artifact_catalog = ArtifactCatalog(
        artifact_store,
        max_ingest_bytes=storage_settings.artifact_ingest_limit_bytes,
        audit=audit_log,
    )
    tool_run_repository = ToolRunRepository(database)
    case_catalog = CaseCatalog(case_repository, audit_log)
    workbench_event_repository = WorkbenchEventRepository(database)
    workbench_event_log = WorkbenchEventLog(workbench_event_repository)
    task_catalog = TaskCatalog(task_repository, event_repository, audit_log)
    evidence_catalog = EvidenceCatalog(evidence_store, artifact_store)
    tool_catalog = ToolCatalog.load(store.get_tools())
    prompt_registry = PromptRegistry.load(
        store.get_prompts(),
        tool_catalog_version=tool_catalog.catalog_version,
        repository=PromptVersionRepository(database),
    )
    device_settings = store.get_device()
    reverse_settings = store.get_reverse()
    automation_settings = store.get_automation()
    configured_executables = frozenset(
        executable
        for executable in (
            device_settings.adb_executable,
            device_settings.frida_executable,
            device_settings.frida_ps_executable,
            reverse_settings.jadx_executable,
            automation_settings.shell.executable,
        )
        if executable is not None
    )
    process_runner = ExternalProcessRunner(
        allowed_executables=configured_executables,
        allowed_cwd_roots=(storage_settings.data_root,),
    )
    context_policy_catalog = ContextPolicyCatalog.from_settings(
        store.get_context_policy(),
        repository=ContextPolicyRepository(database),
    )
    context_plan_repository = ContextPlanRepository(database)
    context_summary_repository = ContextSummaryRepository(database)
    context_planner = ContextPlanner(
        plans=context_plan_repository,
        summaries=context_summary_repository,
        policies=context_policy_catalog,
        prompts=prompt_registry,
        cases=case_repository,
        tasks=task_repository,
        evidence=evidence_store,
        tool_runs=tool_run_repository,
    )
    context_compactor = ContextCompactor(
        summaries=context_summary_repository,
        policies=context_policy_catalog,
        tasks=task_repository,
        evidence=evidence_store,
        tool_runs=tool_run_repository,
    )
    prompt_state_writer = PromptStateWriter.from_runtime(
        prompts=prompt_registry,
        dsh_home=store.get_harness().dsh_home,
    )
    agent_session_repository = AgentSessionRepository(database)
    task_checkpoint_repository = TaskCheckpointRepository(database)
    workbench_turn_repository = WorkbenchTurnRepository(database)
    task_intent_repository = TaskIntentRepository(database)
    usage_ledger_repository = UsageLedgerRepository(database)
    approval_repository = ApprovalRepository(database)
    lease_repository = LeaseRepository(database)
    frida_templates = FridaTemplateRegistry.load(device_settings)
    frida_session_manager = FridaSessionManager(
        settings=device_settings,
        runner=process_runner,
        leases=lease_repository,
        templates=frida_templates,
        artifacts=artifact_store,
        runs=tool_run_repository,
        working_directory=storage_settings.data_root,
        max_output_bytes=tool_catalog.limits.max_output_bytes,
    )
    handlers = default_handlers(
        cases=case_repository,
        evidence=evidence_store,
        artifacts=artifact_store,
        device=device_settings,
        reverse=reverse_settings,
        process_runner=process_runner,
        working_directory=storage_settings.data_root,
        frida_sessions=frida_session_manager,
        frida_templates=frida_templates,
    )
    handlers.update(
        automation_handlers(
            settings=automation_settings,
            tasks=task_repository,
            runner=process_runner,
            web_client=SafeWebClient(automation_settings.web),
            data_root=storage_settings.data_root,
        )
    )
    tool_broker = ToolBroker(
        catalog=tool_catalog,
        cases=case_repository,
        tasks=task_repository,
        runs=tool_run_repository,
        approvals=approval_repository,
        leases=lease_repository,
        artifacts=artifact_store,
        evidence=evidence_store,
        handlers=handlers,
        events=task_event_log,
        audit=audit_log,
    )
    tool_review = ToolReview(
        approvals=approval_repository,
        runs=tool_run_repository,
        audit=audit_log,
        events=workbench_event_log,
    )
    harness_control = harness_control_override or HarnessControl.from_settings(store.get_harness())
    workspace_settings_service = WorkspaceSettingsService(
        settings=WorkspaceSettingsRepository(database),
        events=workbench_event_log,
        log_level=store.get_server().log_level,
    )
    # The reservation window is a workspace setting the backend enforces, so the
    # idempotency service resolves it per reservation rather than at startup.
    idempotency_service = IdempotencyService(
        database,
        retention=lambda: workspace_settings_service.retention(),
    )
    workbench_session_service = WorkbenchSessionService(
        sessions=agent_session_repository,
        cases=case_repository,
        turns=workbench_turn_repository,
        usage=usage_ledger_repository,
        events=workbench_event_log,
        audit=audit_log,
        harness=harness_control,
    )
    tool_readiness = tool_readiness_override or OfflineToolReadiness(
        Path(__file__).resolve().parents[3] / "tools" / "manifest.json"
    )
    session_mirror = session_mirror_override or SessionMirror(
        repository=DshSessionRepository(database),
        dsh_home=store.get_harness().dsh_home,
    )
    task_execution_journal = TaskExecutionJournal(
        tasks=task_repository,
        checkpoints=task_checkpoint_repository,
        plans=context_plan_repository,
        sessions=agent_session_repository,
        events=task_event_log,
        audit=audit_log,
        workbench_events=workbench_event_log,
    )
    agent_turn_coordinator = AgentTurnCoordinator(
        planner=context_planner,
        prompt_state=prompt_state_writer,
        control=harness_control,
        sessions=agent_session_repository,
        journal=task_execution_journal,
        mirror=session_mirror,
        usage=usage_ledger_repository,
        turns=workbench_turn_repository,
    )
    task_recovery_coordinator = TaskRecoveryCoordinator(task_execution_journal)
    agent_orchestrator = AgentOrchestrator(
        turns=agent_turn_coordinator,
        journal=task_execution_journal,
        intents=task_intent_repository,
        tools=tool_broker,
        catalog=tool_catalog,
    )

    workbench_service = WorkbenchService(database)
    core_client = core_project_challenge or CoreProjectChallengeClient.from_environment()
    core_event_projector = CoreEventProjector(
        core=core_client,
        events=workbench_event_repository,
        cursors=CoreEventCursorRepository(database),
    )
    project_challenge_repository = ProjectChallengeRepository(database)
    project_challenge_service = ProjectChallengeService(
        repository=project_challenge_repository,
        cases=case_catalog,
        artifacts=artifact_store,
        events=workbench_event_log,
        core=core_client,
        core_events=core_event_projector,
        max_import_bytes=storage_settings.artifact_ingest_limit_bytes,
    )
    challenge_flag_service = ChallengeFlagService(
        core=core_client,
        challenges=project_challenge_repository,
    )
    workbench_graph_service = WorkbenchGraphService(core=core_client)
    core_secret_client = CoreSecretClient.from_environment()
    configuration_service = ConfigurationService(
        database,
        events=workbench_event_log,
        core_secrets=core_secret_client,
        audit=audit_log,
    )
    model_override_repository = ModelOverrideRepository(database)
    model_resolution_service = ModelResolutionService(
        configurations=configuration_service,
        tasks=task_repository,
        sessions=agent_session_repository,
        cases=case_repository,
        projects=project_challenge_repository,
        overrides=model_override_repository,
    )
    # Phase 4B: approved MCP tools execute through the broker and core's stdio
    # client. Wired here because the broker is built before configuration.
    tool_broker.set_mcp_handler(
        McpToolHandler(configuration=configuration_service, core=core_client)
    )
    report_runner = report_runner_override or DshReporterRunner(store.get_harness())
    report_service = ReportService(
        database,
        configurations=configuration_service,
        resolution=model_resolution_service,
        artifacts=artifact_store,
        events=workbench_event_log,
        audit=audit_log,
        runner=report_runner,
        fallback_runner=DeterministicReporterRunner(),
    )

    @asynccontextmanager
    async def lifespan(application: FastAPI) -> AsyncIterator[None]:
        migrations.apply_pending()
        if auth_service.disabled:
            _AUTH_LOGGER.warning(
                "COBBLE_AUTH_DISABLED=1: workbench authentication is DISABLED for this run; "
                "do not expose this instance outside tests/development"
            )
        database.ping()
        # Phase 3B: move any legacy plaintext credentials into core and purge
        # them. Idempotent: after the first run nothing is left to move.
        configuration_service.migrate_plaintext_secrets()
        idempotency_service.purge_expired()
        tool_run_repository.interrupt_running()
        lease_repository.release_all()
        usage_ledger_repository.interrupt_running()
        task_execution_journal.interrupt_process_restart_tasks()
        agent_session_repository.interrupt_running()
        prompt_registry.initialize()
        context_policy_catalog.initialize()
        application.state.database = database
        application.state.migrations = migrations
        application.state.settings_store = store
        application.state.database = database
        application.state.auth_service = auth_service
        application.state.app_version = app_version
        application.state.build_id = build_id
        application.state.artifact_store = artifact_store
        application.state.artifact_catalog = artifact_catalog
        application.state.evidence_store = evidence_store
        application.state.case_catalog = case_catalog
        application.state.task_catalog = task_catalog
        application.state.task_event_log = task_event_log
        application.state.workbench_turn_repository = workbench_turn_repository
        application.state.workbench_session_service = workbench_session_service
        application.state.workspace_settings_service = workspace_settings_service
        application.state.challenge_flag_service = challenge_flag_service
        application.state.task_execution_journal = task_execution_journal
        application.state.evidence_catalog = evidence_catalog
        application.state.tool_broker = tool_broker
        application.state.tool_catalog = tool_catalog
        application.state.tool_review = tool_review
        application.state.tool_readiness = tool_readiness
        application.state.audit_log = audit_log
        application.state.harness_control = harness_control
        application.state.session_mirror = session_mirror
        application.state.prompt_registry = prompt_registry
        application.state.context_policy_catalog = context_policy_catalog
        application.state.context_planner = context_planner
        application.state.context_compactor = context_compactor
        application.state.prompt_state_writer = prompt_state_writer
        application.state.agent_turn_coordinator = agent_turn_coordinator
        application.state.task_recovery_coordinator = task_recovery_coordinator
        application.state.usage_ledger_repository = usage_ledger_repository
        application.state.agent_orchestrator = agent_orchestrator
        application.state.workbench_service = workbench_service
        application.state.workbench_event_log = workbench_event_log
        application.state.idempotency_service = idempotency_service
        application.state.project_challenge_service = project_challenge_service
        application.state.core_event_projector = core_event_projector
        application.state.configuration_service = configuration_service
        application.state.model_resolution_service = model_resolution_service
        application.state.report_service = report_service
        report_service.start()
        application.state.frida_session_manager = frida_session_manager
        application.state.frida_templates = frida_templates
        try:
            yield
        finally:
            report_service.stop()
            frida_session_manager.close()
            harness_control.close()

    application = FastAPI(
        title="Cobble",
        version="0.1.0",
        docs_url="/api/docs",
        openapi_url="/api/openapi.json",
        lifespan=lifespan,
    )
    application.state.database = database
    application.state.migrations = migrations
    application.state.settings_store = store
    application.state.auth_service = auth_service
    application.state.app_version = app_version
    application.state.build_id = build_id
    application.state.artifact_store = artifact_store
    application.state.artifact_catalog = artifact_catalog
    application.state.evidence_store = evidence_store
    application.state.case_catalog = case_catalog
    application.state.task_catalog = task_catalog
    application.state.task_event_log = task_event_log
    application.state.workbench_turn_repository = workbench_turn_repository
    application.state.workbench_session_service = workbench_session_service
    application.state.workspace_settings_service = workspace_settings_service
    application.state.challenge_flag_service = challenge_flag_service
    application.state.task_execution_journal = task_execution_journal
    application.state.evidence_catalog = evidence_catalog
    application.state.tool_broker = tool_broker
    application.state.tool_catalog = tool_catalog
    application.state.tool_review = tool_review
    application.state.tool_readiness = tool_readiness
    application.state.audit_log = audit_log
    application.state.harness_control = harness_control
    application.state.session_mirror = session_mirror
    application.state.prompt_registry = prompt_registry
    application.state.context_policy_catalog = context_policy_catalog
    application.state.context_planner = context_planner
    application.state.context_compactor = context_compactor
    application.state.prompt_state_writer = prompt_state_writer
    application.state.agent_turn_coordinator = agent_turn_coordinator
    application.state.task_recovery_coordinator = task_recovery_coordinator
    application.state.usage_ledger_repository = usage_ledger_repository
    application.state.agent_orchestrator = agent_orchestrator
    application.state.workbench_service = workbench_service
    application.state.workbench_graph_service = workbench_graph_service
    application.state.workbench_event_log = workbench_event_log
    application.state.idempotency_service = idempotency_service
    application.state.project_challenge_service = project_challenge_service
    application.state.configuration_service = configuration_service
    application.state.model_resolution_service = model_resolution_service
    application.state.report_service = report_service
    application.state.frida_session_manager = frida_session_manager
    application.state.frida_templates = frida_templates
    # Security gateway must be registered before error handling so the request
    # id / error envelope middleware wraps it and every refusal is well-formed.
    install_security_gateway(application, auth_service)
    register_error_handling(
        application,
        idempotency=idempotency_service,
        require_for_legacy=store.get_server().require_idempotency_key,
    )
    application.include_router(auth_router)
    application.include_router(legal_router)
    application.include_router(cases_router)
    application.include_router(prompts_router)
    application.include_router(context_policy_router)
    application.include_router(context_router)
    application.include_router(tasks_router)
    application.include_router(challenge_flags_router)
    application.include_router(sessions_router)
    application.include_router(turns_router)
    application.include_router(agent_turns_router)
    application.include_router(agent_runtime_router)
    application.include_router(orchestration_router)
    application.include_router(artifacts_router)
    application.include_router(frida_router)
    application.include_router(evidence_router)
    application.include_router(tool_calls_router)
    application.include_router(tool_review_router)
    application.include_router(tool_definitions_router)
    application.include_router(tool_readiness_router)
    application.include_router(audit_router)
    application.include_router(harness_router)
    application.include_router(harness_diagnostics_router)
    application.include_router(usage_router)
    application.include_router(workbench_router)
    application.include_router(workbench_graph_router)
    application.include_router(model_resolution_router)
    application.include_router(projects_router)
    application.include_router(events_router)
    application.include_router(configuration_router)
    application.include_router(model_aliases_router)
    application.include_router(mcp_tools_router)
    application.include_router(workspace_settings_router)
    application.include_router(reports_router)

    frontend_dist = Path(__file__).resolve().parents[3] / "frontend" / "dist"
    if frontend_dist.is_dir():
        assets = frontend_dist / "assets"
        if assets.is_dir():
            application.mount("/assets", StaticFiles(directory=assets), name="assets")

        @application.get("/", include_in_schema=False)
        async def frontend_index() -> FileResponse:
            return FileResponse(frontend_dist / "index.html")

    @application.get("/api/v1/health", response_model=HealthResponse, tags=["system"])
    async def health(request: Request) -> HealthResponse:
        """Report local service and storage health."""

        database_from_state: SqliteDatabase = request.app.state.database
        database_from_state.ping()
        return HealthResponse(status="ok", service="cobble")

    return application


app = create_app()

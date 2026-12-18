"""Durable asynchronous Markdown reports through a read-only Reporter runner."""

import logging
import os
import sqlite3
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta
from hashlib import sha256
from threading import Lock
from time import monotonic
from typing import TYPE_CHECKING, cast
from uuid import uuid4

from pydantic import JsonValue

from cobble.components.configuration import ConfigurationRecord, ConfigurationService
from cobble.components.model_resolution import ResolvedModel
from cobble.components.model_resolution_service import ModelResolutionService
from cobble.components.reporter import (
    DeterministicReporterRunner,
    ReporterRunner,
    ReporterTurnInput,
)
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.errors import (
    CobbleError,
    ConflictError,
    InvalidRequestError,
    ResourceNotFoundError,
    StorageError,
)
from cobble.storage import report_leases
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.report_leases import ReportLease
from cobble.storage.values import utc_now_text

if TYPE_CHECKING:
    from cobble.components.audit_log import AuditLog

_LOGGER = logging.getLogger(__name__)
_MAX_MARKDOWN_BYTES = 1024 * 1024


@dataclass(frozen=True, slots=True)
class ReportRecord:
    id: str
    case_id: str
    challenge_id: str | None
    task_id: str
    session_id: str | None
    agent_profile_id: str
    title: str
    status: str
    version: int | None
    artifact_id: str | None
    evidence_ids: tuple[str, ...]
    failure: JsonObject | None
    generation_mode: str | None
    attempt_count: int
    created_at: str
    updated_at: str
    generated_at: str | None


@dataclass(frozen=True, slots=True)
class ReportRevisionRecord:
    report_id: str
    version: int
    artifact_id: str
    created_at: str


class ReportService:
    """Queue report attempts and atomically publish immutable revisions."""

    def __init__(
        self,
        database: SqliteDatabase,
        *,
        configurations: ConfigurationService,
        resolution: ModelResolutionService | None = None,
        artifacts: ArtifactStore,
        events: WorkbenchEventLog,
        audit: AuditLog | None = None,
        runner: ReporterRunner,
        fallback_runner: DeterministicReporterRunner | None = None,
        holder: str | None = None,
        lease_ttl_seconds: float = 0.0,
    ) -> None:
        self._database = database
        # A lease is owned by one process; the holder identity is what a takeover
        # replaces and what every completion checks before writing.
        self._holder = (holder or _default_holder()).strip()[:128]
        self._lease_ttl_seconds = max(0.0, lease_ttl_seconds)
        self._configurations = configurations
        self._resolution = resolution
        self._artifacts = artifacts
        self._events = events
        self._audit = audit
        self._runner = runner
        self._fallback_runner = fallback_runner
        self._executor: ThreadPoolExecutor | None = None
        self._executor_lock = Lock()

    def start(self) -> None:
        # Only leases whose owner is gone are reconciled. A report another live
        # process is generating keeps its lease, so starting a second control
        # plane no longer interrupts the first one's work.
        now = utc_now_text()
        reclaimed: list[tuple[str, str, int, str]] = []
        rows: list[sqlite3.Row] = []
        with self._database.transaction() as connection:
            for lease in report_leases.expired(connection, now=now):
                if not report_leases.release(
                    connection, report_id=lease.report_id, holder=lease.holder
                ):
                    continue
                self._reclaim(connection, lease.report_id, now)
                reclaimed.append((lease.report_id, lease.holder, lease.attempt_no, "expired"))
            # A running report without any lease row has no owner: the claim and
            # the status flip are one transaction, so this is either a database
            # written before leases existed or a lease that was already released.
            for row in connection.execute(
                "SELECT id FROM reports WHERE status = 'running' AND id NOT IN "
                "(SELECT report_id FROM report_leases)"
            ).fetchall():
                report_id = str(row["id"])
                attempt = connection.execute(
                    "SELECT MAX(attempt_no) AS attempt FROM report_attempts WHERE report_id = ?",
                    (report_id,),
                ).fetchone()
                self._reclaim(connection, report_id, now)
                reclaimed.append((report_id, "", int(attempt["attempt"] or 0), "no_lease"))
            rows = connection.execute(
                "SELECT id FROM reports WHERE status = 'queued' ORDER BY created_at, id"
            ).fetchall()
        for report_id, holder, attempt_no, reason in reclaimed:
            _LOGGER.warning(
                "Reclaimed an unowned report report_id=%s holder=%s attempt=%d reason=%s",
                report_id,
                holder or "<none>",
                attempt_no,
                reason,
            )
            self._publish_lease_event(
                report_id,
                holder=holder,
                attempt_no=attempt_no,
                event_type="report.lease_reclaimed",
                reason=reason,
            )
        self._ensure_executor()
        for row in rows:
            self._submit(str(row["id"]))

    def stop(self) -> None:
        with self._executor_lock:
            executor = self._executor
            self._executor = None
        if executor is not None:
            executor.shutdown(wait=True, cancel_futures=False)

    def create(
        self,
        *,
        case_id: str,
        task_id: str,
        agent_profile_id: str,
        title: str,
        evidence_ids: tuple[str, ...],
        session_id: str | None = None,
        allow_deterministic_fallback: bool = False,
    ) -> ReportRecord:
        context = self._validate_inputs(
            case_id=case_id,
            task_id=task_id,
            agent_profile_id=agent_profile_id,
            session_id=session_id,
            evidence_ids=evidence_ids,
        )
        report_id = f"rpt_{uuid4().hex}"
        now = utc_now_text()
        evidence_json, _ = encode_json_object({"items": list(evidence_ids)})
        input_summary_json, _ = encode_json_object(
            {
                "allow_deterministic_fallback": allow_deterministic_fallback,
                "evidence_count": len(evidence_ids),
            }
        )
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO reports (
                        id, schema_version, case_id, task_id, agent_profile_id, title,
                        status, input_evidence_ids_json, challenge_id, session_id,
                        generation_mode, input_summary_json, attempt_count, created_at, updated_at
                    )
                    VALUES (?, '1.0', ?, ?, ?, ?, 'queued', ?, ?, ?, ?, ?, 0, ?, ?)
                    """,
                    (
                        report_id,
                        case_id,
                        task_id,
                        agent_profile_id,
                        title,
                        evidence_json,
                        context["challenge_id"],
                        session_id,
                        self._runner.mode,
                        input_summary_json,
                        now,
                        now,
                    ),
                )
                record = _read_report(connection, report_id)
        except sqlite3.Error as exc:
            raise StorageError("Report could not be queued") from exc
        self._ensure_executor()
        self._submit(report_id)
        return record

    def retry(self, report_id: str) -> ReportRecord:
        current = self.get(report_id)
        if current.status in {"queued", "running"}:
            raise ConflictError(
                code="report.in_progress", message="Report is already queued or running"
            )
        now = utc_now_text()
        with self._database.transaction() as connection:
            connection.execute(
                "UPDATE reports SET status = 'queued', generation_mode = ?, "
                "updated_at = ? WHERE id = ?",
                (self._runner.mode, now, report_id),
            )
            record = _read_report(connection, report_id)
        self._ensure_executor()
        self._submit(report_id)
        return record

    def get(self, report_id: str) -> ReportRecord:
        with self._database.connect() as connection:
            return _read_report(connection, report_id)

    def list_for_case(
        self, *, case_id: str, environment: str = "production", limit: int = 50
    ) -> tuple[ReportRecord, ...]:
        with self._database.connect() as connection:
            rows = connection.execute(
                "SELECT reports.id FROM reports JOIN cases ON cases.id = reports.case_id "
                "WHERE reports.case_id = ? AND cases.environment = ? "
                "ORDER BY reports.updated_at DESC, reports.id DESC LIMIT ?",
                (case_id, environment, max(1, min(limit, 200))),
            ).fetchall()
            return tuple(_read_report(connection, str(row["id"])) for row in rows)

    def revisions(self, report_id: str) -> tuple[ReportRevisionRecord, ...]:
        self.get(report_id)
        with self._database.connect() as connection:
            rows = connection.execute(
                "SELECT report_id, version, artifact_id, created_at FROM report_revisions "
                "WHERE report_id = ? ORDER BY version DESC",
                (report_id,),
            ).fetchall()
        return tuple(
            ReportRevisionRecord(
                report_id=str(row["report_id"]),
                version=int(row["version"]),
                artifact_id=str(row["artifact_id"]),
                created_at=str(row["created_at"]),
            )
            for row in rows
        )

    def content(self, report_id: str) -> tuple[ReportRecord, bytes]:
        report = self.get(report_id)
        if report.artifact_id is None:
            raise ResourceNotFoundError(
                code="report.artifact_not_found",
                message="Report has no successful Markdown Artifact",
            )
        return report, self._artifacts.read_bytes(report.case_id, report.artifact_id)

    def _ensure_executor(self) -> None:
        with self._executor_lock:
            if self._executor is None:
                self._executor = ThreadPoolExecutor(
                    max_workers=4, thread_name_prefix="cobble-report"
                )

    def _submit(self, report_id: str) -> None:
        with self._executor_lock:
            if self._executor is None:
                raise StorageError("Report worker is not running")
            self._executor.submit(self._run, report_id)

    def _run(self, report_id: str) -> None:
        started_monotonic = monotonic()
        try:
            report, attempt_no, takeover = self._mark_running(report_id)
        except CobbleError:
            return
        if takeover is not None:
            _LOGGER.warning(
                "Took over an expired report lease report_id=%s previous_holder=%s",
                report_id,
                takeover.holder,
            )
            self._publish_lease_event(
                report_id,
                holder=takeover.holder,
                attempt_no=takeover.attempt_no,
                event_type="report.lease_taken_over",
                reason="expired",
            )
        self._events.publish(
            event_type="report.started",
            subject_type="report",
            subject_id=report_id,
            scope_kind="case",
            project_id=self._project_id(report.case_id),
            challenge_id=report.challenge_id,
            case_id=report.case_id,
            task_id=report.task_id,
            session_id=report.session_id,
            data={"report_id": report_id, "attempt": attempt_no},
        )
        try:
            agent, model = self._validate_agent(report.agent_profile_id, report.case_id)
            resolved = self._resolve_effective_model(report, agent, model)
            bounded_input = self._report_input(report)
            try:
                output = self._runner.run(
                    ReporterTurnInput(
                        model=model,
                        agent=agent,
                        title=report.title,
                        bounded_input=bounded_input,
                        budget_tokens=_budget(agent),
                        timeout_seconds=_timeout(agent),
                        resolved=resolved,
                    )
                )
            except CobbleError:
                if not self._fallback_allowed(report) or self._fallback_runner is None:
                    raise
                output = self._fallback_runner.run(
                    ReporterTurnInput(
                        model=model,
                        agent=agent,
                        title=report.title,
                        bounded_input=bounded_input,
                        budget_tokens=_budget(agent),
                        timeout_seconds=_timeout(agent),
                        resolved=resolved,
                    )
                )
            markdown = _validate_markdown(output.markdown)
            artifact = self._artifacts.put_bytes(
                case_id=report.case_id,
                content=markdown.encode("utf-8"),
                mime_type="text/markdown",
                source_kind="report_markdown",
            )
            self._complete(
                report=report,
                attempt_no=attempt_no,
                artifact_id=artifact.id,
                generation_mode=output.generation_mode,
                started_monotonic=started_monotonic,
            )
        except CobbleError as exc:
            self._fail(
                report=report,
                attempt_no=attempt_no,
                code=exc.code,
                message=exc.message,
                started_monotonic=started_monotonic,
            )
        except Exception:
            _LOGGER.exception("Report generation failed report_id=%s", report_id)
            self._fail(
                report=report,
                attempt_no=attempt_no,
                code="report.generation_failed",
                message="Reporter failed unexpectedly",
                started_monotonic=started_monotonic,
            )

    def _mark_running(self, report_id: str) -> tuple[ReportRecord, int, ReportLease | None]:
        """Claim the report's lease and flip it to running in one transaction.

        The claim is the conditional upsert in `report_leases`; a live lease held
        by another process makes this a `report.in_progress` conflict, never a
        second generation. An expired lease is taken over and reported back so the
        caller can record it.
        """

        now = utc_now_text()
        with self._database.transaction() as connection:
            current = _read_report(connection, report_id)
            if current.status != "queued":
                raise ConflictError(code="report.not_queued", message="Report is not queued")
            attempt_no = current.attempt_count + 1
            previous, acquired = report_leases.claim(
                connection,
                report_id=report_id,
                holder=self._holder,
                attempt_no=attempt_no,
                acquired_at=now,
                expires_at=_expiry(now, self._lease_ttl(current)),
            )
            if not acquired:
                live = report_leases.read(connection, report_id)
                raise ConflictError(
                    code="report.in_progress",
                    message="Another control-plane process is generating this report",
                    hint=(
                        f"lease holder {live.holder} until {live.expires_at}"
                        if live is not None
                        else "the report is already claimed"
                    ),
                )
            cursor = connection.execute(
                "UPDATE reports SET status = 'running', attempt_count = ?, generation_mode = ?, "
                "updated_at = ? WHERE id = ? AND status = 'queued'",
                (attempt_no, self._runner.mode, now, report_id),
            )
            if cursor.rowcount != 1:
                raise ConflictError(code="report.not_queued", message="Report is not queued")
            connection.execute(
                "INSERT INTO report_attempts (id, schema_version, report_id, attempt_no, "
                "generation_mode, status, started_at) VALUES (?, '1.0', ?, ?, ?, 'running', ?)",
                (f"rat_{uuid4().hex}", report_id, attempt_no, self._runner.mode, now),
            )
            taken_over = previous is not None and previous.holder != self._holder
            displaced = previous if taken_over else None
            return _read_report(connection, report_id), attempt_no, displaced

    def _reclaim(self, connection: sqlite3.Connection, report_id: str, now: str) -> None:
        """Move an unowned report back to queued so it is generated again."""

        connection.execute(
            "UPDATE report_attempts SET status = 'interrupted', finished_at = ? "
            "WHERE report_id = ? AND status = 'running'",
            (now, report_id),
        )
        connection.execute(
            "UPDATE reports SET status = 'queued', updated_at = ? "
            "WHERE id = ? AND status = 'running'",
            (now, report_id),
        )

    def _lease_ttl(self, report: ReportRecord) -> float:
        """How long one generation may hold the lease before it is reclaimable."""

        if self._lease_ttl_seconds > 0:
            return self._lease_ttl_seconds
        try:
            agent = self._configurations.get(report.agent_profile_id)
        except CobbleError:
            return 1800.0
        # The reporter call may fall back to the deterministic runner once, so the
        # budget is two turns plus a margin for artifact writing.
        return max(300.0, 2 * _timeout(agent) + 120.0)

    def _complete(
        self,
        *,
        report: ReportRecord,
        attempt_no: int,
        artifact_id: str,
        generation_mode: str,
        started_monotonic: float,
    ) -> None:
        now = utc_now_text()
        next_version = (report.version or 0) + 1
        latency_ms = max(0, round((monotonic() - started_monotonic) * 1000))
        content = self._artifacts.read_bytes(report.case_id, artifact_id)
        response_sha256 = sha256(content).hexdigest()
        try:
            with self._database.transaction() as connection:
                if not report_leases.release(connection, report_id=report.id, holder=self._holder):
                    raise ConflictError(
                        code="report.lease_lost",
                        message="This process no longer owns the report lease",
                        hint=(
                            "The report was taken over after the lease expired; "
                            "the new owner will finish it."
                        ),
                    )
                connection.execute(
                    "UPDATE reports SET status = 'completed', current_version = ?, "
                    "artifact_id = ?, "
                    "failure_json = NULL, generation_mode = ?, generated_at = ?, updated_at = ? "
                    "WHERE id = ?",
                    (next_version, artifact_id, generation_mode, now, now, report.id),
                )
                connection.execute(
                    "INSERT INTO report_revisions (id, report_id, schema_version, version, "
                    "artifact_id, created_at) VALUES (?, ?, '1.0', ?, ?, ?)",
                    (f"rpr_{uuid4().hex}", report.id, next_version, artifact_id, now),
                )
                connection.execute(
                    "UPDATE report_attempts SET status = 'completed', generation_mode = ?, "
                    "response_sha256 = ?, artifact_id = ?, finished_at = ? "
                    "WHERE report_id = ? AND attempt_no = ?",
                    (generation_mode, response_sha256, artifact_id, now, report.id, attempt_no),
                )
        except sqlite3.Error as exc:
            raise StorageError("Report revision could not be stored") from exc
        self._events.publish(
            event_type="report.completed",
            subject_type="report",
            subject_id=report.id,
            scope_kind="case",
            project_id=self._project_id(report.case_id),
            challenge_id=report.challenge_id,
            case_id=report.case_id,
            task_id=report.task_id,
            session_id=report.session_id,
            data={
                "report_id": report.id,
                "version": next_version,
                "artifact_id": artifact_id,
                "generation_mode": generation_mode,
                "latency_ms": latency_ms,
            },
        )

    def _fail(
        self,
        *,
        report: ReportRecord,
        attempt_no: int,
        code: str,
        message: str,
        started_monotonic: float,
    ) -> None:
        now = utc_now_text()
        latency_ms = max(0, round((monotonic() - started_monotonic) * 1000))
        failure, _ = encode_json_object(
            {"code": code, "message": message[:2000], "attempt": attempt_no}
        )
        lost = False
        try:
            with self._database.transaction() as connection:
                if not report_leases.release(connection, report_id=report.id, holder=self._holder):
                    # Another process owns this report now; leave its state alone
                    # and record that we stopped writing.
                    lost = True
                else:
                    connection.execute(
                        "UPDATE reports SET status = 'failed', failure_json = ?, updated_at = ? "
                        "WHERE id = ?",
                        (failure, now, report.id),
                    )
                    connection.execute(
                        "UPDATE report_attempts SET status = 'failed', error_code = ?, "
                        "error_message = ?, finished_at = ? WHERE report_id = ? AND attempt_no = ?",
                        (code, message[:2000], now, report.id, attempt_no),
                    )
        except ConflictError:
            raise
        except sqlite3.Error as exc:
            raise StorageError("Report failure could not be stored") from exc
        if lost:
            _LOGGER.warning(
                "Report lease was taken over before failure was recorded report_id=%s",
                report.id,
            )
            self._publish_lease_event(
                report.id,
                holder=self._holder,
                attempt_no=attempt_no,
                event_type="report.lease_lost",
                reason="taken_over",
            )
            return
        self._events.publish(
            event_type="report.failed",
            subject_type="report",
            subject_id=report.id,
            scope_kind="case",
            project_id=self._project_id(report.case_id),
            challenge_id=report.challenge_id,
            case_id=report.case_id,
            task_id=report.task_id,
            session_id=report.session_id,
            data={
                "report_id": report.id,
                "attempt": attempt_no,
                "error_code": code,
                "latency_ms": latency_ms,
            },
        )

    def _publish_lease_event(
        self,
        report_id: str,
        *,
        holder: str,
        attempt_no: int,
        event_type: str,
        reason: str,
    ) -> None:
        """Record a lease transition in the event stream and the case audit chain.

        Both records are advisory: the lease is already decided by the conditional
        write, so a failure to append must not change the outcome. It is logged
        instead of raised.
        """

        payload: JsonObject = {
            "report_id": report_id,
            "holder": holder,
            # The attempt that lost the lease, not the one taking over: the
            # audit answer to "who was displaced" is the useful one.
            "displaced_attempt": attempt_no,
            "reason": reason,
        }
        try:
            with self._database.connect() as connection:
                row = connection.execute(
                    "SELECT case_id FROM reports WHERE id = ?", (report_id,)
                ).fetchone()
            case_id = None if row is None else str(row["case_id"])
            if self._audit is not None and case_id is not None:
                # A takeover is a fact about who ran what: it belongs in the
                # case's tamper-evident chain, not only on the live stream.
                self._audit.append(
                    case_id=case_id,
                    kind=event_type,
                    actor=f"report_service:{holder}",
                    payload=payload,
                )
            self._events.publish(
                event_type=event_type,
                subject_type="report",
                subject_id=report_id,
                scope_kind="case",
                project_id=self._project_id(case_id) if case_id is not None else None,
                case_id=case_id,
                data=payload,
            )
        except sqlite3.Error, StorageError:
            _LOGGER.exception("Report lease event could not be published report_id=%s", report_id)

    def _validate_inputs(
        self,
        *,
        case_id: str,
        task_id: str,
        agent_profile_id: str,
        session_id: str | None,
        evidence_ids: tuple[str, ...],
    ) -> JsonObject:
        self._validate_agent(agent_profile_id, case_id)
        _, case = self._task_and_case(case_id, task_id)
        if len(set(evidence_ids)) != len(evidence_ids):
            raise InvalidRequestError(
                code="report.evidence_duplicate", message="Report evidence_ids must be unique"
            )
        if evidence_ids:
            placeholders = ", ".join("?" for _ in evidence_ids)
            with self._database.connect() as connection:
                row = connection.execute(
                    f"SELECT COUNT(*) AS count FROM evidence_refs "
                    f"WHERE case_id = ? AND id IN ({placeholders})",
                    (case_id, *evidence_ids),
                ).fetchone()
            if row is None or int(row["count"]) != len(evidence_ids):
                raise InvalidRequestError(
                    code="report.evidence_invalid",
                    message="Every Evidence ID must belong to the report case",
                )
        if session_id is not None:
            with self._database.connect() as connection:
                row = connection.execute(
                    "SELECT case_id, task_id FROM agent_sessions WHERE id = ?", (session_id,)
                ).fetchone()
            if row is None or str(row["case_id"]) != case_id or str(row["task_id"]) != task_id:
                raise InvalidRequestError(
                    code="report.session_scope_mismatch",
                    message="Report Session must belong to the same case and task",
                )
        return {"challenge_id": str(case["challenge_id"])}

    def _resolve_effective_model(
        self,
        report: ReportRecord,
        agent: ConfigurationRecord,
        model: ConfigurationRecord,
    ) -> ResolvedModel | None:
        """Resolve the layered effective model once for this report execution."""

        del agent
        if self._resolution is None:
            return None
        outcome = self._resolution.resolve(
            task_id=report.task_id,
            session_id=report.session_id,
            agent_profile_id=report.agent_profile_id,
        )
        del model
        return outcome.model

    def _validate_agent(
        self, agent_profile_id: str, case_id: str
    ) -> tuple[ConfigurationRecord, ConfigurationRecord]:
        agent = self._configurations.get(agent_profile_id)
        if (
            agent.kind != "agent_profile"
            or not agent.enabled
            or agent.config.get("role") != "reporter"
            or agent.config.get("permission_mode") != "read_only"
            or agent.config.get("tool_allowlist")
        ):
            raise InvalidRequestError(
                code="report.agent_invalid",
                message="Report requires an enabled read-only Reporter AgentProfile without tools",
            )
        model_id = agent.config.get("model_profile_id")
        if not isinstance(model_id, str):
            raise InvalidRequestError(
                code="report.model_profile_missing",
                message="Reporter AgentProfile has no ModelProfile",
            )
        model = self._configurations.get(model_id)
        if model.kind != "model_profile" or not model.enabled:
            raise InvalidRequestError(
                code="report.model_profile_invalid",
                message="Reporter ModelProfile is missing or disabled",
            )
        # The execution boundary needs the write-only credential to pass it to
        # DSH explicitly; the API projection still never returns it.
        model = self._configurations.with_resolved_secrets(model)
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT environment FROM cases WHERE id = ?", (case_id,)
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="report.case_not_found", message="Report case was not found"
            )
        environment = str(row["environment"])
        if agent.environment != environment or model.environment != environment:
            raise InvalidRequestError(
                code="report.environment_mismatch",
                message="Reporter profiles and case must use the same environment",
            )
        return agent, model

    def _task_and_case(self, case_id: str, task_id: str) -> tuple[sqlite3.Row, sqlite3.Row]:
        with self._database.connect() as connection:
            task = connection.execute(
                "SELECT id, case_id, goal FROM tasks WHERE id = ?", (task_id,)
            ).fetchone()
            case = connection.execute(
                "SELECT id, name, challenge_id, environment FROM cases WHERE id = ?", (case_id,)
            ).fetchone()
        if task is None or str(task["case_id"]) != case_id:
            raise ResourceNotFoundError(
                code="report.task_not_found",
                message="Report task was not found in this case",
            )
        if case is None or case["challenge_id"] is None:
            raise InvalidRequestError(
                code="report.challenge_scope_missing",
                message="Report case does not have a Challenge scope",
            )
        return task, case

    def _report_input(self, report: ReportRecord) -> JsonObject:
        task, case = self._task_and_case(report.case_id, report.task_id)
        with self._database.connect() as connection:
            challenge = connection.execute(
                "SELECT title, category, description, status FROM challenges WHERE id = ?",
                (str(case["challenge_id"]),),
            ).fetchone()
            tool_rows = connection.execute(
                "SELECT id, tool, action, status, result_json FROM tool_runs "
                "WHERE task_id = ? ORDER BY created_at, id LIMIT 100",
                (report.task_id,),
            ).fetchall()
        challenge_summary: JsonObject = {
            "title": str(challenge["title"]) if challenge is not None else "",
            "category": str(challenge["category"]) if challenge is not None else "",
            "description": str(challenge["description"])[:4000] if challenge is not None else "",
            "status": str(challenge["status"]) if challenge is not None else "",
        }
        tools: list[JsonObject] = []
        for row in tool_rows:
            result = row["result_json"]
            summary = ""
            if result is not None:
                value = decode_json_object(str(result)).get("summary")
                summary = str(value)[:500] if isinstance(value, str) else ""
            tools.append(
                {
                    "id": str(row["id"]),
                    "tool": str(row["tool"]),
                    "action": str(row["action"]),
                    "status": str(row["status"]),
                    "summary": summary,
                }
            )
        return {
            "challenge": challenge_summary,
            "task": {"id": str(task["id"]), "goal": str(task["goal"])[:4000]},
            "evidence_ids": list(report.evidence_ids),
            "tool_runs": cast("JsonValue", tools),
            "candidate_flags": [],
        }

    def _fallback_allowed(self, report: ReportRecord) -> bool:
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT cases.environment, reports.input_summary_json "
                "FROM reports JOIN cases ON cases.id = reports.case_id WHERE reports.id = ?",
                (report.id,),
            ).fetchone()
        if row is None or str(row["environment"]) != "test":
            return False
        summary = decode_json_object(str(row["input_summary_json"]))
        return summary.get("allow_deterministic_fallback") is True

    def _project_id(self, case_id: str) -> str | None:
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT project_id FROM cases WHERE id = ?", (case_id,)
            ).fetchone()
        return None if row is None else str(row["project_id"])


def _validate_markdown(value: str) -> str:
    normalized = value.strip()
    if not normalized:
        raise InvalidRequestError(
            code="report.empty_output", message="Reporter produced empty Markdown"
        )
    if len(normalized.encode("utf-8")) > _MAX_MARKDOWN_BYTES:
        raise InvalidRequestError(
            code="report.output_too_large",
            message="Reporter Markdown exceeds the safe output limit",
        )
    if "\x00" in normalized or not any(line.startswith("#") for line in normalized.splitlines()):
        raise InvalidRequestError(
            code="report.markdown_invalid",
            message="Reporter output must be valid non-empty Markdown with a heading",
        )
    return f"{normalized}\n"


def _budget(agent: ConfigurationRecord) -> int:
    value = agent.config.get("budget_tokens")
    return value if isinstance(value, int) and not isinstance(value, bool) and value > 0 else 20_000


def _timeout(agent: ConfigurationRecord) -> float:
    value = agent.config.get("timeout_seconds")
    return (
        float(value) if isinstance(value, (int, float)) and not isinstance(value, bool) else 600.0
    )


def _default_holder() -> str:
    """Identify this process as the report lease holder."""

    host = os.uname().nodename if hasattr(os, "uname") else "local"
    return f"{host}-{os.getpid()}-{uuid4().hex[:8]}"


def _expiry(now: str, ttl_seconds: float) -> str:
    """Return the ISO timestamp a lease acquired at `now` stops being live."""

    acquired = datetime.fromisoformat(now)
    if acquired.tzinfo is None:
        acquired = acquired.replace(tzinfo=UTC)
    return (acquired + timedelta(seconds=ttl_seconds)).isoformat()


def _read_report(connection: sqlite3.Connection, report_id: str) -> ReportRecord:
    row = connection.execute(
        "SELECT id, case_id, challenge_id, task_id, session_id, agent_profile_id, title, "
        "status, current_version, artifact_id, input_evidence_ids_json, failure_json, "
        "generation_mode, attempt_count, created_at, updated_at, generated_at "
        "FROM reports WHERE id = ?",
        (report_id,),
    ).fetchone()
    if row is None:
        raise ResourceNotFoundError(code="report.not_found", message="Report was not found")
    evidence_value = decode_json_object(str(row["input_evidence_ids_json"]))
    items = evidence_value.get("items")
    evidence_ids = (
        tuple(item for item in items if isinstance(item, str)) if isinstance(items, list) else ()
    )
    failure_value = row["failure_json"]
    version = row["current_version"]
    artifact_id = row["artifact_id"]
    generated_at = row["generated_at"]
    return ReportRecord(
        id=str(row["id"]),
        case_id=str(row["case_id"]),
        challenge_id=_optional(row["challenge_id"]),
        task_id=str(row["task_id"]),
        session_id=_optional(row["session_id"]),
        agent_profile_id=str(row["agent_profile_id"]),
        title=str(row["title"]),
        status=str(row["status"]),
        version=None if version is None else int(version),
        artifact_id=None if artifact_id is None else str(artifact_id),
        evidence_ids=evidence_ids,
        failure=None if failure_value is None else decode_json_object(str(failure_value)),
        generation_mode=_optional(row["generation_mode"]),
        attempt_count=int(row["attempt_count"]),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
        generated_at=None if generated_at is None else str(generated_at),
    )


def _optional(value: object) -> str | None:
    return None if value is None else str(value)

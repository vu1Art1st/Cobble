"""Durable Markdown report generation through a read-only Reporter profile."""

import sqlite3
from dataclasses import dataclass
from uuid import uuid4

from cobble.components.configuration import ConfigurationRecord, ConfigurationService
from cobble.errors import InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import utc_now_text


@dataclass(frozen=True, slots=True)
class ReportRecord:
    id: str
    case_id: str
    task_id: str
    agent_profile_id: str
    title: str
    status: str
    version: int | None
    artifact_id: str | None
    evidence_ids: tuple[str, ...]
    failure: JsonObject | None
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
    """Generate report artifacts without creating a second report authority."""

    def __init__(
        self,
        database: SqliteDatabase,
        *,
        configurations: ConfigurationService,
        artifacts: ArtifactStore,
    ) -> None:
        self._database = database
        self._configurations = configurations
        self._artifacts = artifacts

    def create(
        self,
        *,
        case_id: str,
        task_id: str,
        agent_profile_id: str,
        title: str,
        evidence_ids: tuple[str, ...],
    ) -> ReportRecord:
        self._validate_inputs(
            case_id=case_id,
            task_id=task_id,
            agent_profile_id=agent_profile_id,
            evidence_ids=evidence_ids,
        )
        report_id = f"rpt_{uuid4().hex}"
        now = utc_now_text()
        evidence_json, _ = encode_json_object({"items": list(evidence_ids)})
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO reports (
                        id, schema_version, case_id, task_id, agent_profile_id, title,
                        status, input_evidence_ids_json, created_at, updated_at
                    )
                    VALUES (?, '1.0', ?, ?, ?, ?, 'queued', ?, ?, ?)
                    """,
                    (
                        report_id,
                        case_id,
                        task_id,
                        agent_profile_id,
                        title,
                        evidence_json,
                        now,
                        now,
                    ),
                )
        except sqlite3.Error as exc:
            raise StorageError("Report could not be queued") from exc
        return self._generate(report_id)

    def retry(self, report_id: str) -> ReportRecord:
        self.get(report_id)
        return self._generate(report_id)

    def get(self, report_id: str) -> ReportRecord:
        with self._database.connect() as connection:
            return _read_report(connection, report_id)

    def list_for_case(self, *, case_id: str, limit: int = 50) -> tuple[ReportRecord, ...]:
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT id FROM reports
                WHERE case_id = ?
                ORDER BY updated_at DESC, id DESC
                LIMIT ?
                """,
                (case_id, max(1, min(limit, 200))),
            ).fetchall()
            return tuple(_read_report(connection, str(row["id"])) for row in rows)

    def revisions(self, report_id: str) -> tuple[ReportRevisionRecord, ...]:
        self.get(report_id)
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT report_id, version, artifact_id, created_at
                FROM report_revisions
                WHERE report_id = ?
                ORDER BY version DESC
                """,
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

    def _generate(self, report_id: str) -> ReportRecord:
        report = self.get(report_id)
        agent = self._validate_agent(report.agent_profile_id)
        task_goal = self._task_goal(report.case_id, report.task_id)
        markdown = _markdown(
            title=report.title,
            case_id=report.case_id,
            task_goal=task_goal,
            agent=agent,
            evidence_ids=report.evidence_ids,
        )
        if not markdown.strip():
            raise InvalidRequestError(
                code="report.empty_output",
                message="Reporter produced empty Markdown",
            )
        artifact = self._artifacts.put_bytes(
            case_id=report.case_id,
            content=markdown.encode(),
            mime_type="text/markdown",
            source_kind="report_markdown",
        )
        next_version = (report.version or 0) + 1
        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    UPDATE reports
                    SET status = 'completed', current_version = ?, artifact_id = ?,
                        failure_json = NULL, generated_at = ?, updated_at = ?
                    WHERE id = ?
                    """,
                    (next_version, artifact.id, now, now, report_id),
                )
                connection.execute(
                    """
                    INSERT INTO report_revisions (
                        id, report_id, schema_version, version, artifact_id, created_at
                    )
                    VALUES (?, ?, '1.0', ?, ?, ?)
                    """,
                    (f"rpr_{uuid4().hex}", report_id, next_version, artifact.id, now),
                )
        except sqlite3.Error as exc:
            raise StorageError("Report revision could not be stored") from exc
        return self.get(report_id)

    def _validate_inputs(
        self,
        *,
        case_id: str,
        task_id: str,
        agent_profile_id: str,
        evidence_ids: tuple[str, ...],
    ) -> None:
        self._validate_agent(agent_profile_id)
        self._task_goal(case_id, task_id)
        if len(set(evidence_ids)) != len(evidence_ids):
            raise InvalidRequestError(
                code="report.evidence_duplicate",
                message="Report evidence_ids must be unique",
            )
        if evidence_ids:
            placeholders = ", ".join("?" for _ in evidence_ids)
            with self._database.connect() as connection:
                row = connection.execute(
                    f"""
                    SELECT COUNT(*) AS count
                    FROM evidence_refs
                    WHERE case_id = ? AND id IN ({placeholders})
                    """,
                    (case_id, *evidence_ids),
                ).fetchone()
            if row is None or int(row["count"]) != len(evidence_ids):
                raise InvalidRequestError(
                    code="report.evidence_invalid",
                    message="Every Evidence ID must belong to the report case",
                )

    def _validate_agent(self, agent_profile_id: str) -> ConfigurationRecord:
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
        return agent

    def _task_goal(self, case_id: str, task_id: str) -> str:
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT case_id, goal FROM tasks WHERE id = ?",
                (task_id,),
            ).fetchone()
        if row is None or str(row["case_id"]) != case_id:
            raise ResourceNotFoundError(
                code="report.task_not_found",
                message="Report task was not found in this case",
            )
        return str(row["goal"])


def _markdown(
    *,
    title: str,
    case_id: str,
    task_goal: str,
    agent: ConfigurationRecord,
    evidence_ids: tuple[str, ...],
) -> str:
    evidence_lines = "\n".join(f"- `{evidence_id}`" for evidence_id in evidence_ids)
    if not evidence_lines:
        evidence_lines = "- No evidence IDs were supplied."
    return (
        f"# {title}\n\n"
        "## Scope\n\n"
        f"- Case: `{case_id}`\n"
        f"- Task goal: {task_goal}\n"
        f"- Reporter: {agent.name} (`{agent.id}`)\n\n"
        "## Evidence\n\n"
        f"{evidence_lines}\n\n"
        "## Assessment\n\n"
        "This report was generated from the restricted report input projection. "
        "Claims should be verified against the cited Evidence IDs before submission.\n"
    )


def _read_report(connection: sqlite3.Connection, report_id: str) -> ReportRecord:
    row = connection.execute(
        """
        SELECT id, case_id, task_id, agent_profile_id, title, status,
               current_version, artifact_id, input_evidence_ids_json, failure_json,
               created_at, updated_at, generated_at
        FROM reports
        WHERE id = ?
        """,
        (report_id,),
    ).fetchone()
    if row is None:
        raise ResourceNotFoundError(
            code="report.not_found",
            message="Report was not found",
        )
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
        task_id=str(row["task_id"]),
        agent_profile_id=str(row["agent_profile_id"]),
        title=str(row["title"]),
        status=str(row["status"]),
        version=None if version is None else int(version),
        artifact_id=None if artifact_id is None else str(artifact_id),
        evidence_ids=evidence_ids,
        failure=None if failure_value is None else decode_json_object(str(failure_value)),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
        generated_at=None if generated_at is None else str(generated_at),
    )

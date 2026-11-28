"""Persistent Project and Challenge resources with legacy Case backfill."""

import json
import sqlite3
from collections.abc import Sequence
from dataclasses import dataclass
from hashlib import sha256
from uuid import uuid4

from cobble.errors import ConflictError, InvalidRequestError, ResourceNotFoundError, StorageError
from cobble.storage.database import SqliteDatabase
from cobble.storage.json_values import JsonObject, decode_json_object, encode_json_object
from cobble.storage.values import require_text, utc_now_text

_PROJECT_STATUSES = frozenset({"active", "archived"})
_CHALLENGE_STATUSES = frozenset({"unseen", "active", "solved", "failed", "archived"})
_SOURCES = frozenset({"platform", "local", "import", "legacy_case_projection"})


@dataclass(frozen=True, slots=True)
class ProjectRecord:
    id: str
    schema_version: str
    name: str
    description: str
    status: str
    environment: str
    default_model_id: str | None
    default_agent_id: str | None
    default_case_id: str | None
    source: str
    external_id: str | None
    source_id: str
    source_hash: str
    projection_version: str
    revision: int
    created_at: str
    updated_at: str


@dataclass(frozen=True, slots=True)
class ChallengeRecord:
    id: str
    schema_version: str
    project_id: str
    environment: str
    source: str
    external_id: str | None
    title: str
    category: str
    description: str
    score: int
    status: str
    flag_format: str
    submission_policy: JsonObject
    source_id: str
    source_hash: str
    projection_version: str
    revision: int
    created_at: str
    updated_at: str


@dataclass(frozen=True, slots=True)
class ChallengeAttachmentRecord:
    id: str
    challenge_id: str
    artifact_id: str
    filename: str
    ordinal: int
    created_at: str


class ProjectChallengeRepository:
    """Own Project/Challenge persistence while Artifacts remain content-addressed."""

    def __init__(self, database: SqliteDatabase) -> None:
        self._database = database

    def create_project(
        self,
        *,
        name: str,
        description: str,
        environment: str,
        source: str = "local",
        external_id: str | None = None,
        default_model_id: str | None = None,
        default_agent_id: str | None = None,
        default_case_id: str | None = None,
    ) -> ProjectRecord:
        normalized_name = require_text(name, field="project_name", max_length=160)
        normalized_description = _bounded_text(description, "project_description", 8000)
        _validate_environment(environment)
        _validate_source(source)
        project_id = f"prj_{uuid4().hex}"
        source_id = external_id or project_id
        source_hash = _source_hash(
            {
                "name": normalized_name,
                "description": normalized_description,
                "environment": environment,
                "source": source,
                "external_id": external_id,
            }
        )
        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                connection.execute(
                    """
                    INSERT INTO projects (
                        id, schema_version, name, description, status, environment,
                        default_model_id, default_agent_id, default_case_id, source,
                        external_id, source_id, source_hash, projection_version,
                        revision, created_at, updated_at
                    )
                    VALUES (
                        ?, '1.0', ?, ?, 'active', ?, ?, ?, ?, ?, ?, ?, ?, 'workbench-v1', 1, ?, ?
                    )
                    """,
                    (
                        project_id,
                        normalized_name,
                        normalized_description,
                        environment,
                        default_model_id,
                        default_agent_id,
                        default_case_id,
                        source,
                        external_id,
                        source_id,
                        source_hash,
                        now,
                        now,
                    ),
                )
        except sqlite3.IntegrityError as exc:
            raise ConflictError(
                code="project.source_conflict",
                message="Project source identity already exists",
            ) from exc
        except sqlite3.Error as exc:
            raise StorageError("Project could not be stored") from exc
        return self.get_project(project_id)

    def get_project(self, project_id: str) -> ProjectRecord:
        with self._database.connect() as connection:
            return _read_project(connection, project_id)

    def list_projects(
        self,
        *,
        environment: str,
        limit: int,
        before_updated_at: str | None = None,
        before_id: str | None = None,
        status: str | None = None,
    ) -> tuple[ProjectRecord, ...]:
        _validate_environment(environment)
        parameters: list[object] = [environment]
        clauses = ["environment = ?"]
        if status is not None:
            _validate_project_status(status)
            clauses.append("status = ?")
            parameters.append(status)
        if before_updated_at is not None and before_id is not None:
            clauses.append("(updated_at < ? OR (updated_at = ? AND id < ?))")
            parameters.extend((before_updated_at, before_updated_at, before_id))
        parameters.append(max(1, min(limit, 200)))
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT id FROM projects
                WHERE {" AND ".join(clauses)}
                ORDER BY updated_at DESC, id DESC
                LIMIT ?
                """,
                tuple(parameters),
            ).fetchall()
            return tuple(_read_project(connection, str(row["id"])) for row in rows)

    def update_project(
        self,
        *,
        project_id: str,
        expected_revision: int,
        name: str | None,
        description: str | None,
        default_model_id: str | None,
        default_agent_id: str | None,
        default_case_id: str | None,
    ) -> ProjectRecord:
        now = utc_now_text()
        with self._database.transaction() as connection:
            current = _read_project(connection, project_id)
            _require_revision(current.revision, expected_revision)
            next_name = (
                current.name
                if name is None
                else require_text(name, field="project_name", max_length=160)
            )
            next_description = (
                current.description
                if description is None
                else _bounded_text(description, "project_description", 8000)
            )
            connection.execute(
                """
                UPDATE projects
                SET name = ?, description = ?, default_model_id = ?,
                    default_agent_id = ?, default_case_id = ?, revision = ?,
                    updated_at = ?
                WHERE id = ?
                """,
                (
                    next_name,
                    next_description,
                    current.default_model_id if default_model_id is None else default_model_id,
                    current.default_agent_id if default_agent_id is None else default_agent_id,
                    current.default_case_id if default_case_id is None else default_case_id,
                    current.revision + 1,
                    now,
                    project_id,
                ),
            )
        return self.get_project(project_id)

    def archive_project(self, *, project_id: str, expected_revision: int) -> ProjectRecord:
        now = utc_now_text()
        with self._database.transaction() as connection:
            current = _read_project(connection, project_id)
            _require_revision(current.revision, expected_revision)
            connection.execute(
                "UPDATE projects SET status = 'archived', revision = revision + 1, updated_at = ? "
                "WHERE id = ?",
                (now, project_id),
            )
        return self.get_project(project_id)

    def create_challenge(
        self,
        *,
        project_id: str,
        source: str,
        external_id: str | None,
        title: str,
        category: str,
        description: str,
        score: int,
        status: str,
        flag_format: str,
        submission_policy: JsonObject,
    ) -> ChallengeRecord:
        _validate_source(source)
        _validate_challenge_status(status)
        normalized_title = require_text(title, field="challenge_title", max_length=200)
        normalized_category = _bounded_text(category, "challenge_category", 128)
        normalized_description = _bounded_text(description, "challenge_description", 64_000)
        normalized_flag_format = _bounded_text(flag_format, "challenge_flag_format", 1000)
        if score < 0:
            raise InvalidRequestError(
                code="challenge.score_invalid",
                message="Challenge score must be non-negative",
            )
        submission_json, _ = encode_json_object(dict(submission_policy))
        challenge_id = f"chal_{uuid4().hex}"
        source_id = external_id or challenge_id
        source_hash = _source_hash(
            {
                "project_id": project_id,
                "source": source,
                "external_id": external_id,
                "title": normalized_title,
                "category": normalized_category,
                "description": normalized_description,
                "score": score,
                "status": status,
                "flag_format": normalized_flag_format,
                "submission_policy": submission_policy,
            }
        )
        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                project = _read_project(connection, project_id)
                if project.status == "archived":
                    raise InvalidRequestError(
                        code="challenge.project_archived",
                        message="Challenge cannot be created in an archived project",
                    )
                connection.execute(
                    """
                    INSERT INTO challenges (
                        id, schema_version, project_id, environment, source, external_id,
                        title, category, description, score, status, flag_format,
                        submission_policy_json, source_id, source_hash, projection_version,
                        revision, created_at, updated_at
                    )
                    VALUES (
                        ?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'workbench-v1', 1, ?, ?
                    )
                    """,
                    (
                        challenge_id,
                        project_id,
                        project.environment,
                        source,
                        external_id,
                        normalized_title,
                        normalized_category,
                        normalized_description,
                        score,
                        status,
                        normalized_flag_format,
                        submission_json,
                        source_id,
                        source_hash,
                        now,
                        now,
                    ),
                )
        except sqlite3.IntegrityError as exc:
            raise ConflictError(
                code="challenge.source_conflict",
                message="Challenge source identity already exists",
            ) from exc
        except sqlite3.Error as exc:
            raise StorageError("Challenge could not be stored") from exc
        return self.get_challenge(challenge_id)

    def get_challenge(self, challenge_id: str) -> ChallengeRecord:
        with self._database.connect() as connection:
            return _read_challenge(connection, challenge_id)

    def find_challenge_by_source(
        self,
        *,
        project_id: str,
        source: str,
        source_id: str,
    ) -> ChallengeRecord | None:
        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT id FROM challenges WHERE project_id = ? AND source = ? AND source_id = ?",
                (project_id, source, source_id),
            ).fetchone()
            return None if row is None else _read_challenge(connection, str(row["id"]))

    def list_challenges(
        self,
        *,
        environment: str,
        limit: int,
        before_updated_at: str | None = None,
        before_id: str | None = None,
        project_id: str | None = None,
        statuses: tuple[str, ...] = (),
        sources: tuple[str, ...] = (),
    ) -> tuple[ChallengeRecord, ...]:
        _validate_environment(environment)
        clauses = ["environment = ?"]
        parameters: list[object] = [environment]
        if project_id is not None:
            clauses.append("project_id = ?")
            parameters.append(project_id)
        if statuses:
            for status in statuses:
                _validate_challenge_status(status)
            clauses.append(f"status IN ({', '.join('?' for _ in statuses)})")
            parameters.extend(statuses)
        if sources:
            for source in sources:
                _validate_source(source)
            clauses.append(f"source IN ({', '.join('?' for _ in sources)})")
            parameters.extend(sources)
        if before_updated_at is not None and before_id is not None:
            clauses.append("(updated_at < ? OR (updated_at = ? AND id < ?))")
            parameters.extend((before_updated_at, before_updated_at, before_id))
        parameters.append(max(1, min(limit, 200)))
        with self._database.connect() as connection:
            rows = connection.execute(
                f"""
                SELECT id FROM challenges
                WHERE {" AND ".join(clauses)}
                ORDER BY updated_at DESC, id DESC
                LIMIT ?
                """,
                tuple(parameters),
            ).fetchall()
            return tuple(_read_challenge(connection, str(row["id"])) for row in rows)

    def update_challenge(
        self,
        *,
        challenge_id: str,
        expected_revision: int,
        title: str | None,
        category: str | None,
        description: str | None,
        score: int | None,
        status: str | None,
        flag_format: str | None,
        submission_policy: JsonObject | None,
    ) -> ChallengeRecord:
        now = utc_now_text()
        with self._database.transaction() as connection:
            current = _read_challenge(connection, challenge_id)
            _require_revision(current.revision, expected_revision)
            next_status = current.status if status is None else status
            _validate_challenge_status(next_status)
            if score is not None and score < 0:
                raise InvalidRequestError(
                    code="challenge.score_invalid",
                    message="Challenge score must be non-negative",
                )
            submission_json = (
                encode_json_object(dict(current.submission_policy))[0]
                if submission_policy is None
                else encode_json_object(dict(submission_policy))[0]
            )
            connection.execute(
                """
                UPDATE challenges
                SET title = ?, category = ?, description = ?, score = ?, status = ?,
                    flag_format = ?, submission_policy_json = ?, revision = revision + 1,
                    updated_at = ?
                WHERE id = ?
                """,
                (
                    current.title
                    if title is None
                    else require_text(title, field="challenge_title", max_length=200),
                    current.category
                    if category is None
                    else _bounded_text(category, "challenge_category", 128),
                    current.description
                    if description is None
                    else _bounded_text(description, "challenge_description", 64_000),
                    current.score if score is None else score,
                    next_status,
                    current.flag_format
                    if flag_format is None
                    else _bounded_text(flag_format, "challenge_flag_format", 1000),
                    submission_json,
                    now,
                    challenge_id,
                ),
            )
        return self.get_challenge(challenge_id)

    def archive_challenge(
        self,
        *,
        challenge_id: str,
        expected_revision: int,
    ) -> ChallengeRecord:
        return self.update_challenge(
            challenge_id=challenge_id,
            expected_revision=expected_revision,
            title=None,
            category=None,
            description=None,
            score=None,
            status="archived",
            flag_format=None,
            submission_policy=None,
        )

    def attach_artifact(
        self,
        *,
        challenge_id: str,
        case_id: str,
        artifact_id: str,
        filename: str,
        ordinal: int,
    ) -> ChallengeAttachmentRecord:
        normalized_filename = require_text(filename, field="attachment_filename", max_length=512)
        now = utc_now_text()
        try:
            with self._database.transaction() as connection:
                challenge = _read_challenge(connection, challenge_id)
                row = connection.execute(
                    """
                    SELECT artifacts.case_id, cases.project_id, cases.challenge_id,
                           cases.environment
                    FROM artifacts JOIN cases ON cases.id = artifacts.case_id
                    WHERE artifacts.id = ? AND artifacts.case_id = ?
                    """,
                    (artifact_id, case_id),
                ).fetchone()
                if row is None:
                    raise ResourceNotFoundError(
                        code="challenge.attachment_not_found",
                        message="Attachment Artifact was not found in the requested case",
                    )
                if (
                    str(row["project_id"]) != challenge.project_id
                    or str(row["challenge_id"]) != challenge.id
                    or str(row["environment"]) != challenge.environment
                ):
                    raise InvalidRequestError(
                        code="challenge.attachment_scope_mismatch",
                        message="Attachment case does not match the Challenge scope",
                    )
                attachment_id = f"catt_{uuid4().hex}"
                connection.execute(
                    """
                    INSERT INTO challenge_attachments (
                        id, schema_version, challenge_id, artifact_id, filename, ordinal, created_at
                    )
                    VALUES (?, '1.0', ?, ?, ?, ?, ?)
                    """,
                    (attachment_id, challenge_id, artifact_id, normalized_filename, ordinal, now),
                )
        except sqlite3.IntegrityError as exc:
            raise ConflictError(
                code="challenge.attachment_conflict",
                message="Attachment is already linked or ordinal is in use",
            ) from exc
        except sqlite3.Error as exc:
            raise StorageError("Challenge attachment could not be stored") from exc
        return ChallengeAttachmentRecord(
            id=attachment_id,
            challenge_id=challenge_id,
            artifact_id=artifact_id,
            filename=normalized_filename,
            ordinal=ordinal,
            created_at=now,
        )

    def list_attachments(self, challenge_id: str) -> tuple[ChallengeAttachmentRecord, ...]:
        self.get_challenge(challenge_id)
        with self._database.connect() as connection:
            rows = connection.execute(
                """
                SELECT id, challenge_id, artifact_id, filename, ordinal, created_at
                FROM challenge_attachments
                WHERE challenge_id = ?
                ORDER BY ordinal, id
                """,
                (challenge_id,),
            ).fetchall()
        return tuple(
            ChallengeAttachmentRecord(
                id=str(row["id"]),
                challenge_id=str(row["challenge_id"]),
                artifact_id=str(row["artifact_id"]),
                filename=str(row["filename"]),
                ordinal=int(row["ordinal"]),
                created_at=str(row["created_at"]),
            )
            for row in rows
        )

    # --- Projection writes -------------------------------------------------
    # Cobble core decides ids, hashes and revisions. These methods only copy the
    # authoritative record into the local projection, and replace_projection
    # rebuilds that projection from a core export.

    def upsert_project(self, record: ProjectRecord) -> ProjectRecord:
        """Copy one authoritative core Project into the local projection."""

        try:
            with self._database.transaction() as connection:
                _write_project(connection, record)
        except sqlite3.IntegrityError as exc:
            raise ConflictError(
                code="project.source_conflict",
                message="Project source identity already exists",
            ) from exc
        except sqlite3.Error as exc:
            raise StorageError("Project projection could not be stored") from exc
        return self.get_project(record.id)

    def upsert_challenge(self, record: ChallengeRecord) -> ChallengeRecord:
        """Copy one authoritative core Challenge into the local projection."""

        try:
            with self._database.transaction() as connection:
                _write_challenge(connection, record)
        except sqlite3.IntegrityError as exc:
            raise ConflictError(
                code="challenge.source_conflict",
                message="Challenge source identity already exists",
            ) from exc
        except sqlite3.Error as exc:
            raise StorageError("Challenge projection could not be stored") from exc
        return self.get_challenge(record.id)

    def replace_projection(
        self,
        environment: str,
        *,
        projects: Sequence[ProjectRecord],
        challenges: Sequence[ChallengeRecord],
    ) -> dict[str, int]:
        """Rebuild the projection for one environment from core's export.

        Challenge attachment rows are artifact links owned by the control plane,
        so they are carried across the rebuild for every surviving challenge.
        """

        _validate_environment(environment)
        try:
            with self._database.transaction() as connection:
                preserved = connection.execute(
                    """
                    SELECT a.id, a.challenge_id, a.artifact_id, a.filename, a.ordinal,
                           a.created_at
                    FROM challenge_attachments AS a
                    JOIN challenges AS c ON c.id = a.challenge_id
                    WHERE c.environment = ?
                    """,
                    (environment,),
                ).fetchall()
                connection.execute("DELETE FROM challenges WHERE environment = ?", (environment,))
                connection.execute("DELETE FROM projects WHERE environment = ?", (environment,))
                for project in projects:
                    _write_project(connection, project)
                for challenge in challenges:
                    _write_challenge(connection, challenge)
                surviving = {challenge.id for challenge in challenges}
                for row in preserved:
                    if str(row["challenge_id"]) not in surviving:
                        continue
                    connection.execute(
                        """
                        INSERT INTO challenge_attachments (
                            id, schema_version, challenge_id, artifact_id, filename,
                            ordinal, created_at
                        )
                        VALUES (?, '1.0', ?, ?, ?, ?, ?)
                        """,
                        (
                            str(row["id"]),
                            str(row["challenge_id"]),
                            str(row["artifact_id"]),
                            str(row["filename"]),
                            int(row["ordinal"]),
                            str(row["created_at"]),
                        ),
                    )
        except sqlite3.IntegrityError as exc:
            raise ConflictError(
                code="projection.conflict",
                message="The core export conflicts with the stored projection",
            ) from exc
        except sqlite3.Error as exc:
            raise StorageError("Projection could not be rebuilt") from exc
        return {"projects": len(projects), "challenges": len(challenges)}

    def artifact_case_id(self, artifact_id: str) -> str:
        """Resolve an Artifact's owning case for authorization checks."""

        with self._database.connect() as connection:
            row = connection.execute(
                "SELECT case_id FROM artifacts WHERE id = ?",
                (artifact_id,),
            ).fetchone()
        if row is None:
            raise ResourceNotFoundError(
                code="challenge.attachment_missing",
                message="Challenge attachment Artifact is missing",
            )
        return str(row["case_id"])


def _write_project(connection: sqlite3.Connection, record: ProjectRecord) -> None:
    connection.execute(
        """
        INSERT INTO projects (
            id, schema_version, name, description, status, environment,
            default_model_id, default_agent_id, default_case_id, source,
            external_id, source_id, source_hash, projection_version,
            revision, created_at, updated_at
        )
        VALUES (?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT (id) DO UPDATE SET
            name = excluded.name,
            description = excluded.description,
            status = excluded.status,
            default_model_id = excluded.default_model_id,
            default_agent_id = excluded.default_agent_id,
            default_case_id = excluded.default_case_id,
            source = excluded.source,
            external_id = excluded.external_id,
            source_id = excluded.source_id,
            source_hash = excluded.source_hash,
            projection_version = excluded.projection_version,
            revision = excluded.revision,
            updated_at = excluded.updated_at
        """,
        (
            record.id,
            record.name,
            record.description,
            record.status,
            record.environment,
            record.default_model_id,
            record.default_agent_id,
            record.default_case_id,
            record.source,
            record.external_id,
            record.source_id,
            record.source_hash,
            record.projection_version,
            record.revision,
            record.created_at,
            record.updated_at,
        ),
    )


def _write_challenge(connection: sqlite3.Connection, record: ChallengeRecord) -> None:
    connection.execute(
        """
        INSERT INTO challenges (
            id, schema_version, project_id, environment, source, external_id,
            title, category, description, score, status, flag_format,
            submission_policy_json, source_id, source_hash, projection_version,
            revision, created_at, updated_at
        )
        VALUES (?, '1.0', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT (id) DO UPDATE SET
            project_id = excluded.project_id,
            environment = excluded.environment,
            source = excluded.source,
            external_id = excluded.external_id,
            title = excluded.title,
            category = excluded.category,
            description = excluded.description,
            score = excluded.score,
            status = excluded.status,
            flag_format = excluded.flag_format,
            submission_policy_json = excluded.submission_policy_json,
            source_id = excluded.source_id,
            source_hash = excluded.source_hash,
            projection_version = excluded.projection_version,
            revision = excluded.revision,
            updated_at = excluded.updated_at
        """,
        (
            record.id,
            record.project_id,
            record.environment,
            record.source,
            record.external_id,
            record.title,
            record.category,
            record.description,
            record.score,
            record.status,
            record.flag_format,
            encode_json_object(record.submission_policy)[0],
            record.source_id,
            record.source_hash,
            record.projection_version,
            record.revision,
            record.created_at,
            record.updated_at,
        ),
    )


def _read_project(connection: sqlite3.Connection, project_id: str) -> ProjectRecord:
    row = connection.execute(
        """
        SELECT id, schema_version, name, description, status, environment,
               default_model_id, default_agent_id, default_case_id, source,
               external_id, source_id, source_hash, projection_version, revision,
               created_at, updated_at
        FROM projects WHERE id = ?
        """,
        (project_id,),
    ).fetchone()
    if row is None:
        raise ResourceNotFoundError(
            code="project.not_found",
            message="Project was not found",
        )
    return ProjectRecord(
        id=str(row["id"]),
        schema_version=str(row["schema_version"]),
        name=str(row["name"]),
        description=str(row["description"]),
        status=str(row["status"]),
        environment=str(row["environment"]),
        default_model_id=_optional(row["default_model_id"]),
        default_agent_id=_optional(row["default_agent_id"]),
        default_case_id=_optional(row["default_case_id"]),
        source=str(row["source"]),
        external_id=_optional(row["external_id"]),
        source_id=str(row["source_id"]),
        source_hash=str(row["source_hash"]),
        projection_version=str(row["projection_version"]),
        revision=int(row["revision"]),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
    )


def _read_challenge(connection: sqlite3.Connection, challenge_id: str) -> ChallengeRecord:
    row = connection.execute(
        """
        SELECT id, schema_version, project_id, environment, source, external_id,
               title, category, description, score, status, flag_format,
               submission_policy_json, source_id, source_hash, projection_version,
               revision, created_at, updated_at
        FROM challenges WHERE id = ?
        """,
        (challenge_id,),
    ).fetchone()
    if row is None:
        raise ResourceNotFoundError(
            code="challenge.not_found",
            message="Challenge was not found",
        )
    return ChallengeRecord(
        id=str(row["id"]),
        schema_version=str(row["schema_version"]),
        project_id=str(row["project_id"]),
        environment=str(row["environment"]),
        source=str(row["source"]),
        external_id=_optional(row["external_id"]),
        title=str(row["title"]),
        category=str(row["category"]),
        description=str(row["description"]),
        score=int(row["score"]),
        status=str(row["status"]),
        flag_format=str(row["flag_format"]),
        submission_policy=decode_json_object(str(row["submission_policy_json"])),
        source_id=str(row["source_id"]),
        source_hash=str(row["source_hash"]),
        projection_version=str(row["projection_version"]),
        revision=int(row["revision"]),
        created_at=str(row["created_at"]),
        updated_at=str(row["updated_at"]),
    )


def _source_hash(payload: JsonObject) -> str:
    canonical = json.dumps(payload, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
    return sha256(canonical.encode("utf-8")).hexdigest()


def _require_revision(current: int, expected: int) -> None:
    if current != expected:
        raise ConflictError(
            code="resource.revision_conflict",
            message="Resource revision does not match If-Match",
        )


def _validate_environment(environment: str) -> None:
    if environment not in {"production", "test"}:
        raise InvalidRequestError(
            code="workbench.environment_invalid",
            message="Environment must be production or test",
        )


def _validate_source(source: str) -> None:
    if source not in _SOURCES:
        raise InvalidRequestError(
            code="challenge.source_invalid",
            message="Challenge source is invalid",
        )


def _validate_project_status(status: str) -> None:
    if status not in _PROJECT_STATUSES:
        raise InvalidRequestError(
            code="project.status_invalid",
            message="Project status is invalid",
        )


def _validate_challenge_status(status: str) -> None:
    if status not in _CHALLENGE_STATUSES:
        raise InvalidRequestError(
            code="challenge.status_invalid",
            message="Challenge status is invalid",
        )


def _bounded_text(value: str, field: str, max_length: int) -> str:
    if len(value) > max_length:
        raise InvalidRequestError(
            code="request.field_too_long",
            message=f"{field} exceeds {max_length} characters",
        )
    return value


def _optional(value: object) -> str | None:
    return None if value is None else str(value)

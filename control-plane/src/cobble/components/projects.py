"""Project and Challenge domain service used by the Workbench BFF."""

import base64
import binascii
import json
import re
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from hashlib import sha256
from pathlib import PurePosixPath
from typing import cast

from pydantic import JsonValue

from cobble.components.case_catalog import CaseCatalog
from cobble.components.workbench_events import WorkbenchEventLog
from cobble.core.client import CoreProjectChallengeClient, Environment
from cobble.errors import ConflictError, InvalidRequestError, ResourceLimitError, StorageError
from cobble.storage.artifacts import ArtifactRecord, ArtifactStore
from cobble.storage.json_values import JsonObject, decode_json_object
from cobble.storage.projects import (
    ChallengeAttachmentRecord,
    ChallengeRecord,
    ProjectChallengeRepository,
    ProjectRecord,
)

_FILENAME_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._ -]{0,511}$")


@dataclass(frozen=True, slots=True)
class BundleFile:
    filename: str
    mime_type: str
    content_base64: str


@dataclass(frozen=True, slots=True)
class ChallengeImportResult:
    challenge: ChallengeRecord
    case_id: str
    attachment_ids: tuple[str, ...]


@dataclass(frozen=True, slots=True)
class ProjectListResult:
    items: tuple[ProjectRecord, ...]
    next_cursor: str | None


class ProjectChallengeService:
    """Encapsulate scope, source identity, import, and event publication."""

    def __init__(
        self,
        *,
        repository: ProjectChallengeRepository,
        cases: CaseCatalog,
        artifacts: ArtifactStore,
        events: WorkbenchEventLog,
        core: CoreProjectChallengeClient,
        max_import_bytes: int,
    ) -> None:
        self._repository = repository
        self._cases = cases
        self._artifacts = artifacts
        self._events = events
        self._core = core
        self._max_import_bytes = max_import_bytes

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
    ) -> ProjectRecord:
        """Create a Project in Cobble core and copy the result into the projection."""

        result = self._apply_write(
            environment,
            {
                "op": "project.create",
                "project": {
                    "name": name,
                    "description": description,
                    "environment": environment,
                    "source": source,
                    "external_id": external_id or "",
                    "default_model_id": default_model_id or "",
                    "default_agent_id": default_agent_id or "",
                },
            },
            subject="project",
        )
        record = self._repository.upsert_project(
            _project_from_core(_core_record(result, "project"))
        )
        self._events.publish(
            event_type="project.created",
            subject_type="project",
            subject_id=record.id,
            scope_kind="project",
            project_id=record.id,
            data={
                "project_id": record.id,
                "environment": record.environment,
                "status": record.status,
                "revision": record.revision,
            },
        )
        return record

    def get_project(self, project_id: str) -> ProjectRecord:
        """Read one Project by stable ID."""

        return self._repository.get_project(project_id)

    def list_projects(
        self,
        *,
        environment: str,
        status: str | None,
        limit: int,
        cursor: str | None,
    ) -> tuple[tuple[ProjectRecord, ...], str | None]:
        """List Projects with an opaque stable cursor."""

        before_updated_at, before_id = _cursor(cursor)
        records = self._repository.list_projects(
            environment=environment,
            status=status,
            limit=limit + 1,
            before_updated_at=before_updated_at,
            before_id=before_id,
        )
        page = records[:limit]
        return page, _next_cursor(page, len(records) > limit)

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
        current = self._repository.get_project(project_id)
        patch: dict[str, object] = {}
        if name is not None:
            patch["name"] = name
        if description is not None:
            patch["description"] = description
        if default_model_id is not None:
            patch["default_model_id"] = default_model_id
        if default_agent_id is not None:
            patch["default_agent_id"] = default_agent_id
        if default_case_id is not None:
            patch["default_case_id"] = default_case_id
        result = self._apply_write(
            current.environment,
            {
                "op": "project.update",
                "id": project_id,
                "expected_revision": expected_revision,
                "project_patch": patch,
            },
            subject="project",
        )
        record = self._repository.upsert_project(
            _project_from_core(_core_record(result, "project"))
        )
        self._events.publish(
            event_type="project.updated",
            subject_type="project",
            subject_id=record.id,
            scope_kind="project",
            project_id=record.id,
            data={"project_id": record.id, "revision": record.revision},
        )
        return record

    def archive_project(self, *, project_id: str, expected_revision: int) -> ProjectRecord:
        current = self._repository.get_project(project_id)
        result = self._apply_write(
            current.environment,
            {"op": "project.archive", "id": project_id, "expected_revision": expected_revision},
            subject="project",
        )
        record = self._repository.upsert_project(
            _project_from_core(_core_record(result, "project"))
        )
        self._events.publish(
            event_type="project.archived",
            subject_type="project",
            subject_id=record.id,
            scope_kind="project",
            project_id=record.id,
            data={"project_id": record.id, "revision": record.revision},
        )
        return record

    def rebuild_projection(self, environment: str) -> dict[str, int]:
        """Rebuild the local read projection from Cobble core's export."""

        export = self._core.export(self._environment(environment))
        projects = tuple(_project_from_core(item) for item in _core_list(export, "projects"))
        challenges = tuple(_challenge_from_core(item) for item in _core_list(export, "challenges"))
        return self._repository.replace_projection(
            environment,
            projects=projects,
            challenges=challenges,
        )

    @staticmethod
    def _conflict(error: ConflictError, *, subject: str) -> ConflictError:
        """Keep the Phase 2 wire codes while core decides the conflict.

        Core reports namespaced codes; the published contract promises
        `resource.revision_conflict` and `<subject>.source_conflict`, so the
        translation happens here instead of on the wire.
        """

        code = {
            "workbench.core.revision_conflict": "resource.revision_conflict",
            "workbench.core.source_hash_conflict": f"{subject}.source_conflict",
            "workbench.core.identity_conflict": f"{subject}.source_conflict",
        }.get(error.code, error.code)
        return ConflictError(code=code, message=error.message, hint=error.hint)

    @staticmethod
    def _environment(value: str) -> Environment:
        if value not in ("production", "test"):
            raise InvalidRequestError(
                code="environment.unsupported",
                message="Unsupported environment",
            )
        return cast("Environment", value)

    def _apply_write(
        self, environment: str, operation: dict[str, object], *, subject: str
    ) -> Mapping[str, object]:
        """Run one core write, translating core conflicts into contract codes."""

        try:
            return self._apply(environment, operation)
        except ConflictError as error:
            raise self._conflict(error, subject=subject) from error

    def _apply(self, environment: str, operation: dict[str, object]) -> Mapping[str, object]:
        """Run one core write operation and return its authoritative result."""

        response = self._core.apply(self._environment(environment), [operation])
        results = response.get("results")
        if not isinstance(results, list) or not results:
            raise StorageError("Cobble core returned no operation result")
        return _core_mapping(results[0], what="operation result")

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
        project = self._repository.get_project(project_id)
        result = self._apply_write(
            project.environment,
            {
                "op": "challenge.create",
                "challenge": {
                    "project_id": project_id,
                    "environment": project.environment,
                    "source": source,
                    "external_id": external_id or "",
                    "title": title,
                    "category": category,
                    "description": description,
                    "score": score,
                    "status": status,
                    "flag_format": flag_format,
                    "submission_policy_json": json.dumps(submission_policy, sort_keys=True),
                },
            },
            subject="challenge",
        )
        record = self._repository.upsert_challenge(
            _challenge_from_core(_core_record(result, "challenge"))
        )
        self._events.publish(
            event_type="challenge.created",
            subject_type="challenge",
            subject_id=record.id,
            scope_kind="project",
            project_id=record.project_id,
            challenge_id=record.id,
            data={
                "challenge_id": record.id,
                "project_id": record.project_id,
                "revision": record.revision,
                "status": record.status,
            },
        )
        return record

    def get_challenge(self, challenge_id: str) -> ChallengeRecord:
        """Read one Challenge by stable ID."""

        return self._repository.get_challenge(challenge_id)

    def list_challenges(
        self,
        *,
        environment: str,
        project_id: str | None,
        limit: int,
        cursor: str | None,
    ) -> tuple[tuple[ChallengeRecord, ...], str | None]:
        """List Challenges without projecting Cases as the truth source."""

        before_updated_at, before_id = _cursor(cursor)
        records = self._repository.list_challenges(
            environment=environment,
            project_id=project_id,
            limit=limit + 1,
            before_updated_at=before_updated_at,
            before_id=before_id,
        )
        page = records[:limit]
        return page, _next_cursor(page, len(records) > limit)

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
        current = self._repository.get_challenge(challenge_id)
        patch: dict[str, object] = {}
        if title is not None:
            patch["title"] = title
        if category is not None:
            patch["category"] = category
        if description is not None:
            patch["description"] = description
        if score is not None:
            patch["score"] = score
        if status is not None:
            patch["status"] = status
        if flag_format is not None:
            patch["flag_format"] = flag_format
        if submission_policy is not None:
            patch["submission_policy_json"] = json.dumps(submission_policy, sort_keys=True)
        result = self._apply_write(
            current.environment,
            {
                "op": "challenge.update",
                "id": challenge_id,
                "expected_revision": expected_revision,
                "challenge_patch": patch,
            },
            subject="challenge",
        )
        record = self._repository.upsert_challenge(
            _challenge_from_core(_core_record(result, "challenge"))
        )
        self._events.publish(
            event_type="challenge.updated",
            subject_type="challenge",
            subject_id=record.id,
            scope_kind="project",
            project_id=record.project_id,
            challenge_id=record.id,
            data={
                "challenge_id": record.id,
                "project_id": record.project_id,
                "revision": record.revision,
                "status": record.status,
            },
        )
        return record

    def archive_challenge(
        self,
        *,
        challenge_id: str,
        expected_revision: int,
    ) -> ChallengeRecord:
        current = self._repository.get_challenge(challenge_id)
        result = self._apply_write(
            current.environment,
            {
                "op": "challenge.archive",
                "id": challenge_id,
                "expected_revision": expected_revision,
            },
            subject="challenge",
        )
        record = self._repository.upsert_challenge(
            _challenge_from_core(_core_record(result, "challenge"))
        )
        self._events.publish(
            event_type="challenge.archived",
            subject_type="challenge",
            subject_id=record.id,
            scope_kind="project",
            project_id=record.project_id,
            challenge_id=record.id,
            data={"challenge_id": record.id, "revision": record.revision},
        )
        return record

    def import_bundle(
        self,
        *,
        project_id: str,
        case_name: str,
        source_id: str | None,
        title: str,
        category: str,
        description: str,
        score: int,
        flag_format: str,
        submission_policy: JsonObject,
        files: tuple[BundleFile, ...],
    ) -> ChallengeImportResult:
        normalized_files = _decode_files(files, max_total_bytes=self._max_import_bytes)
        project = self._repository.get_project(project_id)
        bundle_identity = source_id or _bundle_identity(
            title,
            description,
            tuple(file.filename for file in normalized_files),
        )
        existing = self._repository.find_challenge_by_source(
            project_id=project_id,
            source="import",
            source_id=bundle_identity,
        )
        if existing is None:
            challenge = self.create_challenge(
                project_id=project_id,
                source="import",
                external_id=bundle_identity,
                title=title,
                category=category,
                description=description,
                score=score,
                status="unseen",
                flag_format=flag_format,
                submission_policy=submission_policy,
            )
        else:
            challenge = existing
        case = self._cases.create(
            name=case_name,
            scope=f"Imported Challenge {challenge.title}",
            environment=project.environment,
            project_id=project.id,
            challenge_id=challenge.id,
        )
        attachment_ids: list[str] = []
        for ordinal, file in enumerate(normalized_files):
            artifact = self._artifacts.put_bytes(
                case_id=case.id,
                content=file.content,
                mime_type=file.mime_type,
                source_kind="challenge.attachment",
            )
            self._repository.attach_artifact(
                challenge_id=challenge.id,
                case_id=case.id,
                artifact_id=artifact.id,
                filename=file.filename,
                ordinal=ordinal,
            )
            attachment_ids.append(artifact.id)
        self._events.publish(
            event_type="challenge.imported",
            subject_type="challenge",
            subject_id=challenge.id,
            scope_kind="case",
            project_id=project.id,
            challenge_id=challenge.id,
            case_id=case.id,
            data={
                "challenge_id": challenge.id,
                "case_id": case.id,
                "attachment_ids": cast("JsonValue", attachment_ids),
            },
        )
        self._events.publish(
            event_type="case.created",
            subject_type="case",
            subject_id=case.id,
            scope_kind="case",
            project_id=project.id,
            challenge_id=challenge.id,
            case_id=case.id,
            data={"case_id": case.id, "challenge_id": challenge.id},
        )
        return ChallengeImportResult(
            challenge=challenge,
            case_id=case.id,
            attachment_ids=tuple(attachment_ids),
        )

    def attachments(
        self,
        challenge_id: str,
    ) -> tuple[tuple[ChallengeAttachmentRecord, ArtifactRecord], ...]:
        records: list[tuple[ChallengeAttachmentRecord, ArtifactRecord]] = []
        for attachment in self._repository.list_attachments(challenge_id):
            case_id = self._repository.artifact_case_id(attachment.artifact_id)
            artifact = self._artifacts.get(case_id, attachment.artifact_id)
            records.append((attachment, artifact))
        return tuple(records)


@dataclass(frozen=True, slots=True)
class _DecodedFile:
    filename: str
    mime_type: str
    content: bytes


def _decode_files(
    files: tuple[BundleFile, ...], *, max_total_bytes: int
) -> tuple[_DecodedFile, ...]:
    names: set[str] = set()
    decoded: list[_DecodedFile] = []
    total = 0
    for file in files:
        filename = _safe_filename(file.filename)
        if filename in names:
            raise InvalidRequestError(
                code="challenge.attachment_duplicate",
                message="Bundle attachment filenames must be unique",
            )
        names.add(filename)
        try:
            content = base64.b64decode(file.content_base64, validate=True)
        except (ValueError, binascii.Error) as exc:
            raise InvalidRequestError(
                code="challenge.attachment_base64_invalid",
                message="Bundle attachment content is not valid base64",
            ) from exc
        total += len(content)
        if total > max_total_bytes:
            raise ResourceLimitError(
                code="challenge.import_limit_exceeded",
                message="Challenge bundle exceeds the configured import limit",
            )
        decoded.append(
            _DecodedFile(
                filename=filename,
                mime_type=file.mime_type,
                content=content,
            )
        )
    return tuple(decoded)


def _safe_filename(value: str) -> str:
    path = PurePosixPath(value)
    if (
        not _FILENAME_RE.fullmatch(value)
        or path.name != value
        or value in {".", ".."}
        or "\\" in value
    ):
        raise InvalidRequestError(
            code="challenge.attachment_filename_invalid",
            message="Attachment filename must be a plain safe basename",
        )
    return value


def _bundle_identity(title: str, description: str, filenames: tuple[str, ...]) -> str:
    value = "\x00".join((title, description, *filenames))
    return f"bundle_{sha256(value.encode('utf-8')).hexdigest()}"


def _cursor(value: str | None) -> tuple[str | None, str | None]:
    if value is None:
        return None, None
    try:
        padded = value + "=" * (-len(value) % 4)
        payload = json.loads(base64.urlsafe_b64decode(padded.encode("ascii")).decode("utf-8"))
    except (ValueError, UnicodeError, binascii.Error, json.JSONDecodeError) as exc:
        raise InvalidRequestError(
            code="workbench.cursor_invalid",
            message="Workbench cursor is invalid",
        ) from exc
    if (
        not isinstance(payload, list)
        or len(payload) != 2
        or not all(isinstance(item, str) and item for item in payload)
    ):
        raise InvalidRequestError(
            code="workbench.cursor_invalid",
            message="Workbench cursor is invalid",
        )
    return payload[0], payload[1]


def _next_cursor(
    records: Sequence[ProjectRecord | ChallengeRecord],
    has_more: bool,
) -> str | None:
    if not has_more or not records:
        return None
    last = records[-1]
    payload = json.dumps([last.updated_at, last.id], separators=(",", ":")).encode()
    return base64.urlsafe_b64encode(payload).decode("ascii").rstrip("=")


def _core_mapping(payload: object, *, what: str) -> Mapping[str, object]:
    if not isinstance(payload, Mapping):
        raise StorageError(f"Cobble core returned a malformed {what}")
    return payload


def _core_record(result: Mapping[str, object], key: str) -> Mapping[str, object]:
    return _core_mapping(result.get(key), what=f"{key} record")


def _core_list(payload: Mapping[str, object], key: str) -> tuple[Mapping[str, object], ...]:
    value = payload.get(key)
    if not isinstance(value, list):
        raise StorageError(f"Cobble core returned a malformed {key} list")
    return tuple(_core_mapping(item, what=f"{key} entry") for item in value)


def _core_text(payload: Mapping[str, object], key: str) -> str:
    value = payload.get(key)
    if not isinstance(value, str):
        raise StorageError(f"Cobble core omitted {key!r}")
    return value


def _core_optional_text(payload: Mapping[str, object], key: str) -> str | None:
    value = payload.get(key)
    if value is None:
        return None
    if not isinstance(value, str):
        raise StorageError(f"Cobble core returned a non-text {key!r}")
    return value or None


def _core_int(payload: Mapping[str, object], key: str) -> int:
    value = payload.get(key)
    if isinstance(value, bool) or not isinstance(value, int):
        raise StorageError(f"Cobble core omitted {key!r}")
    return value


def _project_from_core(payload: Mapping[str, object]) -> ProjectRecord:
    """Build the projection record from Cobble core's authoritative Project."""

    return ProjectRecord(
        id=_core_text(payload, "id"),
        schema_version=_core_text(payload, "schema_version"),
        name=_core_text(payload, "name"),
        description=_core_text(payload, "description"),
        status=_core_text(payload, "status"),
        environment=_core_text(payload, "environment"),
        default_model_id=_core_optional_text(payload, "default_model_id"),
        default_agent_id=_core_optional_text(payload, "default_agent_id"),
        default_case_id=_core_optional_text(payload, "default_case_id"),
        source=_core_text(payload, "source"),
        external_id=_core_optional_text(payload, "external_id"),
        source_id=_core_text(payload, "source_id"),
        source_hash=_core_text(payload, "source_hash"),
        projection_version=_core_text(payload, "projection_version"),
        revision=_core_int(payload, "revision"),
        created_at=_core_text(payload, "created_at"),
        updated_at=_core_text(payload, "updated_at"),
    )


def _challenge_from_core(payload: Mapping[str, object]) -> ChallengeRecord:
    """Build the projection record from Cobble core's authoritative Challenge."""

    policy = payload.get("submission_policy_json")
    if not isinstance(policy, str):
        raise StorageError("Cobble core omitted 'submission_policy_json'")
    return ChallengeRecord(
        id=_core_text(payload, "id"),
        schema_version=_core_text(payload, "schema_version"),
        project_id=_core_text(payload, "project_id"),
        environment=_core_text(payload, "environment"),
        source=_core_text(payload, "source"),
        external_id=_core_optional_text(payload, "external_id"),
        title=_core_text(payload, "title"),
        category=_core_text(payload, "category"),
        description=_core_text(payload, "description"),
        score=_core_int(payload, "score"),
        status=_core_text(payload, "status"),
        flag_format=_core_text(payload, "flag_format"),
        submission_policy=decode_json_object(policy),
        source_id=_core_text(payload, "source_id"),
        source_hash=_core_text(payload, "source_hash"),
        projection_version=_core_text(payload, "projection_version"),
        revision=_core_int(payload, "revision"),
        created_at=_core_text(payload, "created_at"),
        updated_at=_core_text(payload, "updated_at"),
    )

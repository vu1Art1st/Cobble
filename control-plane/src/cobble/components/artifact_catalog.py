"""Case-scoped Artifact upload and listing."""

from io import BytesIO
from zipfile import BadZipFile, ZipFile

from cobble.components.audit_log import AuditLog
from cobble.errors import InvalidRequestError, ResourceLimitError
from cobble.storage.artifacts import ArtifactRecord, ArtifactStore

_APK_MIME_TYPE = "application/vnd.android.package-archive"
_APK_SOURCE_KIND = "sample.apk"


class ArtifactCatalog:
    """Ingest authorized APK samples and list case Artifacts."""

    def __init__(
        self,
        artifacts: ArtifactStore,
        *,
        max_ingest_bytes: int,
        audit: AuditLog | None = None,
        actor: str = "local_ui",
    ) -> None:
        self._artifacts = artifacts
        self._max_ingest_bytes = max_ingest_bytes
        self._audit = audit
        self._actor = actor

    def ingest_apk(
        self,
        *,
        case_id: str,
        filename: str,
        content: bytes,
    ) -> ArtifactRecord:
        """Validate and store one authorized APK without exposing its path."""

        if not filename.lower().endswith(".apk"):
            raise InvalidRequestError(
                code="artifact.apk_filename_invalid",
                message="APK upload filename must end with .apk",
            )
        if not content:
            raise InvalidRequestError(
                code="artifact.apk_empty",
                message="APK upload is empty",
            )
        if len(content) > self._max_ingest_bytes:
            raise ResourceLimitError(
                code="artifact.ingest_limit_exceeded",
                message="APK upload exceeds the configured ingest limit",
            )
        _validate_apk_archive(content)
        artifact = self._artifacts.put_bytes(
            case_id=case_id,
            content=content,
            mime_type=_APK_MIME_TYPE,
            source_kind=_APK_SOURCE_KIND,
        )
        if self._audit is not None:
            self._audit.append(
                case_id=case_id,
                kind="artifact.ingested",
                actor=self._actor,
                payload={
                    "artifact_id": artifact.id,
                    "sha256": artifact.sha256,
                    "size_bytes": artifact.size_bytes,
                    "mime_type": artifact.mime_type,
                    "source_kind": artifact.source_kind,
                },
            )
        return artifact

    def list_apks(
        self,
        *,
        case_id: str,
        limit: int = 50,
    ) -> tuple[ArtifactRecord, ...]:
        """List ingested APK Artifacts inside one case."""

        return self._artifacts.list_for_case(
            case_id=case_id,
            source_kind=_APK_SOURCE_KIND,
            limit=limit,
        )


def _validate_apk_archive(content: bytes) -> None:
    try:
        with ZipFile(BytesIO(content)) as archive:
            names = set(archive.namelist())
    except BadZipFile as exc:
        raise InvalidRequestError(
            code="artifact.apk_invalid",
            message="APK upload is not a valid ZIP archive",
        ) from exc
    if "AndroidManifest.xml" not in names:
        raise InvalidRequestError(
            code="artifact.apk_manifest_missing",
            message="APK archive does not contain AndroidManifest.xml",
        )
    if not any(name.startswith("classes") and name.endswith(".dex") for name in names):
        raise InvalidRequestError(
            code="artifact.apk_dex_missing",
            message="APK archive does not contain any DEX file",
        )

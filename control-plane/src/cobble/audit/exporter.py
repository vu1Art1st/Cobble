"""Atomic local audit bundle creation."""

import json
import os
import re
import shutil
from dataclasses import dataclass
from datetime import UTC, datetime
from hashlib import sha256
from pathlib import Path
from uuid import uuid4

from cobble.errors import AuditExportError, StorageError
from cobble.storage.audit import AuditEventRecord, AuditRepository, AuditVerification
from cobble.storage.cases import CaseRepository
from cobble.storage.json_values import JsonObject

_CASE_ID_PATTERN = re.compile(r"^case_[0-9a-f]{32}$")


@dataclass(frozen=True, slots=True)
class AuditExportResult:
    """Portable result returned after a local audit export."""

    relative_path: str
    manifest_sha256: str
    event_count: int
    last_seq: int
    last_hash: str | None
    verification: AuditVerification


class AuditExporter:
    """Verify and export one case audit chain without external upload."""

    def __init__(
        self,
        *,
        audit: AuditRepository,
        cases: CaseRepository,
        data_root: Path,
    ) -> None:
        self._audit = audit
        self._cases = cases
        self._data_root = data_root.resolve()
        self._export_root = self._data_root / "audit-exports"

    def export(self, case_id: str) -> AuditExportResult:
        """Create an atomic audit bundle for an existing case."""

        if _CASE_ID_PATTERN.fullmatch(case_id) is None:
            raise AuditExportError("Case ID is not valid for audit export")
        self._cases.get(case_id)
        verification = self._audit.verify(case_id)
        if not verification.ok:
            raise AuditExportError(
                "Audit chain verification failed before export",
                hint="Restore a verified database snapshot before exporting",
            )
        events = self._audit.list_events(case_id)
        timestamp = datetime.now(UTC).strftime("%Y%m%dT%H%M%SZ")
        bundle_name = f"{case_id}-{timestamp}-{uuid4().hex[:8]}"
        self._export_root.mkdir(parents=True, exist_ok=True)
        staging = self._export_root / f".staging-{uuid4().hex}"
        final = self._export_root / bundle_name
        try:
            staging.mkdir()
            events_sha256 = self._write_events(staging / "events.jsonl", events)
            verify_sha256 = self._write_verification(
                staging / "verify-report.json",
                verification,
            )
            manifest = self._manifest(
                case_id=case_id,
                events=events,
                verification=verification,
                events_sha256=events_sha256,
                verify_sha256=verify_sha256,
            )
            manifest_bytes = _encode_json(manifest)
            (staging / "manifest.json").write_bytes(manifest_bytes)
            os.replace(staging, final)
        except OSError as exc:
            shutil.rmtree(staging, ignore_errors=True)
            raise StorageError("Audit export bundle could not be written") from exc
        return AuditExportResult(
            relative_path=final.relative_to(self._data_root).as_posix(),
            manifest_sha256=sha256(manifest_bytes).hexdigest(),
            event_count=verification.event_count,
            last_seq=verification.last_seq,
            last_hash=verification.last_hash,
            verification=verification,
        )

    def _write_events(self, path: Path, events: tuple[AuditEventRecord, ...]) -> str:
        content = b"".join(_encode_json(_event_document(event)) + b"\n" for event in events)
        path.write_bytes(content)
        return sha256(content).hexdigest()

    def _write_verification(self, path: Path, verification: AuditVerification) -> str:
        document: JsonObject = {
            "ok": verification.ok,
            "event_count": verification.event_count,
            "last_seq": verification.last_seq,
            "last_hash": verification.last_hash,
            "first_bad_seq": verification.first_bad_seq,
            "reason": verification.reason,
        }
        content = _encode_json(document)
        path.write_bytes(content)
        return sha256(content).hexdigest()

    def _manifest(
        self,
        *,
        case_id: str,
        events: tuple[AuditEventRecord, ...],
        verification: AuditVerification,
        events_sha256: str,
        verify_sha256: str,
    ) -> JsonObject:
        return {
            "schema_version": "1.0",
            "case_id": case_id,
            "created_at": datetime.now(UTC).isoformat(),
            "event_count": len(events),
            "last_seq": verification.last_seq,
            "last_hash": verification.last_hash,
            "files": {
                "events.jsonl": events_sha256,
                "verify-report.json": verify_sha256,
            },
        }


def _event_document(event: AuditEventRecord) -> JsonObject:
    return {
        "id": event.id,
        "case_id": event.case_id,
        "schema_version": event.schema_version,
        "seq": event.seq,
        "kind": event.kind,
        "actor": event.actor,
        "payload": event.payload,
        "payload_sha256": event.payload_sha256,
        "prev_hash": event.prev_hash,
        "event_hash": event.event_hash,
        "created_at": event.created_at,
    }


def _encode_json(value: JsonObject) -> bytes:
    return json.dumps(
        value,
        ensure_ascii=False,
        separators=(",", ":"),
        sort_keys=True,
    ).encode("utf-8")

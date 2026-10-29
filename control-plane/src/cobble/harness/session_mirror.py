"""Incremental redacted mirror for DSH Session v4 logs."""

import json
import re
from hashlib import sha256
from io import BytesIO, TextIOWrapper
from pathlib import Path
from typing import cast

import zstandard
from pydantic import JsonValue

from cobble.errors import DshRuntimeError
from cobble.storage.dsh_sessions import (
    DshMirrorEventInput,
    DshMirrorEventRecord,
    DshMirrorResult,
    DshSessionRecord,
    DshSessionRepository,
    DshSessionVerification,
)
from cobble.storage.json_values import JsonObject, encode_json_object

_SESSION_ID_PATTERN = re.compile(r"^session-[A-Za-z0-9-]{1,120}$")
_SESSION_FILE_PATTERN = re.compile(r"^session(?:\.v(?P<version>\d+))?\.jsonl(?:\.zstd)?$")
_MAX_SOURCE_BYTES = 64 * 1024 * 1024
_MAX_LINE_CHARS = 8 * 1024 * 1024


class SessionMirror:
    """Read one DSH Session source and append its redacted event projection."""

    def __init__(
        self,
        *,
        repository: DshSessionRepository,
        dsh_home: Path,
    ) -> None:
        self._repository = repository
        self._dsh_home = dsh_home.resolve()
        self._sessions_root = (self._dsh_home / "sessions").resolve()

    def mirror(self, session_id: str) -> DshMirrorResult:
        """Mirror an existing Session or fail if no source exists."""

        source_path = self._find_source(session_id)
        if source_path is None:
            raise DshRuntimeError(
                "DSH Session source was not found",
                code="model.session_mirror_not_found",
                retryable=False,
            )
        return self._mirror_path(session_id, source_path)

    def mirror_if_present(self, session_id: str) -> DshMirrorResult | None:
        """Mirror a Session when its source exists."""

        source_path = self._find_source(session_id)
        if source_path is None:
            return None
        return self._mirror_path(session_id, source_path)

    def get(self, session_id: str) -> DshSessionRecord:
        """Read mirrored Session metadata."""

        return self._repository.get(session_id)

    def list_events(
        self,
        *,
        session_id: str,
        after_seq: int = -1,
        limit: int = 200,
    ) -> tuple[DshMirrorEventRecord, ...]:
        """List redacted mirrored events."""

        return self._repository.list_events(
            session_id=session_id,
            after_seq=after_seq,
            limit=limit,
        )

    def verify(self, session_id: str) -> DshSessionVerification:
        """Mirror any new source events, then verify the chain."""

        self.mirror(session_id)
        return self._repository.verify(session_id)

    def _mirror_path(self, session_id: str, source_path: Path) -> DshMirrorResult:
        try:
            source_bytes = source_path.read_bytes()
        except OSError as exc:
            raise DshRuntimeError(
                "DSH Session source could not be read",
                code="model.session_mirror_read_failed",
            ) from exc
        if len(source_bytes) > _MAX_SOURCE_BYTES:
            raise DshRuntimeError(
                "DSH Session source exceeds the local mirror limit",
                code="model.session_mirror_too_large",
                retryable=False,
            )
        lines = self._decompress_lines(source_path, source_bytes)
        header, event_values = _parse_session_lines(session_id, lines)
        format_version = header.get("version")
        if format_version != 4:
            raise DshRuntimeError(
                "Unsupported DSH Session format version",
                code="model.session_format_unsupported",
                retryable=False,
            )
        events = tuple(_redact_event(item) for item in event_values)
        status = _session_status(event_values)
        relative_path = source_path.relative_to(self._dsh_home).as_posix()
        return self._repository.mirror(
            session_id=session_id,
            format_version=4,
            source_log_relative_path=relative_path,
            source_size_bytes=len(source_bytes),
            source_sha256=sha256(source_bytes).hexdigest(),
            status=status,
            events=events,
        )

    def _find_source(self, session_id: str) -> Path | None:
        if _SESSION_ID_PATTERN.fullmatch(session_id) is None:
            raise DshRuntimeError(
                "DSH Session ID is invalid",
                code="model.session_id_invalid",
                retryable=False,
            )
        if not self._sessions_root.is_dir():
            return None
        candidates = [
            path
            for path in self._sessions_root.rglob(f"{session_id}/session*.jsonl*")
            if path.parent.name == session_id
        ]
        if not candidates:
            return None
        directories = {candidate.parent.resolve() for candidate in candidates}
        if len(directories) != 1:
            raise DshRuntimeError(
                "DSH Session source is ambiguous",
                code="model.session_source_ambiguous",
                retryable=False,
            )
        session_directory = next(iter(directories))
        if not session_directory.is_relative_to(self._sessions_root):
            raise DshRuntimeError(
                "DSH Session source escaped the configured home",
                code="model.session_source_invalid",
                retryable=False,
            )
        ranked: list[tuple[int, Path]] = []
        for candidate in candidates:
            match = _SESSION_FILE_PATTERN.fullmatch(candidate.name)
            if match is not None:
                ranked.append((int(match.group("version") or "0"), candidate.resolve()))
        if not ranked:
            return None
        ranked.sort(key=lambda item: item[0], reverse=True)
        return ranked[0][1]

    def _decompress_lines(self, source_path: Path, source_bytes: bytes) -> tuple[str, ...]:
        try:
            if source_path.name.endswith(".jsonl.zstd"):
                decompressor = zstandard.ZstdDecompressor()
                raw_reader = decompressor.stream_reader(
                    BytesIO(source_bytes),
                    read_across_frames=True,
                )
                with raw_reader, TextIOWrapper(raw_reader, encoding="utf-8") as reader:
                    return _bounded_lines(reader)
            with TextIOWrapper(BytesIO(source_bytes), encoding="utf-8") as reader:
                return _bounded_lines(reader)
        except (OSError, UnicodeDecodeError, zstandard.ZstdError) as exc:
            raise DshRuntimeError(
                "DSH Session source decompression failed",
                code="model.session_source_invalid",
                retryable=False,
            ) from exc


def _bounded_lines(reader: TextIOWrapper) -> tuple[str, ...]:
    lines: list[str] = []
    for line in reader:
        if len(line) > _MAX_LINE_CHARS:
            raise DshRuntimeError(
                "DSH Session line exceeds the local mirror limit",
                code="model.session_line_too_large",
                retryable=False,
            )
        lines.append(line)
    return tuple(lines)


def _parse_session_lines(
    session_id: str,
    lines: tuple[str, ...],
) -> tuple[JsonObject, tuple[JsonObject, ...]]:
    parsed: list[JsonObject] = []
    try:
        for line in lines:
            if not line.strip():
                continue
            value = cast(JsonValue, json.loads(line))
            if not isinstance(value, dict):
                raise ValueError("Session row is not an object")
            parsed.append({str(key): item for key, item in value.items()})
    except (TypeError, ValueError, json.JSONDecodeError) as exc:
        raise DshRuntimeError(
            "DSH Session contains invalid JSON",
            code="model.session_source_invalid",
            retryable=False,
        ) from exc
    if not parsed or parsed[0].get("type") != "session" or parsed[0].get("id") != session_id:
        raise DshRuntimeError(
            "DSH Session header does not match the requested Session",
            code="model.session_header_invalid",
            retryable=False,
        )
    events = tuple(item for item in parsed[1:] if "seq" in item)
    return parsed[0], events


def _redact_event(event: JsonObject) -> DshMirrorEventInput:
    seq = event.get("seq")
    event_type = event.get("type")
    event_time = event.get("time")
    if (
        not isinstance(seq, int)
        or not isinstance(event_type, str)
        or not isinstance(event_time, int)
    ):
        raise DshRuntimeError(
            "DSH Session event envelope is invalid",
            code="model.session_event_invalid",
            retryable=False,
        )
    payload_json, payload_sha256 = encode_json_object(event)
    del payload_json
    data = event.get("data")
    meta = _safe_meta(event_type, data if isinstance(data, dict) else {})
    return DshMirrorEventInput(
        seq=seq,
        event_type=event_type,
        event_time_ms=event_time,
        payload_sha256=payload_sha256,
        meta=meta,
    )


def _safe_meta(event_type: str, data: dict[str, JsonValue]) -> JsonObject:
    if event_type in {"system/message", "user/message", "assistant/message"}:
        message = data.get("message") if isinstance(data.get("message"), dict) else data
        source = message.get("source") if isinstance(message, dict) else None
        meta: JsonObject = {
            "role": message.get("role") if isinstance(message, dict) else None,
            "source_kind": source.get("kind") if isinstance(source, dict) else None,
            "block_types": _block_types(message),
            "content_chars": _content_chars(message),
        }
        if event_type == "assistant/message":
            usage = data.get("usage")
            stream = data.get("stream")
            meta["usage"] = usage if isinstance(usage, dict) else None
            meta["stream_chunks"] = len(stream) if isinstance(stream, list) else 0
        return meta
    if event_type == "request/header":
        header = data.get("header") if isinstance(data.get("header"), dict) else {}
        config = header.get("config") if isinstance(header, dict) else {}
        tools = header.get("tools") if isinstance(header, dict) else None
        return {
            "provider": config.get("provider") if isinstance(config, dict) else None,
            "model": config.get("model") if isinstance(config, dict) else None,
            "max_tokens": config.get("maxTokens") if isinstance(config, dict) else None,
            "tool_count": len(tools) if isinstance(tools, list) else 0,
        }
    if event_type == "request/context":
        return {
            "provider": data.get("provider"),
            "model": data.get("model"),
            "context_window": data.get("contextWindow"),
        }
    if event_type in {"assistant/attempt", "assistant/message"}:
        usage = data.get("usage")
        stream = data.get("stream")
        return {
            "usage": usage if isinstance(usage, dict) else None,
            "stream_chunks": len(stream) if isinstance(stream, list) else 0,
        }
    if event_type == "turn/end":
        reason = data.get("reason") if isinstance(data.get("reason"), dict) else {}
        error = reason.get("error") if isinstance(reason, dict) else None
        return {
            "reason_kind": reason.get("kind") if isinstance(reason, dict) else None,
            "error_code": error.get("code") if isinstance(error, dict) else None,
        }
    if event_type in {"step/start", "step/end"}:
        return {"turn": data.get("turn"), "step": data.get("step")}
    if event_type == "agent/inbox/spliced":
        inserted = data.get("inserted")
        return {
            "target": data.get("target"),
            "inserted_count": len(inserted) if isinstance(inserted, list) else 0,
            "removed_count": data.get("removedCount", 0),
        }
    if event_type == "session/title":
        title = data.get("title")
        source = data.get("source")
        return {
            "title_chars": len(title) if isinstance(title, str) else 0,
            "source_kind": source.get("kind") if isinstance(source, dict) else None,
        }
    return {}


def _block_types(message: object) -> list[JsonValue]:
    if not isinstance(message, dict):
        return []
    content = message.get("content")
    if not isinstance(content, list):
        return []
    return [
        item.get("type")
        for item in content
        if isinstance(item, dict) and isinstance(item.get("type"), str)
    ]


def _content_chars(message: object) -> int:
    if not isinstance(message, dict):
        return 0
    content = message.get("content")
    if not isinstance(content, list):
        return 0
    total = 0
    for block in content:
        if isinstance(block, dict) and isinstance(block.get("text"), str):
            total += len(block["text"])
    return total


def _session_status(events: tuple[JsonObject, ...]) -> str:
    for event in reversed(events):
        if event.get("type") != "turn/end":
            continue
        data = event.get("data")
        reason = data.get("reason") if isinstance(data, dict) else None
        kind = reason.get("kind") if isinstance(reason, dict) else None
        if kind == "completed":
            return "completed"
        if kind == "error":
            return "error"
        if kind in {"interrupted", "aborted", "cancelled"}:
            return "interrupted"
    return "active"

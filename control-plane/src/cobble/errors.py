"""Stable domain errors and client-facing categories."""

from enum import StrEnum


class ErrorCategory(StrEnum):
    """Categories consumed by local clients for recovery behavior."""

    invalid_request = "invalid_request"
    not_found = "not_found"
    conflict = "conflict"
    configuration = "configuration"
    storage = "storage"
    model = "model"
    tool = "tool"
    budget = "budget"
    approval = "approval"
    audit = "audit"
    auth = "auth"
    internal = "internal"


class CobbleError(Exception):
    """Base error carrying a stable wire contract."""

    def __init__(
        self,
        *,
        code: str,
        category: ErrorCategory,
        message: str,
        http_status: int = 500,
        hint: str | None = None,
        retryable: bool = False,
        failoverable: bool = False,
    ) -> None:
        super().__init__(message)
        self.code = code
        self.category = category
        self.message = message
        self.http_status = http_status
        self.hint = hint
        self.retryable = retryable
        self.failoverable = failoverable


class ConflictError(CobbleError):
    """A resource state conflicts with the requested mutation."""

    def __init__(self, *, code: str, message: str, hint: str | None = None) -> None:
        super().__init__(
            code=code,
            category=ErrorCategory.conflict,
            message=message,
            http_status=409,
            hint=hint,
        )


class ConfigurationError(CobbleError):
    """Configuration is missing, invalid, or unsafe."""

    def __init__(self, message: str, *, hint: str | None = None) -> None:
        super().__init__(
            code="configuration.invalid",
            category=ErrorCategory.configuration,
            message=message,
            hint=hint,
        )


class StorageError(CobbleError):
    """SQLite or storage infrastructure failed safely."""

    def __init__(self, message: str, *, hint: str | None = None) -> None:
        super().__init__(
            code="storage.unavailable",
            category=ErrorCategory.storage,
            message=message,
            http_status=503,
            hint=hint,
            retryable=True,
        )


class MigrationError(StorageError):
    """The schema migration state is invalid or inconsistent."""

    def __init__(self, message: str, *, hint: str | None = None) -> None:
        super().__init__(message, hint=hint)
        self.code = "storage.migration_invalid"
        self.retryable = False


class InvalidRequestError(CobbleError):
    """Caller-provided data is syntactically valid but semantically unsafe."""

    def __init__(self, *, code: str, message: str, hint: str | None = None) -> None:
        super().__init__(
            code=code,
            category=ErrorCategory.invalid_request,
            message=message,
            http_status=400,
            hint=hint,
        )


class ResourceNotFoundError(CobbleError):
    """A case-scoped resource does not exist."""

    def __init__(self, *, code: str, message: str) -> None:
        super().__init__(
            code=code,
            category=ErrorCategory.not_found,
            message=message,
            http_status=404,
        )


class ResourceLimitError(CobbleError):
    """A configured local resource limit would be exceeded."""

    def __init__(self, *, code: str, message: str, hint: str | None = None) -> None:
        super().__init__(
            code=code,
            category=ErrorCategory.invalid_request,
            message=message,
            http_status=413,
            hint=hint,
        )


class EvidenceIntegrityError(StorageError):
    """Stored evidence does not match its recorded hash or path."""

    def __init__(self, message: str, *, hint: str | None = None) -> None:
        super().__init__(message, hint=hint)
        self.code = "evidence.integrity_failed"


class ToolExecutionError(CobbleError):
    """A registered tool handler failed safely."""

    def __init__(
        self,
        *,
        code: str,
        message: str,
        hint: str | None = None,
        retryable: bool = False,
        raw_output: bytes | None = None,
        raw_mime_type: str = "text/plain",
    ) -> None:
        super().__init__(
            code=code,
            category=ErrorCategory.tool,
            message=message,
            http_status=502,
            hint=hint,
            retryable=retryable,
        )
        self.raw_output = raw_output
        self.raw_mime_type = raw_mime_type


class LeaseConflictError(CobbleError):
    """A writer lane already has a live owner."""

    def __init__(self, message: str) -> None:
        super().__init__(
            code="tool.lease_conflict",
            category=ErrorCategory.tool,
            message=message,
            http_status=409,
            retryable=True,
        )


class AuditExportError(CobbleError):
    """Audit content cannot be safely exported."""

    def __init__(self, message: str, *, hint: str | None = None) -> None:
        super().__init__(
            code="audit.export_failed",
            category=ErrorCategory.audit,
            message=message,
            http_status=409,
            hint=hint,
        )


class DshRuntimeError(CobbleError):
    """The managed DSH runtime failed or became unavailable."""

    def __init__(
        self,
        message: str,
        *,
        code: str = "model.runtime_unavailable",
        hint: str | None = None,
        retryable: bool = True,
    ) -> None:
        super().__init__(
            code=code,
            category=ErrorCategory.model,
            message=message,
            http_status=503,
            hint=hint,
            retryable=retryable,
        )


class ModelTurnError(CobbleError):
    """A started DSH turn failed after the runtime became available."""

    def __init__(
        self,
        message: str,
        *,
        code: str = "model.runtime_turn_failed",
        hint: str | None = None,
        retryable: bool = False,
    ) -> None:
        super().__init__(
            code=code,
            category=ErrorCategory.model,
            message=message,
            http_status=502,
            hint=hint,
            retryable=retryable,
        )


class DependencyError(CobbleError):
    """An external dependency the local build needs is not configured/reachable."""

    def __init__(
        self,
        *,
        code: str,
        message: str,
        hint: str | None = None,
        retryable: bool = False,
    ) -> None:
        super().__init__(
            code=code,
            category=ErrorCategory.storage,
            message=message,
            http_status=503,
            hint=hint,
            retryable=retryable,
        )


class TurnCancelledError(ConflictError):
    """An operator cancellation stopped the turn before it produced an outcome."""

    def __init__(self, message: str = "The turn was cancelled") -> None:
        super().__init__(code="turn.cancelled", message=message)

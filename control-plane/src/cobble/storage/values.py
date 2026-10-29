"""Shared value validation for persistence records."""

from datetime import UTC, datetime

from cobble.errors import InvalidRequestError


def utc_now_text() -> str:
    """Return a stable UTC timestamp for persistence."""

    return datetime.now(UTC).isoformat()


def require_text(value: str, *, field: str, max_length: int) -> str:
    """Require stripped, non-empty bounded text."""

    normalized = value.strip()
    if not normalized:
        raise InvalidRequestError(
            code=f"storage.{field}_required",
            message=f"{field.replace('_', ' ').title()} is required",
        )
    if len(normalized) > max_length:
        raise InvalidRequestError(
            code=f"storage.{field}_too_long",
            message=f"{field.replace('_', ' ').title()} exceeds the local limit",
            hint=f"Keep {field.replace('_', ' ')} at or below {max_length} characters",
        )
    return normalized

"""Workspace settings: only the values the backend actually enforces.

The workbench Settings screen historically came from a local mock, and most of its
fields have no backend consumer: the environment travels on each Project or
Challenge, concurrency belongs to the configuration resources, flag confirmation
is a per-Challenge submission policy, secret redaction is always on, and no
autonomous auto-approval exists. Storing those would be a save that changes
nothing, so they are reported as read-only or unsupported with the interface that
owns each - never presented as if they had been applied.
"""

from dataclasses import dataclass
from datetime import timedelta
from typing import Final

from cobble.components.workbench_events import WorkbenchEventLog
from cobble.errors import InvalidRequestError
from cobble.storage.json_values import JsonObject
from cobble.storage.workspace_settings import (
    WorkspaceSettingsRepository,
    WorkspaceSettingsVersionRecord,
)

# The built-in idempotency grace, used until an operator states a retention.
DEFAULT_RETENTION_HOURS: Final = 25
MIN_RETENTION_DAYS: Final = 1
MAX_RETENTION_DAYS: Final = 365

# Fields this service persists and the backend enforces.
WRITABLE_FIELDS: Final = ("retentionDays",)

# Fields whose value is real but decided elsewhere; the value is reported, writes
# are refused with the reason, and `owner` names the interface that can change it.
READ_ONLY_FIELDS: Final[tuple[tuple[str, str], ...]] = (
    (
        "logLevel",
        "process configuration read at startup (CAIRNRE_SERVER_LOG_LEVEL); "
        "changing it requires a restart, so it is not writable at runtime",
    ),
)

# Fields with no consumer at all. Reporting them with a reason is the honest
# answer; accepting them would be a save that changes nothing.
UNSUPPORTED_FIELDS: Final[tuple[tuple[str, str, str], ...]] = (
    (
        "environment",
        "every Project and Challenge carries its own environment as a request field",
        "POST /api/v1/workbench/projects, POST /api/v1/workbench/challenges",
    ),
    (
        "concurrency",
        "concurrency is per configuration resource, not a workspace-wide switch",
        "POST /api/v1/workbench/configuration/model-profiles",
    ),
    (
        "requireFlagConfirmation",
        "flag confirmation is a per-Challenge submission policy",
        "POST /api/v1/workbench/challenges",
    ),
    (
        "autoApproveReadonly",
        "approvals are operator decisions; the backend has no autonomous approval path",
        "POST /api/v1/workbench/approvals/{approval_id}/decision",
    ),
    (
        "redactSecrets",
        "Session events are always redacted; this must not be switchable off",
        "-",
    ),
)


@dataclass(frozen=True, slots=True)
class SettingsFieldView:
    """One field as the API reports it."""

    field: str
    writable: bool
    value: object
    reason: str | None
    owner: str | None


@dataclass(frozen=True, slots=True)
class WorkspaceSettingsView:
    """The effective settings of one environment."""

    environment: str
    revision: int
    values: JsonObject
    fields: tuple[SettingsFieldView, ...]
    updated_at: str


class WorkspaceSettingsService:
    """Own the settings fact and resolve the values it enforces."""

    def __init__(
        self,
        *,
        settings: WorkspaceSettingsRepository,
        events: WorkbenchEventLog,
        log_level: str,
    ) -> None:
        self._settings = settings
        self._events = events
        self._log_level = log_level

    def retention(self, environment: str = "production") -> timedelta:
        """Return the idempotency reservation window this workspace enforces.

        Unset keeps the built-in grace; a stated value is used as days. This is a
        real consumer: it decides `expires_at` on every new reservation, so the
        setting is observable rather than merely stored.
        """

        record = self._settings.get(environment)
        raw = record.values.get("retentionDays")
        if raw is None:
            return timedelta(hours=DEFAULT_RETENTION_HOURS)
        return timedelta(days=_retention_days(raw))

    def read(self, environment: str) -> WorkspaceSettingsView:
        """Report the enforced values, the read-only ones, and the gaps."""

        record = self._settings.get(environment)
        values: JsonObject = {}
        fields: list[SettingsFieldView] = []
        for name in WRITABLE_FIELDS:
            raw = record.values.get(name)
            effective: int | None = None
            if raw is not None and name == "retentionDays":
                effective = _retention_days(raw)
                values[name] = effective
            fields.append(
                SettingsFieldView(
                    field=name,
                    writable=True,
                    value=effective,
                    reason=None,
                    owner=None,
                )
            )
        for name, reason in READ_ONLY_FIELDS:
            fields.append(
                SettingsFieldView(
                    field=name,
                    writable=False,
                    value=self._log_level if name == "logLevel" else None,
                    reason=reason,
                    owner=None,
                )
            )
        for name, reason, owner in UNSUPPORTED_FIELDS:
            fields.append(
                SettingsFieldView(
                    field=name,
                    writable=False,
                    value=None,
                    reason=reason,
                    owner=owner,
                )
            )
        return WorkspaceSettingsView(
            environment=record.environment,
            revision=record.revision,
            values=values,
            fields=tuple(fields),
            updated_at=record.updated_at,
        )

    def write(
        self,
        *,
        environment: str,
        values: JsonObject,
        expected_revision: int,
        actor: str = "local_operator",
    ) -> WorkspaceSettingsView:
        """Persist one new revision of the enforced values."""

        if not values:
            raise InvalidRequestError(
                code="settings.values_empty",
                message="No settings values were provided",
            )
        rejected: list[str] = []
        normalized: JsonObject = {}
        for name, raw in values.items():
            if name in WRITABLE_FIELDS:
                normalized[name] = _retention_days(raw) if name == "retentionDays" else raw
                continue
            rejected.append(f"{name} ({_ownership(name)})")
        if rejected:
            raise InvalidRequestError(
                code="settings.field_not_writable",
                message="Some settings cannot be written: " + ", ".join(sorted(rejected)),
                hint=(
                    "Ensure the value is enforced by the backend before offering it as "
                    "writable; unsupported fields are reported by GET /api/v1/workbench/settings"
                ),
            )
        previous = self._settings.get(environment)
        record = self._settings.write(
            environment=environment,
            values=normalized,
            expected_revision=expected_revision,
            actor=actor,
        )
        self._events.publish(
            event_type="settings.updated",
            scope_kind="global",
            subject_type="workspace_settings",
            subject_id=record.id,
            correlation_id=record.id,
            data={
                "environment": record.environment,
                "revision": record.revision,
                "previous_revision": previous.revision,
                "changed_fields": ",".join(sorted(normalized)),
                "actor": actor,
            },
        )
        return self.read(environment)

    def versions(
        self, environment: str, *, limit: int = 50
    ) -> list[WorkspaceSettingsVersionRecord]:
        """Return the revision history for the Settings screen."""

        return self._settings.versions(environment, limit=limit)


def _ownership(name: str) -> str:
    for field_name, reason in READ_ONLY_FIELDS:
        if field_name == name:
            return f"read-only: {reason}"
    for field_name, reason, owner in UNSUPPORTED_FIELDS:
        if field_name == name:
            return f"unsupported: {reason}; owned by {owner}"
    return "unknown field"


def _retention_days(raw: object) -> int:
    """Accept only a whole number of days inside the supported range."""

    if isinstance(raw, bool) or not isinstance(raw, int):
        raise InvalidRequestError(
            code="settings.value_invalid",
            message="retentionDays must be a whole number of days",
        )
    if raw < MIN_RETENTION_DAYS or raw > MAX_RETENTION_DAYS:
        raise InvalidRequestError(
            code="settings.value_invalid",
            message=(
                f"retentionDays must be between {MIN_RETENTION_DAYS} and {MAX_RETENTION_DAYS}"
            ),
        )
    return raw

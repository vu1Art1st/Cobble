"""Typed client for the Cobble core secret store (Phase 3B).

The BFF never persists a credential. It hands values to core, reads one back only
when it must make an outbound call, and keeps the reference, hint and health it is
allowed to store. Values travel through a 0600 temporary file rather than the
command line, so they never appear in the process table, a shell history or a log.
"""

from __future__ import annotations

import tempfile
from dataclasses import dataclass
from pathlib import Path
from typing import Literal, NoReturn, cast

from cobble.core.runner import CoreRunner
from cobble.errors import (
    ConflictError,
    InvalidRequestError,
    ResourceNotFoundError,
    StorageError,
)

SecretScope = Literal["platform", "mcp", "model", "other"]


@dataclass(frozen=True, slots=True)
class SecretMetadata:
    """Everything the BFF may store or show about a secret."""

    name: str
    hint: str
    scope: str
    status: str
    current_version: int
    key_fingerprint: str
    health: str | None = None
    created_at: str = ""
    updated_at: str = ""


@dataclass(frozen=True, slots=True)
class CoreSecretClient(CoreRunner):
    """Invoke the Cobble core `secret-*` verbs."""

    @classmethod
    def from_environment(cls) -> CoreSecretClient:
        resolved = CoreRunner.from_environment()
        return cls(binary=resolved.binary, db_path=resolved.db_path)

    def _map_error(self, code: str, message: str) -> NoReturn:
        match code:
            case "unknown_secret":
                raise ResourceNotFoundError(code="secret.unknown", message=message)
            case "secret_referenced":
                raise ConflictError(
                    code="secret.referenced",
                    message=message,
                    hint="Remove the referencing configuration first, or delete with force.",
                )
            case "master_key_invalid":
                raise StorageError(
                    message,
                    hint="Check COBBLE_MASTER_KEY or the 0600 key file before retrying.",
                )
            case "secret_unreadable":
                raise StorageError(
                    message,
                    hint="The ciphertext or master key changed; set the secret again.",
                )
            case "invalid_input":
                raise InvalidRequestError(code="secret.invalid_input", message=message)
            case _:
                raise StorageError(message, hint=f"cobble core reported {code}")

    def set_secret(
        self,
        name: str,
        value: str,
        *,
        hint: str = "",
        scope: SecretScope = "platform",
    ) -> SecretMetadata:
        """Create a secret, or store a new version of an existing one."""

        return self._send_value("secret-set", name, value, hint=hint, scope=scope)

    def rotate_secret(self, name: str, value: str, *, hint: str = "") -> SecretMetadata:
        """Append a new version to an existing secret."""

        return self._send_value("secret-rotate", name, value, hint=hint)

    def get_secret(self, name: str) -> str:
        """Read one value back. This is the only value-returning method."""

        payload = self._run("secret-get", extra=("--name", name))
        value = payload.get("value")
        if not isinstance(value, str):
            raise StorageError(f"Cobble core returned no value for secret {name!r}")
        return value

    def list_secrets(self) -> tuple[str, tuple[SecretMetadata, ...]]:
        """Return the master-key fingerprint and per-secret metadata with health."""

        payload = self._run("secret-list")
        entries = payload.get("secrets")
        if not isinstance(entries, list):
            raise StorageError("Cobble core returned a malformed secret list")
        metadata = tuple(
            _metadata(cast(dict[str, object], entry))
            for entry in entries
            if isinstance(entry, dict)
        )
        return _text(payload, "key_fingerprint"), metadata

    def check_secrets(self) -> tuple[str, dict[str, str]]:
        """Return the master-key fingerprint and a name to health map."""

        payload = self._run("secret-check")
        health = payload.get("health")
        if not isinstance(health, dict):
            raise StorageError("Cobble core returned a malformed secret health map")
        return _text(payload, "key_fingerprint"), {
            str(name): str(state) for name, state in cast(dict[str, object], health).items()
        }

    def rollback_secret(self, name: str, version: int) -> SecretMetadata:
        """Point a secret back at an earlier version."""

        if version < 1:
            raise InvalidRequestError(
                code="secret.invalid_input",
                message="A secret version must be a positive integer",
            )
        payload = self._run(
            "secret-rollback", extra=("--name", name, "--version", str(version))
        )
        return _metadata(payload)

    def delete_secret(self, name: str, *, force: bool = False) -> None:
        """Delete a secret; a referenced secret is refused unless forced."""

        extra = ("--name", name, "--force") if force else ("--name", name)
        self._run("secret-delete", extra=extra)

    def add_reference(self, name: str, *, owner_kind: str, owner_id: str) -> None:
        """Record that a BFF resource depends on a secret."""

        self._run(
            "secret-reference",
            extra=(
                "--action",
                "add",
                "--name",
                name,
                "--owner-kind",
                owner_kind,
                "--owner-id",
                owner_id,
            ),
        )

    def remove_reference(self, name: str, *, owner_kind: str, owner_id: str) -> None:
        """Drop one owner's dependency on a secret."""

        self._run(
            "secret-reference",
            extra=(
                "--action",
                "remove",
                "--name",
                name,
                "--owner-kind",
                owner_kind,
                "--owner-id",
                owner_id,
            ),
        )

    def references(self, name: str) -> tuple[str, ...]:
        """List the owners that depend on a secret."""

        payload = self._run("secret-reference", extra=("--action", "list", "--name", name))
        owners = payload.get("referenced_by")
        if not isinstance(owners, list):
            raise StorageError("Cobble core returned a malformed reference list")
        return tuple(str(owner) for owner in owners)

    def _send_value(
        self,
        verb: str,
        name: str,
        value: str,
        *,
        hint: str = "",
        scope: str = "",
    ) -> SecretMetadata:
        if value == "":
            raise InvalidRequestError(
                code="secret.invalid_input", message="A secret value must not be empty"
            )
        handle = tempfile.NamedTemporaryFile(  # noqa: SIM115 - closed in finally
            "w", suffix=".secret", prefix="cobble-secret-", delete=False, encoding="utf-8"
        )
        path = Path(handle.name)
        try:
            with handle:
                handle.write(value)
            extra = ["--name", name, "--value-file", str(path)]
            if hint:
                extra += ["--hint", hint]
            if scope:
                extra += ["--scope", scope]
            return _metadata(self._run(verb, extra=tuple(extra)))
        finally:
            path.unlink(missing_ok=True)


def _metadata(payload: dict[str, object]) -> SecretMetadata:
    version = payload.get("current_version")
    if isinstance(version, bool) or not isinstance(version, int):
        raise StorageError("Cobble core returned a malformed secret version")
    health = payload.get("health")
    return SecretMetadata(
        name=_text(payload, "name"),
        hint=_text(payload, "hint"),
        scope=_text(payload, "scope"),
        status=_text(payload, "status"),
        current_version=version,
        key_fingerprint=_text(payload, "key_fingerprint"),
        health=health if isinstance(health, str) else None,
        created_at=_text(payload, "created_at"),
        updated_at=_text(payload, "updated_at"),
    )


def _text(payload: dict[str, object], key: str) -> str:
    value = payload.get(key, "")
    if not isinstance(value, str):
        raise StorageError(f"Cobble core returned a malformed secret {key!r}")
    return value

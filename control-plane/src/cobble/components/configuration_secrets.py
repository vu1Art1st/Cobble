"""Translate configuration secrets into Cobble core secret references.

The control plane stores a *reference* per secret leaf: the core secret name, a
non-secret hint and the core version. Values only exist in transit — on the way in
they go straight to core, and on the way out they are fetched for one probe call
and never written back to the database.
"""

from __future__ import annotations

from dataclasses import dataclass

from cobble.storage.json_values import JsonObject

SECRET_NAME_PREFIX = "configuration"

# Leaf paths the configuration API accepts, one core secret each.
_TOP_LEVEL_SECRETS = ("api_key",)
_NESTED_SECRETS = ("headers", "environment")


@dataclass(frozen=True, slots=True)
class SecretReference:
    """What the BFF is allowed to keep about one secret."""

    name: str
    hint: str
    version: int

    def to_json(self) -> JsonObject:
        return {"name": self.name, "hint": self.hint, "version": self.version}


def hint_for(value: str) -> str:
    """Derive the historical credential hint without keeping the value.

    Short values get no suffix at all, so a hint can never describe a value that
    is too small to be a real credential.
    """

    return value[-4:] if len(value) >= 8 else "set"


def flatten_secrets(secrets: JsonObject) -> dict[str, str]:
    """Flatten a configuration secret object into leaf paths to store in core.

    ``{"api_key": "k", "headers": {"Authorization": "Bearer t"}}`` becomes
    ``{"api_key": "k", "headers.Authorization": "Bearer t"}``. Non-string leaves
    are ignored: they are configuration, not credentials.
    """

    leaves: dict[str, str] = {}
    for key in _TOP_LEVEL_SECRETS:
        value = secrets.get(key)
        if isinstance(value, str) and value:
            leaves[key] = value
    for key in _NESTED_SECRETS:
        nested = secrets.get(key)
        if not isinstance(nested, dict):
            continue
        for nested_key, nested_value in nested.items():
            if isinstance(nested_value, str) and nested_value:
                leaves[f"{key}.{nested_key}"] = nested_value
    return leaves


def secret_name(resource_id: str, path: str) -> str:
    """The stable core secret name for one configuration leaf."""

    return f"{SECRET_NAME_PREFIX}.{resource_id}.{path}"


def refs_to_json(refs: dict[str, SecretReference]) -> JsonObject:
    """Render leaf references as the nested object the API already speaks."""

    rendered: JsonObject = {}
    for path, reference in refs.items():
        parts = path.split(".")
        cursor = rendered
        for part in parts[:-1]:
            nested = cursor.get(part)
            if not isinstance(nested, dict):
                nested = {}
                cursor[part] = nested
            cursor = nested
        cursor[parts[-1]] = reference.to_json()
    return rendered


def refs_from_json(payload: JsonObject) -> dict[str, SecretReference]:
    """Read leaf references back out of the stored nested object."""

    refs: dict[str, SecretReference] = {}
    for key, value in payload.items():
        if isinstance(value, dict):
            nested = value
            if "name" in nested:
                refs[key] = _reference(nested)
            else:
                for nested_key, nested_value in nested.items():
                    if isinstance(nested_value, dict):
                        refs[f"{key}.{nested_key}"] = _reference(nested_value)
    return refs


def assemble_secrets(leaves: dict[str, str]) -> JsonObject:
    """Rebuild the nested secret object from resolved leaf values."""

    assembled: JsonObject = {}
    for path, value in leaves.items():
        parts = path.split(".")
        cursor = assembled
        for part in parts[:-1]:
            nested = cursor.get(part)
            if not isinstance(nested, dict):
                nested = {}
                cursor[part] = nested
            cursor = nested
        cursor[parts[-1]] = value
    return assembled


def key_names(payload: JsonObject, field: str) -> list[str]:
    """List the key names recorded for a nested secret field, without values."""

    nested = payload.get(field)
    if not isinstance(nested, dict):
        return []
    return sorted(str(key) for key in nested)


def _reference(payload: JsonObject) -> SecretReference:
    name = payload.get("name")
    hint = payload.get("hint")
    version = payload.get("version")
    if not isinstance(name, str) or not name:
        raise ValueError("secret reference is missing its core name")
    return SecretReference(
        name=name,
        hint=hint if isinstance(hint, str) else "",
        version=version if isinstance(version, int) and not isinstance(version, bool) else 0,
    )

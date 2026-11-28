"""Canonical JSON object helpers for persisted records."""

import json
from hashlib import sha256
from typing import cast

from pydantic import JsonValue

JsonObject = dict[str, JsonValue]


def encode_json_object(value: JsonObject) -> tuple[str, str]:
    """Encode a JSON object canonically and return its SHA256."""

    encoded = json.dumps(
        value,
        ensure_ascii=False,
        separators=(",", ":"),
        sort_keys=True,
    )
    return encoded, sha256(encoded.encode("utf-8")).hexdigest()


def decode_json_object(value: str) -> JsonObject:
    """Decode a stored JSON object or fail with a simple value error."""

    loaded = cast(JsonValue, json.loads(value))
    if not isinstance(loaded, dict):
        raise ValueError("stored JSON value is not an object")
    return {str(key): item for key, item in loaded.items()}


def encode_json_array(value: list[JsonValue]) -> tuple[str, str]:
    """Encode a JSON array canonically and return its SHA256.

    Array order is significant, so unlike objects this does not sort.
    """

    encoded = json.dumps(
        value,
        ensure_ascii=False,
        separators=(",", ":"),
    )
    return encoded, sha256(encoded.encode("utf-8")).hexdigest()


def decode_json_array(value: str) -> list[JsonValue]:
    """Decode a stored JSON array or fail with a simple value error."""

    loaded = cast(JsonValue, json.loads(value))
    if not isinstance(loaded, list):
        raise ValueError("stored JSON value is not an array")
    return list(loaded)

"""Password hashing and policy using only the Python standard library.

scrypt is memory-hard and available in the standard library; no extra
dependency is introduced. Hashes are stored with a per-password random salt and
the parameters needed to verify them later. Verification uses a constant-time
comparison.
"""

from __future__ import annotations

import hmac
import json
import secrets
from hashlib import scrypt
from typing import Final

_MIN_LENGTH: Final = 8
_MAX_LENGTH: Final = 256
_SCRYPT_N: Final = 16_384
_SCRYPT_R: Final = 8
_SCRYPT_P: Final = 1
_SCRYPT_DKLEN: Final = 32
_SCRYPT_MAXMEM: Final = 64 * 1024 * 1024

_COMMON_PASSWORDS: Final = frozenset(
    {
        "password",
        "password1",
        "password123",
        "12345678",
        "123456789",
        "1234567890",
        "qwerty123",
        "qwertyuiop",
        "letmein1",
        "admin123",
        "admin1234",
        "cobble123",
        "cobble1234",
        "changeme",
        "iloveyou",
        "11111111",
        "00000000",
        "abc12345",
        "a1234567",
    }
)


class PasswordPolicyError(ValueError):
    """The supplied password does not satisfy the local policy."""


def validate_password(password: str) -> None:
    """Raise PasswordPolicyError when a password is too weak for local use."""

    if not isinstance(password, str):
        raise PasswordPolicyError("password must be a string")
    if len(password) < _MIN_LENGTH:
        raise PasswordPolicyError("password must be at least 8 characters")
    if len(password) > _MAX_LENGTH:
        raise PasswordPolicyError("password is too long")
    if password.strip() != password or any(ch.isspace() for ch in password):
        raise PasswordPolicyError("password must not contain whitespace")
    if password.lower() in _COMMON_PASSWORDS:
        raise PasswordPolicyError("password is too common")
    classes = sum(
        (
            any(ch.islower() for ch in password),
            any(ch.isupper() for ch in password),
            any(ch.isdigit() for ch in password),
            any(not ch.isalnum() for ch in password),
        )
    )
    if classes < 2:
        raise PasswordPolicyError("password must mix at least two character classes")


def hash_password(password: str, *, salt_hex: str | None = None) -> tuple[str, str, str]:
    """Return (hash_hex, salt_hex, params_json) for a password."""

    salt = bytes.fromhex(salt_hex) if salt_hex else secrets.token_bytes(16)
    if len(salt) < 16:
        raise ValueError("salt must be at least 16 bytes")
    derived = scrypt(
        password.encode("utf-8"),
        salt=salt,
        n=_SCRYPT_N,
        r=_SCRYPT_R,
        p=_SCRYPT_P,
        maxmem=_SCRYPT_MAXMEM,
        dklen=_SCRYPT_DKLEN,
    )
    params = json.dumps({"n": _SCRYPT_N, "r": _SCRYPT_R, "p": _SCRYPT_P, "dklen": _SCRYPT_DKLEN})
    return derived.hex(), salt.hex(), params


def verify_password(
    password: str,
    *,
    password_hash: str,
    salt_hex: str,
    params_json: str,
) -> bool:
    """Check a password against a stored scrypt record; never raises on bad input."""

    try:
        params = json.loads(params_json)
        n = int(params["n"])
        r = int(params["r"])
        p = int(params["p"])
        dklen = int(params["dklen"])
        # Bound work factors so a corrupted row cannot become a DoS primitive.
        if not (1024 <= n <= 1 << 20 and 1 <= r <= 32 and 1 <= p <= 8 and 16 <= dklen <= 64):
            return False
        derived = scrypt(
            password.encode("utf-8"),
            salt=bytes.fromhex(salt_hex),
            n=n,
            r=r,
            p=p,
            maxmem=_SCRYPT_MAXMEM,
            dklen=dklen,
        )
        return hmac.compare_digest(derived.hex(), password_hash)
    except (ValueError, KeyError, TypeError, MemoryError):
        return False


_DUMMY_SALT = "00" * 16
_DUMMY_HASH, _DUMMY_SALT_HEX, _DUMMY_PARAMS = hash_password("cobble-dummy-password", salt_hex=_DUMMY_SALT)


def dummy_verify(password: str) -> None:
    """Spend comparable work when the username does not exist."""

    verify_password(
        password,
        password_hash=_DUMMY_HASH,
        salt_hex=_DUMMY_SALT_HEX,
        params_json=_DUMMY_PARAMS,
    )

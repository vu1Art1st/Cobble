"""Lightweight crypto helpers for common CTF transforms."""

from __future__ import annotations

import base64
import codecs
import hashlib
import string
import time
import urllib.parse


def _xor(data: bytes, key: bytes) -> bytes:
    return bytes(b ^ key[i % len(key)] for i, b in enumerate(data))


def _rot(s: str, n: int) -> str:
    out = []
    for c in s:
        if c.isalpha():
            base = ord("A") if c.isupper() else ord("a")
            out.append(chr((ord(c) - base + n) % 26 + base))
        else:
            out.append(c)
    return "".join(out)


def run(params: dict, run_id: str) -> dict:
    started = time.monotonic()
    op = params.get("op", "identify")
    data = params.get("data", "")
    raw_input = params.get("input", data)
    facts: list[str] = []

    if op == "identify":
        facts.append(f"len={len(data)}")
        printable = sum(c in string.printable for c in data[:256])
        facts.append(f"printable_ratio={printable / max(min(len(data), 256), 1):.2f}")
        for name in ("md5", "sha1", "sha256"):
            facts.append(f"{name}={hashlib.new(name, data.encode()).hexdigest()}")
        stripped = "".join(data.split())
        if stripped and all(c in string.hexdigits for c in stripped):
            facts.append("looks_hex")
        try:
            if len(stripped) % 4 == 0:
                decoded = base64.b64decode(stripped, validate=True)
                facts.append(f"base64_decodes_to={decoded[:64]!r}")
        except Exception:
            pass
    elif op == "b64decode":
        facts.append(repr(base64.b64decode(raw_input, validate=False)[:256]))
    elif op == "url_b64decode":
        raw = urllib.parse.unquote(raw_input)
        facts.append(repr(base64.b64decode(raw, validate=False)[:256]))
    elif op == "xor":
        key = params.get("key", "").encode()
        if not key:
            return {"error": "xor requires a key"}
        result = _xor(raw_input.encode(), key)
        facts.append(repr(result[:256]))
    elif op == "rot":
        facts.append(_rot(raw_input, int(params.get("shift", 13))))
    elif op == "hexdecode":
        facts.append(repr(bytes.fromhex(raw_input)[:256]))
    else:
        return {"error": f"unknown crypto op: {op!r}"}

    return {
        "tool": "python_crypto",
        "exit_code": 0,
        "timed_out": False,
        "duration_ms": int((time.monotonic() - started) * 1000),
        "summary": facts,
    }
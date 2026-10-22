"""Structured log analysis: field stats and anomaly highlights, no full scans."""

from __future__ import annotations

import base64
import re
import time
import urllib.parse
from collections import Counter
from pathlib import Path

from .flag_formats import find_flags

MAX_LINES = 500_000
LEVELS = ("error", "fail", "warn", "denied", "critical", "exception")
IP_RE = re.compile(r"\b(?:\d{1,3}\.){3}\d{1,3}\b")


def run(params: dict, run_id: str) -> dict:
    path = params.get("path", "")
    p = Path(path)
    if not p.is_absolute():
        p = Path.cwd() / p
    if not p.exists():
        return {"error": f"log not found: {path}"}

    started = time.monotonic()
    lines = 0
    level_counts: Counter[str] = Counter()
    ips: Counter[str] = Counter()
    users: Counter[str] = Counter()
    anomalies: list[str] = []
    decoded_flags: list[str] = []

    def decode_flags(value: str) -> list[str]:
        found: list[str] = []
        value = urllib.parse.unquote(value)
        for token in re.findall(r"[A-Za-z0-9+/=_-]{12,}", value):
            for part in ([token, token.split("=", 1)[1]] if "=" in token else [token]):
                raw = part.replace("-", "+").replace("_", "/")
                raw += "=" * ((4 - len(raw) % 4) % 4)
                try:
                    text = base64.b64decode(raw, validate=False).decode("utf-8", "replace")
                except Exception:
                    continue
                found.extend(find_flags(text))
        return found

    with open(p, encoding="utf-8", errors="replace") as f:
        for line in f:
            lines += 1
            if lines > MAX_LINES:
                break
            low = line.lower()
            decoded_flags.extend(decode_flags(line))
            for lv in LEVELS:
                if lv in low:
                    level_counts[lv] += 1
                    if len(anomalies) < 20:
                        anomalies.append(line.strip()[:250])
                    break
            for ip in IP_RE.findall(line):
                ips[ip] += 1
            for user in re.findall(r"\b(?:user|username|login)=([A-Za-z0-9_.-]{1,32})", line):
                users[user] += 1

    summary = [
        f"lines: {min(lines, MAX_LINES)}",
        "levels: " + (", ".join(f"{k}={v}" for k, v in level_counts.most_common(8)) or "none"),
        "top ips: " + (", ".join(f"{k}({v})" for k, v in ips.most_common(8)) or "none"),
        "top users: " + (", ".join(f"{k}({v})" for k, v in users.most_common(8)) or "none"),
    ]
    if anomalies:
        summary.append("anomalies: " + " | ".join(anomalies[:10]))
    if decoded_flags:
        summary.append("decoded flag-like strings: " + ", ".join(dict.fromkeys(decoded_flags[:8])))
    return {
        "tool": "log_analysis",
        "exit_code": 0,
        "timed_out": False,
        "duration_ms": int((time.monotonic() - started) * 1000),
        "summary": summary,
    }
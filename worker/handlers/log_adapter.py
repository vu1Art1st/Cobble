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
TIME_RE = re.compile(r"(20\d{2}[-/]\d{2}[-/]\d{2}[T ]\d{2}:\d{2}(?::\d{2})?)")


def _field_value(line: str, field: str) -> str | None:
    match = re.search(rf"(?:^|[\s,;]){re.escape(field)}=([^\s,;]{{1,128}})", line, re.I)
    return match.group(1) if match else None


def run(params: dict, run_id: str) -> dict:
    path = params.get("path", "")
    p = Path(path)
    if not p.is_absolute():
        p = Path.cwd() / p
    if not p.exists():
        return {"error": f"log not found: {path}"}

    mode = str(params.get("mode") or "detect")
    if mode not in {"detect", "index", "counts", "timeline", "sequence"}:
        return {"error": f"unsupported log_analysis mode: {mode}"}
    top_n = max(1, min(int(params.get("top") or 8), 100))
    fields = params.get("fields") or []
    if not isinstance(fields, list) or len(fields) > 32:
        return {"error": "log_analysis fields must be a list of at most 32 strings"}
    fields = [str(field)[:64] for field in fields]

    started = time.monotonic()
    lines = 0
    level_counts: Counter[str] = Counter()
    ips: Counter[str] = Counter()
    users: Counter[str] = Counter()
    timestamps: Counter[str] = Counter()
    field_counts: dict[str, Counter[str]] = {field: Counter() for field in fields}
    transitions: Counter[str] = Counter()
    index_lines: list[str] = []
    anomalies: list[str] = []
    decoded_flags: list[str] = []
    previous_level: str | None = None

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
        for raw_line in f:
            lines += 1
            if lines > MAX_LINES:
                break
            line = raw_line.rstrip("\r\n")
            low = line.lower()
            decoded_flags.extend(decode_flags(line))

            matched_level = None
            for lv in LEVELS:
                if lv in low:
                    level_counts[lv] += 1
                    matched_level = lv
                    if len(anomalies) < top_n:
                        anomalies.append(line.strip()[:250])
                    break
            if mode == "sequence":
                if matched_level and previous_level:
                    transitions[f"{previous_level} -> {matched_level}"] += 1
                if matched_level:
                    previous_level = matched_level

            for ip in IP_RE.findall(line):
                ips[ip] += 1
            for user in re.findall(r"\b(?:user|username|login)=([A-Za-z0-9_.-]{1,32})", line):
                users[user] += 1
            timestamp = TIME_RE.search(line)
            if timestamp:
                timestamps[timestamp.group(1)] += 1
            for field in fields:
                value = _field_value(line, field)
                if value:
                    field_counts[field][value] += 1
            if mode == "index" and len(index_lines) < top_n:
                index_lines.append(f"{lines}: {line[:220]}")

    summary = [f"mode: {mode}", f"lines: {min(lines, MAX_LINES)}"]
    if mode == "index":
        summary.extend(index_lines or ["index: none"])
    elif mode == "timeline":
        summary.append("timestamps: " + (", ".join(f"{k}({v})" for k, v in timestamps.most_common(top_n)) or "none"))
        summary.append("levels: " + (", ".join(f"{k}={v}" for k, v in level_counts.most_common(top_n)) or "none"))
    elif mode == "sequence":
        summary.append("level transitions: " + (", ".join(f"{k}({v})" for k, v in transitions.most_common(top_n)) or "none"))
    else:
        summary.extend([
            "levels: " + (", ".join(f"{k}={v}" for k, v in level_counts.most_common(top_n)) or "none"),
            "top ips: " + (", ".join(f"{k}({v})" for k, v in ips.most_common(top_n)) or "none"),
            "top users: " + (", ".join(f"{k}({v})" for k, v in users.most_common(top_n)) or "none"),
        ])
    for field, counts in field_counts.items():
        if counts:
            summary.append(f"field {field}: " + ", ".join(f"{k}({v})" for k, v in counts.most_common(top_n)))
    if mode == "detect" and anomalies:
        summary.append("anomalies: " + " | ".join(anomalies[:top_n]))
    if decoded_flags:
        summary.append("decoded flag-like strings: " + ", ".join(dict.fromkeys(decoded_flags[:8])))
    return {
        "tool": "log_analysis",
        "exit_code": 0,
        "timed_out": False,
        "duration_ms": int((time.monotonic() - started) * 1000),
        "summary": summary[:60],
        "mode": mode,
        "fields": fields,
        "top": top_n,
    }

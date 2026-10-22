"""Pcap analysis adapter (scapy imported on demand)."""

from __future__ import annotations

import time
from collections import Counter
from pathlib import Path


def run(params: dict, run_id: str) -> dict:
    from scapy.all import PcapReader, IP, TCP, UDP  # noqa: F401  (import check)

    path = params.get("path", "")
    p = Path(path)
    if not p.is_absolute():
        p = Path.cwd() / p
    if not p.exists():
        return {"error": f"pcap not found: {path}"}

    started = time.monotonic()
    packets = 0
    protocols: Counter[str] = Counter()
    conversations: Counter[str] = Counter()
    http_lines: list[str] = []
    credentials: list[str] = []

    with PcapReader(str(p)) as reader:
        for pkt in reader:
            packets += 1
            if IP in pkt:
                src, dst = pkt[IP].src, pkt[IP].dst
                proto = "TCP" if TCP in pkt else ("UDP" if UDP in pkt else str(pkt[IP].proto))
                protocols[proto] += 1
                conversations[f"{src} -> {dst}"] += 1
                if TCP in pkt and bytes(pkt[TCP].payload):
                    try:
                        text = bytes(pkt[TCP].payload).decode("utf-8", "replace")
                    except Exception:
                        continue
                    for line in text.splitlines():
                        low = line.lower()
                        if low.startswith(("get ", "post ", "user-agent:", "authorization:", "cookie:")):
                            http_lines.append(line.strip()[:200])
                        for key in ("password=", "passwd=", "user=", "login=", "token="):
                            if key in low:
                                credentials.append(line.strip()[:200])
            if packets >= 200000:  # hard cap for 1 vCPU
                break

    summary = [
        f"packets: {packets}",
        "protocols: " + ", ".join(f"{k}={v}" for k, v in protocols.most_common(8)),
        "top conversations: " + ", ".join(f"{k}({v})" for k, v in conversations.most_common(8)),
    ]
    if http_lines:
        summary.append("http samples: " + " | ".join(http_lines[:10]))
    if credentials:
        summary.append("credential-like fields: " + " | ".join(credentials[:10]))
    return {
        "tool": "scapy",
        "exit_code": 0,
        "timed_out": False,
        "duration_ms": int((time.monotonic() - started) * 1000),
        "summary": summary[:60],
    }
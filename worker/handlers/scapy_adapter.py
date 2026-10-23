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

    mode = str(params.get("mode") or "summary")
    if mode not in {"summary", "layers", "payloads"}:
        return {"error": f"unsupported scapy mode: {mode}"}
    max_packets = max(1, min(int(params.get("max_packets") or 200000), 200000))

    started = time.monotonic()
    packets = 0
    protocols: Counter[str] = Counter()
    conversations: Counter[str] = Counter()
    layers: Counter[str] = Counter()
    payload_samples: list[str] = []
    http_lines: list[str] = []
    credentials: list[str] = []

    with PcapReader(str(p)) as reader:
        for pkt in reader:
            packets += 1
            for layer in pkt.layers():
                layers[getattr(layer, "__name__", str(layer))] += 1
            if IP in pkt:
                src, dst = pkt[IP].src, pkt[IP].dst
                proto = "TCP" if TCP in pkt else ("UDP" if UDP in pkt else str(pkt[IP].proto))
                protocols[proto] += 1
                conversations[f"{src} -> {dst}"] += 1
                payload = b""
                if TCP in pkt:
                    payload = bytes(pkt[TCP].payload)
                elif UDP in pkt:
                    payload = bytes(pkt[UDP].payload)
                if payload and len(payload_samples) < 20:
                    text = payload.decode("utf-8", "replace")
                    if sum(ch.isprintable() or ch in "\r\n\t" for ch in text) >= max(1, len(text) // 2):
                        payload_samples.append(text.replace("\n", "\\n")[:200])
                    low = text.lower()
                    for line in text.splitlines():
                        low_line = line.lower()
                        if low_line.startswith(("get ", "post ", "user-agent:", "authorization:", "cookie:")):
                            http_lines.append(line.strip()[:200])
                        for key in ("password=", "passwd=", "user=", "login=", "token="):
                            if key in low_line:
                                credentials.append(line.strip()[:200])
            if packets >= max_packets:
                break

    summary = [
        f"packets: {packets}",
        "protocols: " + ", ".join(f"{k}={v}" for k, v in protocols.most_common(8)),
        "top conversations: " + ", ".join(f"{k}({v})" for k, v in conversations.most_common(8)),
    ]
    if mode == "layers":
        summary.append("layers: " + ", ".join(f"{k}={v}" for k, v in layers.most_common(16)))
    elif mode == "payloads":
        summary.append("payload samples: " + (" | ".join(payload_samples[:10]) or "none"))
    else:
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
        "mode": mode,
        "max_packets": max_packets,
    }

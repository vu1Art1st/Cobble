#!/usr/bin/env python3
"""Cobble one-shot Python worker.

Protocol: read one JSON-RPC 2.0 request line from stdin, write one response
line to stdout, then exit. The Go control plane enforces the wall-clock
timeout and a per-intent RLIMIT_AS/RLIMIT_CPU seal sized from the tool
manifest; handlers tighten limits per subprocess as defense in depth.

Kinds:
  echo / ping / oom / boom  — smoke-test probes (M0)
  run_tool                  — execute one whitelisted tool (M3)
  capabilities              — report which whitelisted tools exist on the box
"""

import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from handlers import run_tool  # noqa: E402


def handle_run(params: dict) -> dict:
    kind = params.get("kind", "")
    payload = params.get("payload", {})

    if kind == "ping":
        return {"pong": True}
    if kind == "echo":
        return {"echo": payload}
    if kind == "capabilities":
        return run_tool.capabilities(payload.get("manifest_path"))
    if kind == "oom":
        chunks = []
        block = b"\0" * (4 * 1024 * 1024)
        try:
            while True:
                chunks.append(bytearray(block))
        except MemoryError:
            return {"sealed": True, "allocated_mb": len(chunks) * 4}
    if kind == "boom":
        x = 0
        while True:
            x = (x + 1) % 1_000_003
    if kind == "run_tool":
        return run_tool.run(payload.get("tool", ""), payload.get("params") or {})
    return {"error": f"unknown kind: {kind!r}"}


def main() -> int:
    line = sys.stdin.readline()
    if not line:
        return 1
    try:
        req = json.loads(line)
    except json.JSONDecodeError as exc:
        print(json.dumps({"jsonrpc": "2.0", "id": None,
                          "error": {"code": -32700, "message": f"parse error: {exc}"}}))
        return 0

    resp = {"jsonrpc": "2.0", "id": req.get("id")}
    try:
        resp["result"] = handle_run(req.get("params") or {})
    except Exception as exc:  # noqa: BLE001 - worker boundary
        resp["error"] = {"code": -32000, "message": str(exc)}

    sys.stdout.write(json.dumps(resp) + "\n")
    sys.stdout.flush()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
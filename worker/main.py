#!/usr/bin/env python3
"""Cobble one-shot Python worker (M0 skeleton).

Protocol: read one JSON-RPC 2.0 request line from stdin, write one response
line to stdout, then exit. The Go control plane enforces the wall-clock
timeout, RLIMIT_AS and RLIMIT_CPU via a self-shim; we re-apply the memory
limit here as defense in depth (setrlimit can only lower it further once the
shim has sealed the hard limit).
"""

import json
import resource
import sys

MEM_LIMIT_BYTES = 300 * 1024 * 1024


def _apply_self_limits() -> None:
    try:
        resource.setrlimit(resource.RLIMIT_AS, (MEM_LIMIT_BYTES, MEM_LIMIT_BYTES))
    except (ValueError, OSError):
        pass  # the Go shim already sealed limits; never crash on the fallback


def handle_run(params: dict) -> dict:
    kind = params.get("kind", "")
    payload = params.get("payload", {})

    if kind == "ping":
        return {"pong": True}
    if kind == "echo":
        return {"echo": payload}
    if kind == "oom":
        # Deliberately allocate until the RLIMIT_AS seal trips.
        chunks = []
        block = b"\0" * (4 * 1024 * 1024)
        try:
            while True:
                chunks.append(bytearray(block))
        except MemoryError:
            return {"sealed": True, "allocated_mb": len(chunks) * 4}
    if kind == "boom":
        # Deliberate CPU spin for the M0 timeout acceptance test.
        x = 0
        while True:
            x = (x + 1) % 1_000_003
    return {"error": f"unknown kind: {kind!r}"}


def main() -> int:
    _apply_self_limits()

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
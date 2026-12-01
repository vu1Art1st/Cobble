#!/usr/bin/env python3
"""A minimal MCP stdio server for the Phase 4B execution tests.

It implements exactly the three methods core calls: initialize, tools/list and
tools/call. Behaviour knobs arrive through the environment so one fixture covers
the compatible and the incompatible cases.
"""

import json
import os
import sys

PROTOCOL = os.environ.get("MCP_FIXTURE_PROTOCOL", "2025-06-18")
BREAK_LIST = os.environ.get("MCP_FIXTURE_BREAK_LIST") == "1"

ECHO_SCHEMA = {
    "type": "object",
    "properties": {"text": {"type": "string", "minLength": 1, "maxLength": 200}},
    "required": ["text"],
    "additionalProperties": False,
}


def _reply(request_id: int, result: dict | None = None, error: dict | None = None) -> None:
    payload: dict = {"jsonrpc": "2.0", "id": request_id}
    if error is not None:
        payload["error"] = error
    else:
        payload["result"] = result
    sys.stdout.write(json.dumps(payload) + "\n")
    sys.stdout.flush()


def main() -> None:
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            request = json.loads(line)
        except json.JSONDecodeError:
            continue
        if "id" not in request:
            continue  # notifications/initialized needs no answer
        method = request.get("method")
        if method == "initialize":
            _reply(
                request["id"],
                {
                    "protocolVersion": PROTOCOL,
                    "capabilities": {"tools": {}},
                    "serverInfo": {"name": "cobble-test-mcp", "version": "1.0.0"},
                },
            )
        elif method == "tools/list":
            if BREAK_LIST:
                _reply(request["id"], {})
                continue
            _reply(
                request["id"],
                {
                    "tools": [
                        {
                            "name": "echo",
                            "description": "Echo the given text back",
                            "inputSchema": ECHO_SCHEMA,
                        }
                    ]
                },
            )
        elif method == "tools/call":
            params = request.get("params") or {}
            if params.get("name") != "echo":
                _reply(request["id"], error={"code": -32601, "message": "unknown tool"})
                continue
            arguments = params.get("arguments") or {}
            _reply(
                request["id"],
                {
                    "content": [{"type": "text", "text": f"echo:{arguments.get('text', '')}"}],
                    "isError": False,
                },
            )
        else:
            _reply(request["id"], error={"code": -32601, "message": "method not found"})


if __name__ == "__main__":
    main()

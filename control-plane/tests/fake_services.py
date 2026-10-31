"""Local fake provider and MCP servers for deterministic network tests."""

import json
import threading
from collections.abc import Iterator
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path


@contextmanager
def model_server(*, status: int = 200, model: str = "mock-model") -> Iterator[str]:
    class Handler(BaseHTTPRequestHandler):
        def do_GET(self) -> None:
            if status != 200:
                self.send_response(status)
                self.end_headers()
                return
            if self.path.endswith("/models"):
                self._json({"data": [{"id": model}]})
                return
            self.send_response(404)
            self.end_headers()

        def do_POST(self) -> None:
            _ = self.rfile.read(int(self.headers.get("content-length", "0")))
            if status != 200:
                self.send_response(status)
                self.end_headers()
                return
            if self.path.endswith("/chat/completions"):
                self._json(
                    {
                        "id": "chatcmpl-test",
                        "choices": [
                            {"index": 0, "message": {"role": "assistant", "content": "OK"}}
                        ],
                    }
                )
                return
            self.send_response(404)
            self.end_headers()

        def _json(self, payload: object) -> None:
            body = json.dumps(payload).encode()
            self.send_response(200)
            self.send_header("content-type", "application/json")
            self.send_header("content-length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, format: str, *args: object) -> None:
            del format, args

    with _serve(Handler) as base:
        yield f"{base}/v1"


@contextmanager
def mcp_http_server(*, sse: bool = False, duplicate: bool = False) -> Iterator[str]:
    tools = [
        {
            "name": "echo",
            "description": "Echo bounded text",
            "inputSchema": {
                "type": "object",
                "properties": {"text": {"type": "string"}},
                "required": ["text"],
                "additionalProperties": False,
            },
        }
    ]
    if duplicate:
        tools.append(dict(tools[0]))

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self) -> None:
            if not sse:
                self.send_response(405)
                self.end_headers()
                return
            body = b"event: endpoint\ndata: /mcp\n\n"
            self.send_response(200)
            self.send_header("content-type", "text/event-stream")
            self.send_header("content-length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_POST(self) -> None:
            size = int(self.headers.get("content-length", "0"))
            request = json.loads(self.rfile.read(size))
            method = request.get("method")
            if method == "notifications/initialized":
                self.send_response(202)
                self.end_headers()
                return
            if method == "initialize":
                result = {
                    "protocolVersion": "2024-11-05",
                    "capabilities": {"tools": {}},
                    "serverInfo": {"name": "fake", "version": "1"},
                }
            elif method == "tools/list":
                result = {"tools": tools}
            else:
                result = {}
            body = json.dumps(
                {"jsonrpc": "2.0", "id": request.get("id"), "result": result}
            ).encode()
            self.send_response(200)
            self.send_header("content-type", "application/json")
            self.send_header("mcp-session-id", "session-test")
            self.send_header("content-length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, format: str, *args: object) -> None:
            del format, args

    with _serve(Handler) as base:
        yield f"{base}/mcp"


def write_stdio_server(path: Path, *, duplicate: bool = False) -> tuple[str, str]:
    tools = [
        {
            "name": "echo",
            "description": "Echo",
            "inputSchema": {"type": "object", "properties": {}},
        }
    ]
    if duplicate:
        tools.append(dict(tools[0]))
    script = f"""#!/usr/bin/env python3
import json
import sys

for line in sys.stdin:
    request = json.loads(line)
    method = request.get("method")
    if method == "notifications/initialized":
        continue
    if method == "initialize":
        result = {{
            "protocolVersion": "2024-11-05",
            "capabilities": {{"tools": {{}}}},
            "serverInfo": {{"name": "fake", "version": "1"}},
        }}
    elif method == "tools/list":
        result = {{"tools": {json.dumps(tools)}}}
    else:
        result = {{}}
    print(json.dumps({{"jsonrpc": "2.0", "id": request.get("id"), "result": result}}), flush=True)
"""
    path.write_text(script, encoding="utf-8")
    path.chmod(0o755)
    return str(path), "MCP_TEST_TOKEN"


@contextmanager
def _serve(handler: type[BaseHTTPRequestHandler]) -> Iterator[str]:
    server = ThreadingHTTPServer(("127.0.0.1", 0), handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        host, port = server.server_address
        yield f"http://{host}:{port}"
    finally:
        server.shutdown()
        server.server_close()
        thread.join(timeout=5)

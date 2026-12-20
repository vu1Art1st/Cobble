from __future__ import annotations

import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore


class _UpstreamHandler(BaseHTTPRequestHandler):
    """Minimal stand-in for the Go core agent API (test transport only)."""

    def log_message(self, format: str, *args: Any) -> None:  # noqa: A002
        return

    def do_GET(self) -> None:  # noqa: N802
        if self.path.startswith("/api/v1/agent/health"):
            payload = json.dumps({"status": "ok", "service": "cobble-core"}).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return
        if self.path.startswith("/api/v1/agent/stream"):
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            self.wfile.write(b"id: 1\nevent: run.started\ndata: {}\n\n")
            self.wfile.flush()
            return
        if self.path.startswith("/api/v1/agent/error"):
            payload = json.dumps({"error": {"code": "agent.invalid_input", "message": "bad"}}).encode()
            self.send_response(400)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return
        self.send_response(404)
        self.end_headers()

    def do_POST(self) -> None:  # noqa: N802
        length = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(length)
        payload = json.dumps({"echo": body.decode(), "path": self.path}).encode()
        self.send_response(202)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)


def _start_upstream() -> tuple[ThreadingHTTPServer, str]:
    server = ThreadingHTTPServer(("127.0.0.1", 0), _UpstreamHandler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    host, port = server.server_address[:2]
    return server, f"http://{host}:{port}"


def test_agent_proxy_forwards_json_post_and_error(settings_store: SettingsStore, monkeypatch: Any) -> None:
    server, url = _start_upstream()
    try:
        monkeypatch.setenv("COBBLE_AGENT_CORE_URL", url)
        app = create_app(settings_store)
        with TestClient(app) as client:
            health = client.get("/api/v1/agent/health")
            assert health.status_code == 200
            assert health.json()["service"] == "cobble-core"

            posted = client.post("/api/v1/agent/sessions/s-1/messages?x=1", content=b'{"content":"hi"}')
            assert posted.status_code == 202
            assert posted.json()["path"] == "/api/v1/agent/sessions/s-1/messages?x=1"
            assert posted.json()["echo"] == '{"content":"hi"}'

            error = client.get("/api/v1/agent/error")
            assert error.status_code == 400
            assert error.json()["error"]["code"] == "agent.invalid_input"

            streamed = client.get("/api/v1/agent/stream")
            assert streamed.status_code == 200
            assert streamed.headers["content-type"].startswith("text/event-stream")
            assert "event: run.started" in streamed.text
    finally:
        server.shutdown()
        server.server_close()


def test_agent_proxy_reports_core_unavailable(settings_store: SettingsStore, monkeypatch: Any) -> None:
    monkeypatch.setenv("COBBLE_AGENT_CORE_URL", "http://127.0.0.1:1")
    app = create_app(settings_store)
    with TestClient(app) as client:
        response = client.get("/api/v1/agent/health")
    assert response.status_code == 503
    body = response.json()
    assert body["ok"] is False
    assert body["error"]["code"] == "agent.core_unavailable"
    assert body["error"]["retryable"] is True

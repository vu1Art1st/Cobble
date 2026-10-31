from pathlib import Path
from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from fake_services import mcp_http_server, write_stdio_server


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def _create_server(client: TestClient, body: dict[str, object]) -> dict[str, object]:
    response = client.post("/api/v1/workbench/mcp-servers", headers=_headers(), json=body)
    assert response.status_code == 201
    return response.json()


def test_mcp_http_sse_and_stdio_discovery(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        with mcp_http_server() as http_url:
            http_server = _create_server(
                client,
                {
                    "name": "HTTP MCP",
                    "transport": "http",
                    "url": http_url,
                    "timeout_seconds": 2,
                },
            )
            http_result = client.post(
                f"/api/v1/workbench/mcp-servers/{http_server['id']}/discover",
                headers=_headers(),
            )
        with mcp_http_server(sse=True) as sse_url:
            sse_server = _create_server(
                client,
                {
                    "name": "SSE MCP",
                    "transport": "sse",
                    "url": sse_url,
                    "timeout_seconds": 2,
                },
            )
            sse_result = client.post(
                f"/api/v1/workbench/mcp-servers/{sse_server['id']}/discover",
                headers=_headers(),
            )
        script, _ = write_stdio_server(
            Path(settings_store.get_storage().data_root) / "stdio_mcp.py"
        )
        stdio_server = _create_server(
            client,
            {
                "name": "stdio MCP",
                "transport": "stdio",
                "command": [script],
                "env": {"MCP_TOKEN": "stdio-secret"},
                "timeout_seconds": 2,
            },
        )
        stdio_result = client.post(
            f"/api/v1/workbench/mcp-servers/{stdio_server['id']}/discover",
            headers=_headers(),
        )

    for result in (http_result, sse_result, stdio_result):
        assert result.status_code == 200
        assert result.json()["valid"] is True
        assert result.json()["healthy"] is True
        assert result.json()["tools"][0]["name"] == "echo"
        assert result.json()["tools"][0]["execution_allowed"] is False


def test_mcp_duplicate_tool_names_fail_discovery(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client, mcp_http_server(duplicate=True) as url:
        server = _create_server(
            client,
            {
                "name": "Duplicate MCP",
                "transport": "http",
                "url": url,
                "timeout_seconds": 2,
            },
        )
        result = client.post(
            f"/api/v1/workbench/mcp-servers/{server['id']}/discover",
            headers=_headers(),
        )

    assert result.status_code == 200
    assert result.json()["valid"] is False
    assert result.json()["healthy"] is False
    assert result.json()["errors"] == ["mcp.tool_duplicate"]

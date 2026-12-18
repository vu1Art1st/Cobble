"""Phase 3C: the ToolDefinition catalog read."""

from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from fake_services import mcp_http_server


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def test_native_catalog_is_listed_with_its_authorization_metadata(
    settings_store: SettingsStore,
) -> None:
    """Native actions come from the locked catalog and are already allowlisted."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        response = client.get("/api/v1/tool-definitions", params={"source": "native"})

    assert response.status_code == 200, response.text
    body = response.json()
    assert body["catalog_version"]
    assert len(body["catalog_sha256"]) == 64
    definitions = body["tool_definitions"]
    assert definitions, "the static catalog must expose its actions"

    by_id = {entry["id"]: entry for entry in definitions}
    assert len(by_id) == len(definitions), "ids must be unique"
    for entry in definitions:
        assert entry["source"] == "native"
        assert entry["id"] == f"native.{entry['namespace']}.{entry['name']}"
        assert entry["allowlist_status"] == "approved"
        assert entry["execution_allowed"] is True
        assert entry["risk"] in {"r0", "r1", "r2", "r3"}
        assert entry["lane"]
        assert entry["arguments_model"]
        assert entry["timeout_ms"] > 0

    # A writer action is visible as such, with its approval risk.
    install = by_id["native.device.install"]
    assert install["writer"] is True
    assert install["idempotent"] is True
    assert install["risk"] == "r2"

    # A read-only action carries no writer authority.
    status_entry = by_id["native.case.status"]
    assert status_entry["writer"] is False


def test_discovered_mcp_tools_are_listed_without_execution_authority(
    settings_store: SettingsStore,
) -> None:
    """Discovery adds review-only definitions; it never grants execution."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        with mcp_http_server() as url:
            created = client.post(
                "/api/v1/workbench/mcp-servers",
                headers=_headers(),
                json={
                    "name": "Local tools",
                    "transport": "http",
                    "url": url,
                    "timeout_seconds": 2,
                },
            )
            assert created.status_code == 201, created.text
            server_id = created.json()["id"]
            discovery = client.post(
                f"/api/v1/workbench/mcp-servers/{server_id}/discover", headers=_headers()
            )
            assert discovery.status_code == 200, discovery.text

        listed = client.get("/api/v1/tool-definitions", params={"source": "mcp"})
        filtered = client.get("/api/v1/tool-definitions", params={"server_id": server_id})
        only_native = client.get("/api/v1/tool-definitions", params={"source": "native"})

    assert listed.status_code == 200, listed.text
    definitions = listed.json()["tool_definitions"]
    assert len(definitions) == 1
    entry = definitions[0]
    assert entry["source"] == "mcp"
    assert entry["name"] == "echo"
    assert entry["server_id"] == server_id
    assert entry["namespace"] == server_id
    assert entry["category"] == "mcp"
    assert entry["allowlist_status"] == "pending"
    # Discovery is not authority: the ToolBroker still owns execution.
    assert entry["execution_allowed"] is False
    assert len(entry["schema_sha256"]) == 64
    assert entry["description"] == "Echo bounded text"
    assert entry["revision"] == 1

    assert filtered.status_code == 200
    assert len(filtered.json()["tool_definitions"]) == 1
    # The native catalog is unaffected by MCP discovery.
    assert all(entry["source"] == "native" for entry in only_native.json()["tool_definitions"])


def test_catalog_filters_reject_unknown_values(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        bad_source = client.get("/api/v1/tool-definitions", params={"source": "plugin"})
        bad_status = client.get("/api/v1/tool-definitions", params={"allowlist_status": "maybe"})

    assert bad_source.status_code == 422
    assert bad_status.status_code == 422


def test_catalog_needs_no_credential_value(settings_store: SettingsStore) -> None:
    """The listing is metadata only: a secret in a server config never appears."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        with mcp_http_server() as url:
            created = client.post(
                "/api/v1/workbench/mcp-servers",
                headers=_headers(),
                json={
                    "name": "Secret tools",
                    "transport": "http",
                    "url": url,
                    "headers": {"Authorization": "Bearer catalogue-secret"},
                    "timeout_seconds": 2,
                },
            )
            client.post(
                f"/api/v1/workbench/mcp-servers/{created.json()['id']}/discover",
                headers=_headers(),
            )
        response = client.get("/api/v1/tool-definitions")

    assert response.status_code == 200
    assert "catalogue-secret" not in response.text


def test_tool_definitions_expose_json_schema_for_schema_to_table_rendering(
    settings_store: SettingsStore,
) -> None:
    """Phase 5 2D: native and MCP definitions carry their argument JSON Schema."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        native = client.get("/api/v1/tool-definitions", params={"source": "native"})
        with mcp_http_server() as url:
            created = client.post(
                "/api/v1/workbench/mcp-servers",
                headers=_headers(),
                json={
                    "name": "Schema tools",
                    "transport": "http",
                    "url": url,
                    "timeout_seconds": 2,
                },
            )
            discovery = client.post(
                f"/api/v1/workbench/mcp-servers/{created.json()['id']}/discover",
                headers=_headers(),
            )
            assert discovery.status_code == 200, discovery.text
        mcp = client.get("/api/v1/tool-definitions", params={"source": "mcp"})

    assert native.status_code == 200
    native_definitions = native.json()["tool_definitions"]
    assert native_definitions
    for entry in native_definitions:
        schema = entry["input_schema"]
        assert isinstance(schema, dict)
        assert schema.get("type") == "object"
        assert isinstance(schema.get("properties", {}), dict)
        assert entry["arguments_model"]
    with_properties = [
        entry for entry in native_definitions if entry["input_schema"].get("properties")
    ]
    assert with_properties, "at least one arguments model should yield typed properties"
    assert any(
        isinstance(value, dict) and "type" in value
        for entry in with_properties
        for value in entry["input_schema"]["properties"].values()
    )

    assert mcp.status_code == 200
    mcp_definitions = mcp.json()["tool_definitions"]
    assert len(mcp_definitions) == 1
    schema = mcp_definitions[0]["input_schema"]
    assert isinstance(schema, dict)
    assert schema.get("type") == "object"
    assert schema.get("properties"), "discovered MCP schema must be readable without executing"

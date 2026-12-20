"""Phase 5: legacy tool-definition catalog read remains; MCP review/write APIs are gone."""

from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from legacy_seed import seed_mcp_server


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def test_native_catalog_is_listed_with_its_authorization_metadata(
    settings_store: SettingsStore,
) -> None:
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
        schema = entry["input_schema"]
        assert isinstance(schema, dict)
        assert schema.get("type") == "object"
        assert isinstance(schema.get("properties", {}), dict)

    install = by_id["native.device.install"]
    assert install["writer"] is True
    assert install["idempotent"] is True
    assert install["risk"] == "r2"
    status_entry = by_id["native.case.status"]
    assert status_entry["writer"] is False


def test_catalog_filters_reject_unknown_values(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        bad_source = client.get("/api/v1/tool-definitions", params={"source": "plugin"})
        bad_status = client.get("/api/v1/tool-definitions", params={"allowlist_status": "maybe"})

    assert bad_source.status_code == 422
    assert bad_status.status_code == 422


def test_mcp_write_and_review_routes_are_gone(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        seeded = seed_mcp_server(
            client,
            name="Legacy MCP",
            headers={"Authorization": "Bearer catalogue-secret"},
        )
        for method, path, body in [
            ("POST", "/api/v1/workbench/mcp-servers", {"name": "x", "transport": "http", "url": "https://x.invalid"}),
            ("POST", f"/api/v1/workbench/mcp-servers/{seeded['id']}/discover", None),
            ("POST", "/api/v1/workbench/mcp-tools/mcp.tool/decision", {"decision": "approved"}),
            ("POST", "/api/v1/workbench/mcp-tool-calls", {}),
        ]:
            response = client.request(method, path, headers=_headers(), json=body)
            assert response.status_code == 410, (method, path, response.status_code)
            assert response.json()["error"]["code"] == "legacy.api_removed"
        listed = client.get("/api/v1/tool-definitions")
        assert listed.status_code == 200
        assert "catalogue-secret" not in listed.text

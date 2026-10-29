from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.errors import ConfigurationError
from cobble.settings import SettingsStore


def test_health_returns_service_identity(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        response = client.get("/api/v1/health")

    assert response.status_code == 200
    assert response.json() == {"status": "ok", "service": "cobble"}
    assert response.headers["x-request-id"].startswith("req_")


def test_domain_error_returns_safe_envelope(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)

    @app.get("/api/v1/test-error")
    async def raise_configuration_error() -> None:
        raise ConfigurationError(
            "Configuration is invalid",
            hint="Fix the test configuration",
        )

    with TestClient(app) as client:
        response = client.get(
            "/api/v1/test-error",
            headers={"x-request-id": "req_test-123"},
        )

    assert response.status_code == 500
    assert response.json() == {
        "ok": False,
        "error": {
            "code": "configuration.invalid",
            "category": "configuration",
            "message": "Configuration is invalid",
            "hint": "Fix the test configuration",
            "retryable": False,
            "failoverable": False,
            "request_id": "req_test-123",
        },
    }


def test_unhandled_error_returns_safe_envelope(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)

    @app.get("/api/v1/test-unhandled")
    async def raise_unhandled_error() -> None:
        raise RuntimeError("sensitive internal detail")

    with TestClient(app, raise_server_exceptions=False) as client:
        response = client.get("/api/v1/test-unhandled")

    assert response.status_code == 500
    body = response.json()
    assert body["ok"] is False
    assert body["error"]["code"] == "internal.unhandled"
    assert body["error"]["message"] == "Internal error"
    assert "sensitive internal detail" not in response.text

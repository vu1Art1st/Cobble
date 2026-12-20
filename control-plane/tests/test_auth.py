"""BFF security-domain tests: setup/login, sessions, CSRF, Basic Auth, legal."""

from __future__ import annotations

import base64
from pathlib import Path

import pytest
from fastapi import FastAPI
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.auth.passwords import hash_password, validate_password, verify_password
from cobble.auth.service import AuthService
from cobble.settings import SettingsStore
from cobble.storage.auth import AuthRepository
from cobble.storage.database import SqliteDatabase

PASSWORD = "Cobble-Test-92x"
NEW_PASSWORD = "Cobble-New-73y"


@pytest.fixture
def secure_app(monkeypatch: pytest.MonkeyPatch, settings_store: SettingsStore) -> FastAPI:
    monkeypatch.delenv("COBBLE_AUTH_DISABLED", raising=False)
    return create_app(settings_store)


def _setup(client: TestClient, username: str = "admin", password: str = PASSWORD) -> dict[str, object]:
    response = client.post(
        "/api/v1/auth/init",
        json={"username": username, "password": password, "terms_accepted": True},
    )
    assert response.status_code == 200, response.text
    return response.json()


def _basic(username: str, password: str) -> dict[str, str]:
    token = base64.b64encode(f"{username}:{password}".encode()).decode()
    return {"Authorization": f"Basic {token}"}


def test_auth_default_enabled_and_gateway_protects_api_and_proxy(
    secure_app: FastAPI,
) -> None:
    app = secure_app
    with TestClient(app) as client:
        status = client.get("/api/v1/auth/status")
        assert status.status_code == 200
        body = status.json()
        assert body["initialized"] is False
        assert body["authenticated"] is False
        assert body["auth_disabled"] is False
        assert body["version"]
        assert body["build_id"]

        for path in ("/api/v1/cases", "/api/v1/agent/health", "/api/v1/workbench/state"):
            response = client.get(path)
            assert response.status_code == 401, path
            assert response.json()["error"]["code"] == "auth.unauthenticated"
            assert response.headers["x-request-id"].startswith("req_")

        # Static shell is reachable before login so the SPA can render the login page.
        shell = client.get("/")
        assert shell.status_code in {200, 404}

        # Public legal documents are readable before login.
        terms = client.get("/api/v1/legal/terms")
        assert terms.status_code == 200
        assert "使用条款" in terms.json()["markdown"]
        manifest = client.get("/api/v1/legal/manifest")
        assert manifest.status_code == 200
        assert manifest.json()["license"] == "AGPL-3.0"
        keys = {item["key"] for item in manifest.json()["documents"]}
        assert {"terms", "license", "notice", "third_party", "provenance", "brand"} <= keys


def test_setup_login_logout_and_duplicate_init(
    secure_app: FastAPI, settings_store: SettingsStore
) -> None:
    app = secure_app
    with TestClient(app) as client:
        # Terms must be accepted and the password must satisfy policy.
        no_terms = client.post(
            "/api/v1/auth/init", json={"username": "admin", "password": PASSWORD}
        )
        assert no_terms.status_code == 400
        assert no_terms.json()["error"]["code"] == "auth.terms_required"
        weak = client.post(
            "/api/v1/auth/init",
            json={"username": "admin", "password": "password", "terms_accepted": True},
        )
        assert weak.status_code == 400
        assert weak.json()["error"]["code"] == "auth.weak_password"

        result = _setup(client)
        assert result["authenticated"] is True
        assert result["username"] == "admin"
        assert result["csrf_token"]

        # The session cookie is HttpOnly/SameSite=Lax; plain HTTP is not Secure.
        cookies = client.cookies
        assert cookies.get("cobble_session")
        status = client.get("/api/v1/auth/status")
        assert status.json()["authenticated"] is True
        assert status.json()["initialized"] is True
        # A replayed init is refused.
        again = client.post(
            "/api/v1/auth/init",
            json={"username": "admin", "password": PASSWORD, "terms_accepted": True},
        )
        assert again.status_code == 409
        assert again.json()["error"]["code"] == "auth.already_initialized"

        # A protected API works with the session cookie.
        cases = client.get("/api/v1/cases")
        assert cases.status_code == 200

        # Logout revokes the server-side session and clears the cookie.
        logout = client.post(
            "/api/v1/auth/logout", headers={"X-CSRF-Token": str(result["csrf_token"])}
        )
        assert logout.status_code == 200
        assert client.get("/api/v1/cases").status_code == 401

        # Wrong password returns the uniform message; correct password works.
        bad = client.post("/api/v1/auth/login", json={"username": "admin", "password": "Wrong-Pass-1"})
        assert bad.status_code == 401
        assert bad.json()["error"]["code"] == "auth.invalid_credentials"
        assert bad.json()["error"]["message"] == "用户名或密码不正确"
        login = client.post("/api/v1/auth/login", json={"username": "admin", "password": PASSWORD})
        assert login.status_code == 200
        assert login.json()["authenticated"] is True
        assert client.get("/api/v1/cases").status_code == 200

    # No plaintext password is stored; the hash is scrypt with a per-user salt.
    database = SqliteDatabase.from_settings(settings_store.get_storage())
    with database.connect() as connection:
        row = connection.execute(
            "SELECT password_hash, password_salt, terms_accepted_at FROM auth_users"
        ).fetchone()
    assert row is not None
    assert PASSWORD not in str(row["password_hash"])
    assert len(str(row["password_hash"])) == 64
    assert len(str(row["password_salt"])) == 32
    assert int(row["terms_accepted_at"]) > 0


def test_cookie_flags_https_sets_secure(secure_app: FastAPI) -> None:
    app = secure_app
    with TestClient(app) as client:
        response = client.post(
            "/api/v1/auth/init",
            json={"username": "admin", "password": PASSWORD, "terms_accepted": True},
            headers={"x-forwarded-proto": "https"},
        )
        assert response.status_code == 200
        cookie = response.headers["set-cookie"]
        assert "cobble_session=" in cookie
        assert "HttpOnly" in cookie
        assert "SameSite=lax" in cookie
        assert "Secure" in cookie


def test_csrf_token_and_origin_are_required_for_writes(secure_app: FastAPI) -> None:
    app = secure_app
    with TestClient(app) as client:
        result = _setup(client)
        csrf = str(result["csrf_token"])
        payload = {"current_password": PASSWORD, "new_password": NEW_PASSWORD}
        without = client.post("/api/v1/auth/change-password", json=payload)
        assert without.status_code == 403
        assert without.json()["error"]["code"] == "auth.csrf_invalid"
        bad_origin = client.post(
            "/api/v1/auth/change-password",
            json=payload,
            headers={"X-CSRF-Token": csrf, "Origin": "http://evil.example"},
        )
        assert bad_origin.status_code == 403
        assert bad_origin.json()["error"]["code"] == "auth.origin_mismatch"
        good = client.post(
            "/api/v1/auth/change-password",
            json=payload,
            headers={"X-CSRF-Token": csrf, "Origin": "http://testserver"},
        )
        assert good.status_code == 200
        assert good.json()["csrf_token"] != csrf


def test_password_change_revokes_all_old_sessions(secure_app: FastAPI) -> None:
    app = secure_app
    with TestClient(app) as client_a, TestClient(app) as client_b:
        _setup(client_a)
        login = client_b.post("/api/v1/auth/login", json={"username": "admin", "password": PASSWORD})
        assert login.status_code == 200
        assert client_b.get("/api/v1/cases").status_code == 200
        csrf = client_a.get("/api/v1/auth/status").json()["csrf_token"]
        changed = client_a.post(
            "/api/v1/auth/change-password",
            json={"current_password": PASSWORD, "new_password": NEW_PASSWORD},
            headers={"X-CSRF-Token": csrf},
        )
        assert changed.status_code == 200
        # Client B's old session is revoked; client A holds the fresh session.
        assert client_b.get("/api/v1/cases").status_code == 401
        assert client_a.get("/api/v1/cases").status_code == 200
        # Old password no longer works, new password does.
        old_login = client_b.post("/api/v1/auth/login", json={"username": "admin", "password": PASSWORD})
        assert old_login.status_code == 401
        new_login = client_b.post(
            "/api/v1/auth/login", json={"username": "admin", "password": NEW_PASSWORD}
        )
        assert new_login.status_code == 200


def test_login_rate_limit_locks_after_repeated_failures(secure_app: FastAPI) -> None:
    app = secure_app
    with TestClient(app) as client:
        result = _setup(client)
        client.post("/api/v1/auth/logout", headers={"X-CSRF-Token": str(result["csrf_token"])})
        for _ in range(5):
            failed = client.post(
                "/api/v1/auth/login", json={"username": "admin", "password": "Wrong-Pass-1"}
            )
            assert failed.status_code == 401
        locked = client.post(
            "/api/v1/auth/login", json={"username": "admin", "password": PASSWORD}
        )
        assert locked.status_code == 429
        assert locked.json()["error"]["code"] == "auth.rate_limited"


def test_basic_auth_gateway_enable_challenge_disable(secure_app: FastAPI) -> None:
    app = secure_app
    with TestClient(app) as client:
        result = _setup(client)
        csrf = str(result["csrf_token"])
        # Enabling requires a strong password.
        weak = client.put(
            "/api/v1/auth/basic",
            json={"enabled": True, "username": "gate", "password": "short"},
            headers={"X-CSRF-Token": csrf},
        )
        assert weak.status_code == 400
        enabled = client.put(
            "/api/v1/auth/basic",
            json={"enabled": True, "username": "gate", "password": "Basic-Gate-55z"},
            headers={"X-CSRF-Token": csrf},
        )
        assert enabled.status_code == 200
        assert enabled.json()["enabled"] is True

        # Every path (static shell and API) now challenges without credentials.
        challenged = client.get("/api/v1/cases")
        assert challenged.status_code == 401
        assert "Basic" in challenged.headers["www-authenticate"]
        static_challenged = client.get("/")
        assert static_challenged.status_code == 401
        wrong = client.get("/api/v1/cases", headers=_basic("gate", "Wrong-Gate-55z"))
        assert wrong.status_code == 401
        ok = client.get("/api/v1/cases", headers=_basic("gate", "Basic-Gate-55z"))
        assert ok.status_code == 200
        # Basic Auth is additive to the session; writes still need CSRF.
        without_csrf = client.put(
            "/api/v1/auth/basic",
            json={"enabled": False},
            headers=_basic("gate", "Basic-Gate-55z"),
        )
        assert without_csrf.status_code == 403
        disabled = client.put(
            "/api/v1/auth/basic",
            json={"enabled": False, "username": "gate"},
            headers={**_basic("gate", "Basic-Gate-55z"), "X-CSRF-Token": csrf},
        )
        assert disabled.status_code == 200
        assert disabled.json()["enabled"] is False
        assert client.get("/api/v1/cases").status_code == 200


def test_auth_disabled_explicit_opt_out(
    monkeypatch: pytest.MonkeyPatch, settings_store: SettingsStore
) -> None:
    monkeypatch.setenv("COBBLE_AUTH_DISABLED", "1")
    app = create_app(settings_store)
    with TestClient(app) as client:
        status = client.get("/api/v1/auth/status").json()
        assert status["auth_disabled"] is True
        assert status["authenticated"] is True
        assert client.get("/api/v1/cases").status_code == 200


def test_idle_and_absolute_session_expiry(work_tmp_path: Path) -> None:
    database = SqliteDatabase(work_tmp_path / "auth.sqlite3", 2500)
    migration = (
        Path(__file__).resolve().parents[1] / "migrations" / "0032_auth.sql"
    ).read_text(encoding="utf-8")
    with database.connect() as connection:
        connection.executescript(migration)
    clock = [1_000_000.0]
    service = AuthService(
        AuthRepository(database),
        idle_seconds=60,
        absolute_seconds=120,
        now=lambda: clock[0],
    )
    result = service.setup(
        username="admin", password=PASSWORD, ip="127.0.0.1", user_agent="pytest"
    )
    assert service.authenticate(result.token) is not None
    # Sliding idle window: still valid after 50s.
    clock[0] += 50
    assert service.authenticate(result.token) is not None
    # Idle expiry after 61s without activity.
    clock[0] += 61
    assert service.authenticate(result.token) is None
    # Even with activity, the absolute TTL ends the session.
    second = service.login(
        username="admin", password=PASSWORD, ip="127.0.0.1", user_agent="pytest"
    )
    for _ in range(3):
        clock[0] += 25
        assert service.authenticate(second.token) is not None
    clock[0] += 60
    assert service.authenticate(second.token) is None


def test_password_hash_round_trip_and_policy() -> None:
    password_hash, salt, params = hash_password("Strong-Pass-99x")
    assert verify_password("Strong-Pass-99x", password_hash=password_hash, salt_hex=salt, params_json=params)
    assert not verify_password("wrong", password_hash=password_hash, salt_hex=salt, params_json=params)
    with pytest.raises(ValueError):
        validate_password("short1")
    with pytest.raises(ValueError):
        validate_password("alllowercase")
    validate_password("MixedCase123")


def test_auth_tables_migration_is_reversible(work_tmp_path: Path) -> None:
    database = SqliteDatabase(work_tmp_path / "m.sqlite3", 2500)
    migrations = Path(__file__).resolve().parents[1] / "migrations"
    up = (migrations / "0032_auth.sql").read_text(encoding="utf-8")
    down = (migrations / "0032_auth.down.sql").read_text(encoding="utf-8")
    with database.connect() as connection:
        connection.executescript(up)
        tables = {
            row[0]
            for row in connection.execute(
                "SELECT name FROM sqlite_master WHERE type='table' AND name LIKE 'auth_%'"
            )
        }
        assert tables == {
            "auth_users",
            "auth_sessions",
            "auth_login_attempts",
            "auth_gateway_config",
        }
        row = connection.execute("SELECT basic_enabled FROM auth_gateway_config").fetchone()
        assert row is not None and int(row[0]) == 0
        connection.executescript(down)
        remaining = connection.execute(
            "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name LIKE 'auth_%'"
        ).fetchone()
        assert remaining is not None and int(remaining[0]) == 0


def test_revoke_other_and_all_sessions(secure_app: FastAPI) -> None:
    app = secure_app
    with TestClient(app) as client_a, TestClient(app) as client_b, TestClient(app) as client_c:
        result = _setup(client_a)
        csrf_a = str(result["csrf_token"])
        login_b = client_b.post("/api/v1/auth/login", json={"username": "admin", "password": PASSWORD})
        login_c = client_c.post("/api/v1/auth/login", json={"username": "admin", "password": PASSWORD})
        assert login_b.status_code == 200 and login_c.status_code == 200

        # CSRF is required for the new write endpoints.
        missing = client_a.post("/api/v1/auth/sessions/revoke-others")
        assert missing.status_code == 403
        assert missing.json()["error"]["code"] == "auth.csrf_invalid"

        revoked = client_a.post(
            "/api/v1/auth/sessions/revoke-others", headers={"X-CSRF-Token": csrf_a}
        )
        assert revoked.status_code == 200
        assert client_a.get("/api/v1/auth/sessions").status_code == 200
        assert client_b.get("/api/v1/cases").status_code == 401
        assert client_c.get("/api/v1/cases").status_code == 401
        sessions = client_a.get("/api/v1/auth/sessions").json()["sessions"]
        assert sum(1 for item in sessions if item["current"] and not item["revoked"]) == 1

        all_gone = client_a.post(
            "/api/v1/auth/sessions/revoke-all", headers={"X-CSRF-Token": csrf_a}
        )
        assert all_gone.status_code == 200
        assert client_a.get("/api/v1/auth/status").json()["authenticated"] is False
        assert client_a.get("/api/v1/cases").status_code == 401


def test_oversized_api_request_is_rejected_before_routing(secure_app: FastAPI) -> None:
    with TestClient(secure_app) as client:
        result = _setup(client)
        csrf = str(result["csrf_token"])
        response = client.post(
            "/api/v1/auth/change-password",
            headers={
                "X-CSRF-Token": csrf,
                "Content-Length": str(200 * 1024 * 1024),
                "Content-Type": "application/json",
            },
            content=b"{}",
        )
        assert response.status_code == 413
        assert response.json()["error"]["code"] == "http.payload_too_large"

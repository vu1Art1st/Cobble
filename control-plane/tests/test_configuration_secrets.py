"""Phase 3B: the control plane keeps references, never credential values."""

from __future__ import annotations

import json
import sqlite3
from pathlib import Path
from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.core.secrets import CoreSecretClient
from cobble.settings import SettingsStore
from cobble.storage.database import SqliteDatabase
from legacy_seed import seed_mcp_server

API_KEY = "super-secret-key-value"
MCP_TOKEN = "mcp-bearer-token-value"
ROTATED_KEY = "rotated-secret-key-value"


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def _create_model(client: TestClient, api_key: str) -> dict[str, object]:
    response = client.post(
        "/api/v1/workbench/model-profiles",
        headers=_headers(),
        json={
            "name": "Secret model",
            "provider": "openai-compatible",
            "base_url": "http://127.0.0.1:9/v1",
            "model": "mock-model",
            "api_key": api_key,
        },
    )
    assert response.status_code == 201, response.text
    return dict(response.json())


def _database_dump(database: SqliteDatabase) -> str:
    """Every text column a credential could hide in, as one searchable string."""

    dump: list[str] = []
    with database.connect() as connection:
        for table in ("configuration_resources", "configuration_versions"):
            rows = connection.execute(f"SELECT * FROM {table}").fetchall()
            for row in rows:
                dump.extend(str(value) for value in tuple(row))
        audit = connection.execute("SELECT payload_json FROM configuration_audit_events").fetchall()
        dump.extend(str(row["payload_json"]) for row in audit)
    return "\n".join(dump)


def test_secret_values_never_reach_the_control_plane_database(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        created = _create_model(client, API_KEY)
        assert created["credential_configured"] is True
        assert created["credential_hint"] == API_KEY[-4:]
        assert API_KEY not in json.dumps(created)

        database: SqliteDatabase = app.state.database
        dump = _database_dump(database)
        assert API_KEY not in dump, "the api key reached the control-plane database"
        assert "api_key" in dump, "the reference itself should be stored"

        # Core holds it, and only core hands it back.
        core = CoreSecretClient.from_environment()
        reference = _api_key_reference(app, str(created["id"]))
        assert core.get_secret(reference["name"]) == API_KEY
        assert reference["hint"] == API_KEY[-4:]

        # The API never returns the value, on any read path.
        for path in (
            f"/api/v1/workbench/model-profiles/{created['id']}",
            "/api/v1/workbench/model-profiles",
        ):
            assert API_KEY not in client.get(path).text


def _insert_legacy_version(
    connection: sqlite3.Connection, resource_id: str, *, revision: int
) -> None:
    """Insert a version row the way a pre-3B build wrote it: plaintext, no refs."""

    connection.execute(
        """
        INSERT INTO configuration_versions (
            id, resource_id, schema_version, kind, revision, config_json,
            secret_json, validation_json, created_at
        )
        SELECT 'cfgv_legacy', id, '1.0', kind, ?, config_json, ?, '{}', created_at
        FROM configuration_resources WHERE id = ?
        """,
        (revision, json.dumps({"api_key": API_KEY}), resource_id),
    )


def _api_key_reference(app: object, resource_id: str) -> dict[str, object]:
    database: SqliteDatabase = app.state.database  # type: ignore[attr-defined]
    with database.connect() as connection:
        row = connection.execute(
            "SELECT secret_refs_json FROM configuration_resources WHERE id = ?",
            (resource_id,),
        ).fetchone()
    return dict(json.loads(str(row["secret_refs_json"]))["api_key"])


def test_probes_receive_resolved_secrets_but_store_none(
    settings_store: SettingsStore,
) -> None:
    """A probe is handed the value for one call; the database still has none."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        created = _create_model(client, API_KEY)
        service = app.state.configuration_service
        record = service.get(str(created["id"]))
        resolved = service.with_resolved_secrets(record)
        assert resolved.secrets == {"api_key": API_KEY}
        # The stored record is untouched: resolution returns a copy.
        assert service.get(str(created["id"])).secrets == {}
        assert API_KEY not in _database_dump(app.state.database)


def test_rollback_restores_the_earlier_credential(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    core = CoreSecretClient.from_environment()
    with TestClient(app) as client:
        created = _create_model(client, API_KEY)
        resource_id = str(created["id"])
        reference = _api_key_reference(app, resource_id)

        updated = client.patch(
            f"/api/v1/workbench/model-profiles/{resource_id}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"api_key": ROTATED_KEY},
        )
        assert updated.status_code == 200, updated.text
        assert core.get_secret(str(reference["name"])) == ROTATED_KEY

        rolled = client.post(
            f"/api/v1/workbench/model-profiles/{resource_id}/rollback",
            headers={**_headers(), "If-Match": '"2"'},
            json={"revision": 1},
        )
        assert rolled.status_code == 200, rolled.text
        # Both the reference and the core value go back to the first credential.
        assert core.get_secret(str(reference["name"])) == API_KEY
        assert _api_key_reference(app, resource_id)["version"] == 1
        assert ROTATED_KEY not in _database_dump(app.state.database)


def test_mcp_response_lists_header_names_without_values(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        seeded = seed_mcp_server(
            client,
            name="Secret MCP",
            url="http://127.0.0.1:9/mcp",
            headers={"Authorization": MCP_TOKEN},
            env={"TOKEN": MCP_TOKEN},
        )
        # Legacy write API is gone; the retained read path still reports only
        # secret names, never values.
        gone = client.post(
            "/api/v1/workbench/mcp-servers",
            headers=_headers(),
            json={"name": "x", "transport": "http", "url": "http://127.0.0.1:9/mcp"},
        )
        assert gone.status_code == 410
        response = client.get(f"/api/v1/workbench/mcp-servers/{seeded['id']}")
        assert response.status_code == 200, response.text
        body = response.json()
        assert body["header_names"] == ["Authorization"]
        assert body["environment_key_names"] == ["TOKEN"]
        assert MCP_TOKEN not in response.text
        assert MCP_TOKEN not in _database_dump(app.state.database)


def test_legacy_plaintext_secrets_are_migrated_and_purged(
    settings_store: SettingsStore,
) -> None:
    """A database written before 3B is moved into core; the columns are emptied."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        created = _create_model(client, API_KEY)
        resource_id = str(created["id"])
        database: SqliteDatabase = app.state.database

        # Rewrite the row the way the pre-3B code stored it.
        with database.transaction() as connection:
            connection.execute(
                "UPDATE configuration_resources SET secret_json = ?, secret_refs_json = '{}'"
                " WHERE id = ?",
                (json.dumps({"api_key": API_KEY}), resource_id),
            )
            _insert_legacy_version(connection, resource_id, revision=2)
        assert app.state.configuration_service.plaintext_secret_state() == {
            "resources_with_plaintext": 1,
            "versions_with_plaintext": 1,
        }

        report = app.state.configuration_service.migrate_plaintext_secrets()
        assert report["resources"] == 1
        assert report["leaves"] >= 1
        assert app.state.configuration_service.plaintext_secret_state() == {
            "resources_with_plaintext": 0,
            "versions_with_plaintext": 0,
        }
        assert API_KEY not in _database_dump(database)

        # The credential survived the move and is still usable.
        reference = _api_key_reference(app, resource_id)
        assert CoreSecretClient.from_environment().get_secret(str(reference["name"])) == API_KEY
        assert app.state.configuration_service.resolve_secrets(
            app.state.configuration_service.get(resource_id)
        ) == {"api_key": API_KEY}


def test_plaintext_restore_is_the_down_path(settings_store: SettingsStore) -> None:
    """The cleanup step can be reversed for a build without the core store."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        created = _create_model(client, API_KEY)
        resource_id = str(created["id"])
        database: SqliteDatabase = app.state.database

        report = app.state.configuration_service.restore_plaintext_secrets()
        assert report["resources"] == 1
        with database.connect() as connection:
            row = connection.execute(
                "SELECT secret_json FROM configuration_resources WHERE id = ?",
                (resource_id,),
            ).fetchone()
        assert json.loads(str(row["secret_json"])) == {"api_key": API_KEY}


def test_migration_state_and_audit_never_hold_a_value(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        _create_model(client, API_KEY)
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            state = connection.execute("SELECT * FROM secret_plaintext_migrations").fetchall()
        assert state, "the migration should record its own state"
        assert API_KEY not in json.dumps([dict(row) for row in state])


def test_migration_rewrites_immutable_version_rows(settings_store: SettingsStore) -> None:
    """Version rows are append-only, so the migration restores their trigger."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        created = _create_model(client, API_KEY)
        database: SqliteDatabase = app.state.database
        with database.transaction() as connection:
            _insert_legacy_version(connection, str(created["id"]), revision=2)
        app.state.configuration_service.migrate_plaintext_secrets()

        with database.connect() as connection:
            triggers = connection.execute(
                "SELECT name FROM sqlite_master WHERE type = 'trigger'"
                " AND name = 'configuration_versions_reject_update'"
            ).fetchall()
        assert len(triggers) == 1, "the immutability trigger must be back"
        with pytest.raises(sqlite3.IntegrityError), database.transaction() as connection:
            connection.execute("UPDATE configuration_versions SET revision = 99")


def test_core_secret_is_named_per_resource_and_leaf(
    settings_store: SettingsStore, work_tmp_path: Path
) -> None:
    app = create_app(settings_store)
    core = CoreSecretClient.from_environment()
    with TestClient(app) as client:
        first = _create_model(client, API_KEY)
        second = _create_model(client, "another-secret-value")
        first_ref = _api_key_reference(app, str(first["id"]))
        second_ref = _api_key_reference(app, str(second["id"]))

        assert first_ref["name"] != second_ref["name"]
        assert str(first_ref["name"]).startswith("configuration.")
        assert str(first_ref["name"]).endswith(".api_key")
        assert core.get_secret(str(first_ref["name"])) == API_KEY
        assert core.get_secret(str(second_ref["name"])) == "another-secret-value"

        # The two resources are separate secrets with independent versions.
        _, listed = core.list_secrets()
        names = {entry.name for entry in listed}
        assert {str(first_ref["name"]), str(second_ref["name"])} <= names
        assert core.references(str(first_ref["name"])) == (f"configuration:{first['id']}",)


def test_delete_releases_the_secret_reference_and_removes_the_row(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    core = CoreSecretClient.from_environment()
    with TestClient(app) as client:
        created = _create_model(client, API_KEY)
        resource_id = str(created["id"])
        name = str(_api_key_reference(app, resource_id)["name"])
        assert core.references(name) == (f"configuration:{resource_id}",)

        deleted = client.delete(
            f"/api/v1/workbench/model-profiles/{resource_id}",
            headers={**_headers(), "If-Match": '"1"'},
        )
        assert deleted.status_code == 204, deleted.text
        assert client.get(f"/api/v1/workbench/model-profiles/{resource_id}").status_code == 404

        # The configuration stopped owning the secret, so core may now delete it.
        assert core.references(name) == ()
        core.delete_secret(name)
        assert name not in {entry.name for entry in core.list_secrets()[1]}

        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            versions = connection.execute(
                "SELECT count(*) AS n FROM configuration_versions WHERE resource_id = ?",
                (resource_id,),
            ).fetchone()
        assert int(versions["n"]) == 0, "version rows cascade with the resource"


def test_delete_requires_a_matching_revision(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        created = _create_model(client, API_KEY)
        resource_id = str(created["id"])
        client.patch(
            f"/api/v1/workbench/model-profiles/{resource_id}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"max_tokens": 2048},
        )

        # The idempotency key is present; only If-Match is missing.
        without_header = client.delete(
            f"/api/v1/workbench/model-profiles/{resource_id}", headers=_headers()
        )
        stale = client.delete(
            f"/api/v1/workbench/model-profiles/{resource_id}",
            headers={**_headers(), "If-Match": '"1"'},
        )
        current = client.delete(
            f"/api/v1/workbench/model-profiles/{resource_id}",
            headers={**_headers(), "If-Match": '"2"'},
        )

    assert without_header.status_code == 400
    assert without_header.json()["error"]["code"] == "resource.if_match_required"
    assert stale.status_code == 409
    assert stale.json()["error"]["code"] == "resource.revision_conflict"
    assert current.status_code == 204


def test_delete_is_refused_while_a_project_defaults_to_it(
    settings_store: SettingsStore,
) -> None:
    """A project must never be left pointing at a configuration that is gone."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        created = _create_model(client, API_KEY)
        resource_id = str(created["id"])
        project = client.post(
            "/api/v1/workbench/projects",
            headers=_headers(),
            json={"name": "Delete guard", "default_model_id": resource_id},
        )
        assert project.status_code == 201, project.text

        refused = client.delete(
            f"/api/v1/workbench/model-profiles/{resource_id}",
            headers={**_headers(), "If-Match": '"1"'},
        )
        assert refused.status_code == 409
        assert refused.json()["error"]["code"] == "configuration.in_use"
        assert "Delete guard" in refused.json()["error"]["message"]

        # Detach the project, then the delete succeeds.
        detached = client.patch(
            f"/api/v1/workbench/projects/{project.json()['id']}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"default_model_id": ""},
        )
        assert detached.status_code == 200, detached.text
        assert (
            client.delete(
                f"/api/v1/workbench/model-profiles/{resource_id}",
                headers={**_headers(), "If-Match": '"1"'},
            ).status_code
            == 204
        )


def test_delete_records_an_event_without_a_secret_value(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        created = _create_model(client, API_KEY)
        client.delete(
            f"/api/v1/workbench/model-profiles/{created['id']}",
            headers={**_headers(), "If-Match": '"1"'},
        )
        events = app.state.workbench_event_log.list_after(scope_kind="global", after_seq=0)

    deleted = [event for event in events if event.event_type == "config.deleted"]
    assert len(deleted) == 1
    assert deleted[0].subject_id == created["id"]
    assert deleted[0].payload["revision"] == 1
    assert API_KEY not in json.dumps(deleted[0].payload)

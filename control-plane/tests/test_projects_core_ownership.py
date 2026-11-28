"""Phase 3A: Cobble core owns Project/Challenge; the BFF only keeps a projection."""

from pathlib import Path
from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.components.projects import ProjectChallengeService
from cobble.core.client import CoreProjectChallengeClient
from cobble.settings import SettingsStore


def _project(client: TestClient, name: str) -> dict[str, object]:
    response = client.post(
        "/api/v1/workbench/projects",
        headers={"Idempotency-Key": uuid4().hex},
        json={"name": name, "description": "Local contest", "environment": "production"},
    )
    assert response.status_code == 201
    return response.json()


def _challenge(client: TestClient, project_id: str) -> dict[str, object]:
    response = client.post(
        "/api/v1/workbench/challenges",
        headers={"Idempotency-Key": uuid4().hex},
        json={
            "project_id": project_id,
            "source": "local",
            "title": "PCAP",
            "category": "forensics",
            "description": "Analyze the capture",
            "flag_format": "flag{...}",
            "submission_policy": {"manual_confirmation": True},
        },
    )
    assert response.status_code == 201
    return response.json()


def test_core_is_the_fact_source_and_the_projection_is_disposable(
    settings_store: SettingsStore,
    core_binary: Path,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        project = _project(client, "Authoritative")
        challenge = _challenge(client, str(project["id"]))

        # Core minted the identities and holds the facts.
        core = CoreProjectChallengeClient.from_environment()
        export = core.export("production")
        projects = export["projects"]
        challenges = export["challenges"]
        assert isinstance(projects, list) and isinstance(challenges, list)
        assert [item["id"] for item in projects] == [project["id"]]  # type: ignore[index]
        assert [item["id"] for item in challenges] == [challenge["id"]]  # type: ignore[index]
        assert projects[0]["source_hash"] == project["source_hash"]  # type: ignore[index]

        service = app.state.project_challenge_service
        assert isinstance(service, ProjectChallengeService)

        # Damage the local read projection only; core is untouched.
        database = app.state.database
        with database.transaction() as connection:
            connection.execute("DELETE FROM challenges")
            connection.execute("UPDATE projects SET name = 'tampered', revision = 99")

        damaged = client.get(f"/api/v1/workbench/projects/{project['id']}")
        assert damaged.json()["name"] == "tampered"

        counts = service.rebuild_projection("production")
        assert counts == {"projects": 1, "challenges": 1}

        restored = client.get(f"/api/v1/workbench/projects/{project['id']}").json()
        assert restored["name"] == "Authoritative"
        assert restored["revision"] == project["revision"]
        rebuilt = client.get(f"/api/v1/workbench/challenges/{challenge['id']}").json()
        assert rebuilt["title"] == "PCAP"
        assert rebuilt["revision"] == challenge["revision"]


def test_bff_writes_are_refused_when_core_rejects_them(
    settings_store: SettingsStore,
    core_binary: Path,
) -> None:
    """A stale If-Match is decided by core, not by the local projection."""

    app = create_app(settings_store)
    with TestClient(app) as client:
        project = _project(client, "Contested")
        updated = client.patch(
            f"/api/v1/workbench/projects/{project['id']}",
            headers={"Idempotency-Key": uuid4().hex, "If-Match": '"1"'},
            json={"name": "Contested v2"},
        )
        assert updated.status_code == 200
        assert updated.json()["revision"] == 2

        stale = client.patch(
            f"/api/v1/workbench/projects/{project['id']}",
            headers={"Idempotency-Key": uuid4().hex, "If-Match": '"1"'},
            json={"name": "Stale write"},
        )
        assert stale.status_code == 409
        assert stale.json()["error"]["code"] == "resource.revision_conflict"

        current = client.get(f"/api/v1/workbench/projects/{project['id']}").json()
        assert current["name"] == "Contested v2"
        assert current["revision"] == 2

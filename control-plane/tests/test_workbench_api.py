from pathlib import Path

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore


def _create_case_task(
    client: TestClient,
    *,
    name: str,
    environment: str = "production",
) -> tuple[str, str]:
    case = client.post(
        "/api/v1/cases",
        json={
            "name": name,
            "scope": "Local CTF only",
            "environment": environment,
        },
    ).json()
    task = client.post(
        f"/api/v1/cases/{case['id']}/tasks",
        json={"goal": f"Analyze {name}"},
    ).json()
    return str(case["id"]), str(task["id"])


def test_workbench_dashboard_tasks_and_challenges(
    settings_store: SettingsStore, core_binary: Path
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        case_id, task_id = _create_case_task(client, name="PCAP one")
        dashboard = client.get("/api/v1/workbench/dashboard")
        tasks = client.get("/api/v1/workbench/tasks")
        sessions = client.get("/api/v1/workbench/sessions")
        challenges = client.get("/api/v1/workbench/challenges")

    assert dashboard.status_code == 200
    assert dashboard.json()["case_count"] == 1
    assert dashboard.json()["task_count"] == 1
    assert dashboard.json()["environment"] == "production"

    assert tasks.status_code == 200
    assert tasks.json()["items"] == [
        {
            "id": task_id,
            "case_id": case_id,
            "project_id": "prj_legacy_production",
            "challenge_id": "chal_legacy_" + case_id.removeprefix("case_"),
            "goal": "Analyze PCAP one",
            "status": "created",
            "created_at": tasks.json()["items"][0]["created_at"],
            "updated_at": tasks.json()["items"][0]["updated_at"],
        }
    ]
    assert tasks.json()["next_cursor"] is None
    assert tasks.json()["has_more"] is False

    assert sessions.status_code == 200
    assert sessions.json()["items"] == []
    assert challenges.status_code == 200
    assert challenges.json()["items"][0]["challenge_id"].startswith("chal_legacy_")
    assert challenges.json()["items"][0]["project_id"] == "prj_legacy_production"
    assert challenges.json()["items"][0]["source"] == "legacy_case_projection"


def test_workbench_pagination_and_environment_isolation(
    core_binary: Path,
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        production_case, _ = _create_case_task(client, name="Production")
        second_production_case, _ = _create_case_task(client, name="Production two")
        _create_case_task(client, name="Fixture", environment="test")

        first = client.get("/api/v1/workbench/cases", params={"limit": 1})
        second = client.get(
            "/api/v1/workbench/cases",
            params={"limit": 1, "cursor": first.json()["next_cursor"]},
        )
        test_scope = client.get(
            "/api/v1/workbench/cases",
            params={"environment": "test"},
        )
        production_dashboard = client.get("/api/v1/workbench/dashboard")
        test_dashboard = client.get(
            "/api/v1/workbench/dashboard",
            params={"environment": "test"},
        )

    assert first.status_code == 200
    assert len(first.json()["items"]) == 1
    assert first.json()["has_more"] is True
    assert second.status_code == 200
    assert len(second.json()["items"]) == 1
    assert {item["id"] for item in first.json()["items"] + second.json()["items"]} == {
        production_case,
        second_production_case,
    }
    assert [item["name"] for item in test_scope.json()["items"]] == ["Fixture"]
    assert production_dashboard.json()["case_count"] == 2
    assert test_dashboard.json()["case_count"] == 1
    assert first.json()["items"][0]["id"] != second.json()["items"][0]["id"]

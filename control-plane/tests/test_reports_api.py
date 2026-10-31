from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore


def _create_report_inputs(client: TestClient) -> tuple[str, str, str]:
    model = client.post(
        "/api/v1/workbench/model-profiles",
        json={
            "name": "Reporter model",
            "provider": "openai-compatible",
            "base_url": "https://model.invalid/v1",
            "model": "mock-model",
            "max_tokens": 4096,
        },
    ).json()
    agent = client.post(
        "/api/v1/workbench/agent-profiles",
        json={
            "name": "Reporter",
            "role": "reporter",
            "system_prompt": "Write a grounded report from evidence IDs.",
            "model_profile_id": model["id"],
            "tool_allowlist": [],
            "budget_tokens": 20000,
            "timeout_seconds": 300,
            "max_concurrency": 1,
            "max_children": 0,
            "permission_mode": "read_only",
        },
    ).json()
    case = client.post(
        "/api/v1/cases",
        json={"name": "Report case", "scope": "Local only"},
    ).json()
    task = client.post(
        f"/api/v1/cases/{case['id']}/tasks",
        json={"goal": "Produce a report"},
    ).json()
    return str(case["id"]), str(task["id"]), str(agent["id"])


def test_report_generates_persistent_markdown_artifact(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        case_id, task_id, agent_id = _create_report_inputs(client)
        created = client.post(
            "/api/v1/workbench/reports",
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "Grounded report",
                "evidence_ids": [],
            },
        )
        report_id = created.json()["id"]
        fetched = client.get(f"/api/v1/workbench/reports/{report_id}")
        content = client.get(f"/api/v1/workbench/reports/{report_id}/content")
        revisions = client.get(f"/api/v1/workbench/reports/{report_id}/revisions")

    assert created.status_code == 202
    assert created.json()["status"] == "completed"
    assert created.json()["version"] == 1
    assert created.json()["artifact_id"].startswith("art_")
    assert fetched.status_code == 200
    assert fetched.json()["artifact_id"] == created.json()["artifact_id"]
    assert content.status_code == 200
    assert content.headers["content-type"].startswith("text/markdown")
    assert "# Grounded report" in content.text
    assert len(content.text.strip()) > 0
    assert revisions.status_code == 200
    assert revisions.json()["items"][0]["version"] == 1


def test_report_rejects_executable_agent_and_preserves_existing_report(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        case_id, task_id, agent_id = _create_report_inputs(client)
        created = client.post(
            "/api/v1/workbench/reports",
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "Stable report",
                "evidence_ids": [],
            },
        ).json()
        updated_agent = client.patch(
            f"/api/v1/workbench/agent-profiles/{agent_id}",
            headers={"If-Match": '"1"'},
            json={"permission_mode": "executable"},
        )
        retry = client.post(f"/api/v1/workbench/reports/{created['id']}/retry")
        current = client.get(f"/api/v1/workbench/reports/{created['id']}").json()

    assert updated_agent.status_code == 200
    assert retry.status_code == 400
    assert retry.json()["error"]["code"] == "report.agent_invalid"
    assert current["status"] == "completed"
    assert current["artifact_id"] == created["artifact_id"]
    assert current["version"] == 1

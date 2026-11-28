import base64
import json
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore


def _key() -> str:
    return uuid4().hex


def _headers(key: str | None = None) -> dict[str, str]:
    return {"Idempotency-Key": key or _key()}


def _project(client: TestClient, name: str = "Contest") -> dict[str, object]:
    response = client.post(
        "/api/v1/workbench/projects",
        headers=_headers(),
        json={"name": name, "description": "Local contest", "environment": "production"},
    )
    assert response.status_code == 201
    return response.json()


def _challenge(client: TestClient, project_id: str, title: str = "PCAP") -> dict[str, object]:
    response = client.post(
        "/api/v1/workbench/challenges",
        headers=_headers(),
        json={
            "project_id": project_id,
            "source": "local",
            "external_id": f"local-{title}",
            "title": title,
            "category": "forensics",
            "description": "Analyze the capture",
            "flag_format": "flag{...}",
            "submission_policy": {"manual_confirmation": True},
        },
    )
    assert response.status_code == 201
    return response.json()


def test_project_challenge_case_scope_and_patch(
    settings_store: SettingsStore, core_binary: Path
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        project = _project(client)
        challenge = _challenge(client, str(project["id"]))
        case = client.post(
            "/api/v1/cases",
            json={
                "name": "PCAP analysis",
                "scope": "capture only",
                "environment": "production",
                "project_id": project["id"],
                "challenge_id": challenge["id"],
            },
        )
        listed = client.get(
            "/api/v1/workbench/challenges",
            params={"project_id": project["id"]},
        )
        patched = client.patch(
            f"/api/v1/workbench/challenges/{challenge['id']}",
            headers={**_headers(), "If-Match": '"1"'},
            json={"status": "active", "score": 500},
        )
        mismatch_project = _project(client, "Other")
        mismatch = client.post(
            "/api/v1/cases",
            json={
                "name": "Invalid scope",
                "scope": "cross project",
                "project_id": mismatch_project["id"],
                "challenge_id": challenge["id"],
            },
        )

    assert case.status_code == 201
    assert case.json()["project_id"] == project["id"]
    assert case.json()["challenge_id"] == challenge["id"]
    assert listed.status_code == 200
    assert listed.json()["items"][0]["id"] == challenge["id"]
    assert listed.json()["items"][0]["source"] == "local"
    assert patched.status_code == 200
    assert patched.json()["revision"] == 2
    assert patched.json()["score"] == 500
    assert mismatch.status_code == 400
    assert mismatch.json()["error"]["code"] == "case.scope_mismatch"


def test_import_bundle_attachment_path_and_idempotent_replay(
    settings_store: SettingsStore, core_binary: Path
) -> None:
    app = create_app(settings_store)
    body = {
        "project_id": "",
        "case_name": "Imported PCAP",
        "source_id": "bundle-1",
        "title": "Imported challenge",
        "category": "forensics",
        "description": "Bundle import",
        "files": [
            {
                "filename": "capture.pcap",
                "mime_type": "application/vnd.tcpdump.pcap",
                "content_base64": base64.b64encode(b"pcap-bytes").decode(),
            }
        ],
    }
    with TestClient(app) as client:
        project = _project(client)
        body["project_id"] = project["id"]
        key = _key()
        first = client.post(
            "/api/v1/workbench/challenges/import-bundle", headers=_headers(key), json=body
        )
        replay = client.post(
            "/api/v1/workbench/challenges/import-bundle", headers=_headers(key), json=body
        )
        attachment_id = first.json()["attachment_ids"][0]
        attachments = client.get(
            f"/api/v1/workbench/challenges/{first.json()['challenge']['id']}/attachments"
        )
        traversal = client.post(
            "/api/v1/workbench/challenges/import-bundle",
            headers=_headers(),
            json={
                **body,
                "source_id": "bundle-traversal",
                "files": [
                    {
                        "filename": "../escape",
                        "mime_type": "text/plain",
                        "content_base64": base64.b64encode(b"x").decode(),
                    }
                ],
            },
        )
        with app.state.database.connect() as connection:
            challenge_count = connection.execute(
                "SELECT COUNT(*) FROM challenges WHERE source_id = 'bundle-1'"
            ).fetchone()[0]

    assert first.status_code == 202
    assert replay.status_code == 202
    assert replay.headers["idempotency-replayed"] == "true"
    assert replay.json() == first.json()
    assert challenge_count == 1
    assert attachments.status_code == 200
    assert attachments.json()["items"][0]["artifact_id"] == attachment_id
    assert attachments.json()["items"][0]["filename"] == "capture.pcap"
    assert traversal.status_code == 400
    assert traversal.json()["error"]["code"] == "challenge.attachment_filename_invalid"


def test_idempotency_required_conflict_concurrency_and_restart(
    settings_store: SettingsStore, core_binary: Path
) -> None:
    app = create_app(settings_store)
    body = {"name": "Stable project", "description": "", "environment": "production"}
    with TestClient(app) as client:
        missing = client.post("/api/v1/workbench/projects", json=body)
        key = _key()
        first = client.post("/api/v1/workbench/projects", headers=_headers(key), json=body)
        replay = client.post("/api/v1/workbench/projects", headers=_headers(key), json=body)
        conflict = client.post(
            "/api/v1/workbench/projects",
            headers=_headers(key),
            json={**body, "name": "Different project"},
        )
        concurrent_key = _key()
        concurrent_body = {**body, "name": "Concurrent project"}

        def create() -> tuple[int, dict[str, object]]:
            response = client.post(
                "/api/v1/workbench/projects",
                headers=_headers(concurrent_key),
                json=concurrent_body,
            )
            return response.status_code, response.json()

        with ThreadPoolExecutor(max_workers=6) as executor:
            results = list(executor.map(lambda _: create(), range(6)))

    assert missing.status_code == 400
    assert missing.json()["error"]["code"] == "idempotency.key_required"
    assert first.status_code == 201
    assert replay.status_code == 201
    assert replay.headers["idempotency-replayed"] == "true"
    assert replay.json()["id"] == first.json()["id"]
    assert conflict.status_code == 409
    assert conflict.json()["error"]["code"] == "idempotency.key_conflict"
    assert {status for status, _ in results} == {201}
    assert len({payload["id"] for _, payload in results}) == 1

    restarted = create_app(settings_store)
    with TestClient(restarted) as second_client:
        restarted_replay = second_client.post(
            "/api/v1/workbench/projects", headers=_headers(key), json=body
        )
    assert restarted_replay.status_code == 201
    assert restarted_replay.json()["id"] == first.json()["id"]


def test_events_are_scoped_replayable_and_survive_restart(
    settings_store: SettingsStore, core_binary: Path
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        first_project = _project(client, "Project A")
        second_project = _project(client, "Project B")
        event_log = app.state.workbench_event_log
        first_events = event_log.list_after(
            scope_kind="project", project_id=str(first_project["id"]), after_seq=0
        )
        second_events = event_log.list_after(
            scope_kind="project", project_id=str(second_project["id"]), after_seq=0
        )
        epoch = event_log.current_epoch()
        first_event = first_events[0]
        with client.stream(
            "GET",
            "/api/v1/workbench/events",
            params={"scope": "project", "project_id": first_project["id"]},
            headers={"Last-Event-ID": f"{epoch}:{first_event.seq - 1}"},
        ) as response:
            lines = []
            for line in response.iter_lines():
                lines.append(line)
                if line.startswith("data:"):
                    break
        sse_payload = json.loads(
            next(line[5:].strip() for line in lines if line.startswith("data:"))
        )

    restarted = create_app(settings_store)
    with TestClient(restarted):
        restarted_log = restarted.state.workbench_event_log
        persisted = restarted_log.list_after(
            scope_kind="project", project_id=str(first_project["id"]), after_seq=0
        )

    assert first_events
    assert second_events
    assert all(event.project_id == first_project["id"] for event in first_events)
    assert all(event.project_id == second_project["id"] for event in second_events)
    assert sse_payload["type"] == "project.created"
    assert restarted_log.current_epoch() == epoch
    assert [event.id for event in persisted] == [event.id for event in first_events]


def test_idempotency_scope_retention_and_expiry(
    settings_store: SettingsStore, core_binary: Path
) -> None:
    app = create_app(settings_store)
    key = _key()
    body = {"name": "Scoped project", "description": "", "environment": "production"}
    with TestClient(app) as client:
        first = client.post(
            "/api/v1/workbench/projects",
            headers={**_headers(key), "X-Principal": "alice"},
            json=body,
        )
        second_principal = client.post(
            "/api/v1/workbench/projects",
            headers={**_headers(key), "X-Principal": "bob"},
            json=body,
        )
        with app.state.database.connect() as connection:
            record = connection.execute(
                "SELECT created_at, expires_at FROM idempotency_records "
                "WHERE principal = 'alice' AND idempotency_key = ?",
                (key,),
            ).fetchone()
            connection.execute(
                "UPDATE idempotency_records SET expires_at = '2000-01-01T00:00:00Z' "
                "WHERE principal = 'alice' AND idempotency_key = ?",
                (key,),
            )
        app.state.idempotency_service.purge_expired()
        expired_reuse = client.post(
            "/api/v1/workbench/projects",
            headers={**_headers(key), "X-Principal": "alice"},
            json={**body, "name": "Expired key reused"},
        )

    assert first.status_code == 201
    assert second_principal.status_code == 201
    assert second_principal.json()["id"] != first.json()["id"]
    assert record is not None
    assert record["expires_at"] > record["created_at"]
    assert expired_reuse.status_code == 201
    assert expired_reuse.json()["id"] not in {first.json()["id"], second_principal.json()["id"]}

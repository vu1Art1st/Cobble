"""Phase 5 2C: cursor-paginated dual-graph reads."""

from __future__ import annotations

from pathlib import Path
from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def _seed(client: TestClient) -> str:
    project = client.post(
        "/api/v1/workbench/projects",
        headers=_headers(),
        json={"name": "Paging", "description": "d", "environment": "production"},
    ).json()
    challenge = client.post(
        "/api/v1/workbench/challenges",
        headers=_headers(),
        json={
            "project_id": project["id"],
            "source": "local",
            "title": "Paging challenge",
            "category": "misc",
            "description": "Reach the goal",
            "flag_format": "flag{...}",
            "submission_policy": {},
        },
    ).json()
    challenge_id = str(challenge["id"])
    for index in range(5):
        response = client.post(
            "/api/v1/workbench/hints",
            headers=_headers(),
            json={"challenge_id": challenge_id, "content": f"hint {index}"},
        )
        assert response.status_code == 201, response.text
    return challenge_id


def test_graph_limit_and_cursor_reassemble_the_full_snapshot(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        challenge_id = _seed(client)
        full = client.get(
            "/api/v1/workbench/graph",
            params={"challenge_id": challenge_id, "environment": "production"},
        )
        assert full.status_code == 200, full.text
        full_body = full.json()
        assert full_body["has_more"] is False
        assert full_body.get("next_cursor") in (None, "")
        assert len([n for n in full_body["nodes"] if n["kind"] == "hint"]) == 5

        collected = {"nodes": [], "edges": [], "assets": [], "anchors": []}
        cursor: str | None = None
        pages = 0
        while True:
            params: dict[str, object] = {"challenge_id": challenge_id, "limit": 2}
            if cursor is not None:
                params["cursor"] = cursor
            page = client.get("/api/v1/workbench/graph", params=params)
            assert page.status_code == 200, page.text
            body = page.json()
            assert body["revision"] == full_body["revision"]
            for key in collected:
                collected[key].extend(body[key])
            pages += 1
            if not body["has_more"]:
                assert body.get("next_cursor") in (None, "")
                break
            cursor = body["next_cursor"]
            assert cursor
            assert pages < 20
        assert pages >= 3
        for key in collected:
            assert collected[key] == full_body[key], key

        # Reading pages must not mutate the graph revision.
        after = client.get(
            "/api/v1/workbench/graph",
            params={"challenge_id": challenge_id, "environment": "production"},
        )
        assert after.json()["revision"] == full_body["revision"]


def test_graph_paging_rejects_bad_and_stale_cursors_and_limit(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        challenge_id = _seed(client)
        bad_cursor = client.get(
            "/api/v1/workbench/graph",
            params={"challenge_id": challenge_id, "limit": 2, "cursor": "not-a-cursor"},
        )
        assert bad_cursor.status_code == 400
        assert bad_cursor.json()["error"]["code"] == "graph.invalid_cursor"

        bad_limit = client.get(
            "/api/v1/workbench/graph",
            params={"challenge_id": challenge_id, "limit": 999},
        )
        assert bad_limit.status_code == 422

        first = client.get(
            "/api/v1/workbench/graph",
            params={"challenge_id": challenge_id, "limit": 1},
        )
        assert first.status_code == 200, first.text
        cursor = first.json()["next_cursor"]
        assert cursor

        added = client.post(
            "/api/v1/workbench/hints",
            headers=_headers(),
            json={"challenge_id": challenge_id, "content": "late hint"},
        )
        assert added.status_code == 201, added.text
        stale = client.get(
            "/api/v1/workbench/graph",
            params={"challenge_id": challenge_id, "limit": 1, "cursor": cursor},
        )
        assert stale.status_code == 409
        assert stale.json()["error"]["code"] == "graph.cursor_stale"

        wrong_env = client.get(
            "/api/v1/workbench/graph",
            params={"challenge_id": challenge_id, "environment": "test", "limit": 1},
        )
        assert wrong_env.status_code == 404
        assert wrong_env.json()["error"]["code"] == "graph.challenge_not_found"

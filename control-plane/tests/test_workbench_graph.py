"""Phase 5 M1: the dual-graph read route and the sole hint write route."""

from __future__ import annotations

import os
import sqlite3
from pathlib import Path
from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def _project(client: TestClient) -> dict[str, object]:
    response = client.post(
        "/api/v1/workbench/projects",
        headers=_headers(),
        json={"name": "Graph", "description": "d", "environment": "production"},
    )
    assert response.status_code == 201, response.text
    return response.json()


def _challenge(client: TestClient, project_id: str) -> dict[str, object]:
    response = client.post(
        "/api/v1/workbench/challenges",
        headers=_headers(),
        json={
            "project_id": project_id,
            "source": "local",
            "title": "Graph challenge",
            "category": "misc",
            "description": "Reach the goal",
            "flag_format": "flag{...}",
            "submission_policy": {},
        },
    )
    assert response.status_code == 201, response.text
    return response.json()


def _seed_core_graph(database_path: str, challenge_id: str) -> tuple[int, int]:
    connection = sqlite3.connect(database_path)
    try:
        connection.execute(
            """
            INSERT INTO intents
                (kind, payload, status, attempts, result, error, created_at, updated_at,
                 challenge_id, direction, lease_until, generation, depends_on_json,
                 blocked_reason, lease_owner)
            VALUES ('run_tool', '{"tool":"file"}', 'pending', 0, '', '', 1, 1,
                    ?, 'explore', 0, 1, '[]', '', '')
            """,
            (challenge_id,),
        )
        intent_id = int(connection.execute("SELECT last_insert_rowid()").fetchone()[0])
        connection.execute(
            """
            INSERT INTO facts (challenge_id, content, source, confidence, created_at)
            VALUES (?, 'ELF64 binary', ?, 0.9, 1)
            """,
            (challenge_id, f"intent#{intent_id}"),
        )
        fact_id = int(connection.execute("SELECT last_insert_rowid()").fetchone()[0])
        connection.execute(
            """
            INSERT INTO graph_edges
                (challenge_id, src_kind, src_id, rel, dst_kind, dst_id, created_at)
            VALUES (?, 'intent', ?, 'yields', 'fact', ?, 1)
            """,
            (challenge_id, str(intent_id), str(fact_id)),
        )
        connection.commit()
        return intent_id, fact_id
    finally:
        connection.close()


def test_graph_api_reads_core_and_hint_is_the_only_write(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary
    app = create_app(settings_store)
    with TestClient(app) as client:
        project = _project(client)
        challenge = _challenge(client, str(project["id"]))
        challenge_id = str(challenge["id"])
        intent_id, fact_id = _seed_core_graph(str(core_database), challenge_id)

        created = client.post(
            "/api/v1/workbench/hints",
            headers=_headers(),
            json={
                "challenge_id": challenge_id,
                "content": "look at the footer",
                "author": "operator",
            },
        )
        assert created.status_code == 201, created.text
        hint = created.json()
        assert hint["challenge_id"] == challenge_id
        assert hint["content"] == "look at the footer"

        graph = client.get(
            "/api/v1/workbench/graph",
            params={"challenge_id": challenge_id, "environment": "production"},
        )
        assert graph.status_code == 200, graph.text
        body = graph.json()
        kinds = {node["kind"] for node in body["nodes"]}
        assert {"goal", "intent", "fact", "hint"} <= kinds
        assert any(
            edge["rel"] == "yields"
            and edge["src_kind"] == "intent"
            and edge["src_id"] == str(intent_id)
            and edge["dst_kind"] == "fact"
            and edge["dst_id"] == str(fact_id)
            for edge in body["edges"]
        )
        assert body["revision"].startswith("sha256:")

        wrong_environment = client.get(
            "/api/v1/workbench/graph",
            params={"challenge_id": challenge_id, "environment": "test"},
        )
        assert wrong_environment.status_code == 404
        assert wrong_environment.json()["error"]["code"] == "graph.challenge_not_found"

        missing = client.post(
            "/api/v1/workbench/hints",
            headers=_headers(),
            json={"challenge_id": "chal_missing", "content": "x"},
        )
        assert missing.status_code == 404
        assert missing.json()["error"]["code"] == "graph.challenge_not_found"

        # The graph route is read-only: only the hint write route exists.
        assert client.post(
            "/api/v1/workbench/graph",
            headers=_headers(),
            params={"challenge_id": challenge_id},
            json={},
        ).status_code in {404, 405}
        assert os.environ["COBBLE_DB"] == str(core_database)

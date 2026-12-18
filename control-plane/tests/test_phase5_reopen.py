"""Phase 5 2B: explicit solved -> active reopen through core feedback facts."""

from __future__ import annotations

from pathlib import Path
from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def _create_challenge(client: TestClient, *, status: str = "solved") -> dict[str, object]:
    project = client.post(
        "/api/v1/workbench/projects",
        headers=_headers(),
        json={"name": "Reopen", "description": "d", "environment": "production"},
    ).json()
    challenge = client.post(
        "/api/v1/workbench/challenges",
        headers=_headers(),
        json={
            "project_id": project["id"],
            "source": "local",
            "title": "Solved challenge",
            "category": "misc",
            "description": "Reach the goal",
            "status": status,
            "flag_format": "flag{...}",
            "submission_policy": {},
        },
    )
    assert challenge.status_code == 201, challenge.text
    return challenge.json()


def test_reopen_requires_if_match_feedback_reason_and_makes_fact_readable(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        challenge = _create_challenge(client)
        challenge_id = str(challenge["id"])
        revision = int(challenge["revision"])

        missing_if_match = client.post(
            f"/api/v1/workbench/challenges/{challenge_id}/reopen",
            headers=_headers(),
            json={"reason": "new external feedback"},
        )
        assert missing_if_match.status_code == 400
        assert missing_if_match.json()["error"]["code"] == "resource.if_match_required"

        invalid_body = client.post(
            f"/api/v1/workbench/challenges/{challenge_id}/reopen",
            headers={**_headers(), "If-Match": str(revision)},
            json={"reason": "x", "unexpected": True},
        )
        assert invalid_body.status_code == 422

        reopened = client.post(
            f"/api/v1/workbench/challenges/{challenge_id}/reopen",
            headers={**_headers(), "If-Match": str(revision)},
            json={"reason": "new external telemetry", "source": "operator"},
        )
        assert reopened.status_code == 200, reopened.text
        body = reopened.json()
        assert body["reopened"] is True
        assert body["challenge"]["status"] == "active"
        assert body["challenge"]["revision"] == revision + 1
        assert body["feedback_fact_id"] > 0
        assert body["feedback_fact_source"] == "reopen:operator"
        assert "new external telemetry" in body["feedback_fact_content"]

        graph = client.get(
            "/api/v1/workbench/graph",
            params={"challenge_id": challenge_id, "environment": "production"},
        )
        assert graph.status_code == 200, graph.text
        facts = [node for node in graph.json()["nodes"] if node["kind"] == "fact"]
        assert any(node["content"] == body["feedback_fact_content"] for node in facts)

        # A new key for the now-active challenge is idempotent: no duplicate fact.
        second = client.post(
            f"/api/v1/workbench/challenges/{challenge_id}/reopen",
            headers={**_headers(), "If-Match": str(body["challenge"]["revision"])},
            json={"reason": "new external telemetry", "source": "operator"},
        )
        assert second.status_code == 200, second.text
        assert second.json()["reopened"] is False
        assert second.json()["feedback_fact_id"] == body["feedback_fact_id"]
        facts_after = [
            node
            for node in client.get(
                "/api/v1/workbench/graph",
                params={"challenge_id": challenge_id},
            ).json()["nodes"]
            if node["kind"] == "fact"
        ]
        assert len(facts_after) == len(facts)


def test_reopen_rejects_archived_unknown_and_stale_revision(
    settings_store: SettingsStore, core_binary: Path, core_database: Path
) -> None:
    del core_binary, core_database
    app = create_app(settings_store)
    with TestClient(app) as client:
        challenge = _create_challenge(client)
        challenge_id = str(challenge["id"])
        revision = int(challenge["revision"])

        stale = client.post(
            f"/api/v1/workbench/challenges/{challenge_id}/reopen",
            headers={**_headers(), "If-Match": str(revision + 99)},
            json={"reason": "reason"},
        )
        assert stale.status_code == 409
        assert stale.json()["error"]["code"] == "resource.revision_conflict"

        archived = client.post(
            f"/api/v1/workbench/challenges/{challenge_id}/archive",
            headers={**_headers(), "If-Match": str(revision)},
        )
        assert archived.status_code == 200, archived.text
        archived_revision = int(archived.json()["revision"])
        refused = client.post(
            f"/api/v1/workbench/challenges/{challenge_id}/reopen",
            headers={**_headers(), "If-Match": str(archived_revision)},
            json={"reason": "reason"},
        )
        assert refused.status_code == 409
        assert refused.json()["error"]["code"] == "challenge.archived"

        missing = client.post(
            "/api/v1/workbench/challenges/chal_missing/reopen",
            headers={**_headers(), "If-Match": "1"},
            json={"reason": "reason"},
        )
        assert missing.status_code == 404
        assert missing.json()["error"]["code"] == "challenge.not_found"

        plain = _create_challenge(client, status="active")
        active_refused = client.post(
            f"/api/v1/workbench/challenges/{plain['id']}/reopen",
            headers={**_headers(), "If-Match": str(plain["revision"])},
            json={"reason": "reason"},
        )
        assert active_refused.status_code == 409
        assert active_refused.json()["error"]["code"] == "challenge.not_solved"

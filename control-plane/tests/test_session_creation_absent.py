"""Phase 4E: a new conversation is a new Task, never a new Session.

The contract used to list `POST /sessions`. Session identity belongs to the
runtime: one Session is one agent run, and the operator starts a run by asking a
Task for a Turn. This test is the regression guard for that decision - if a
Session creation route ever appears, it fails. The old BFF `/api/v1/sessions`
detail/rename surface was removed in the legacy-cleanup pass; the native
workbench projection (`GET /api/v1/workbench/sessions`) stays read-only.
"""

from __future__ import annotations

from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore

_MUTATING = {"POST", "PUT", "PATCH", "DELETE"}


def _paths(app: object) -> dict[str, set[str]]:
    spec = app.openapi()  # type: ignore[attr-defined]
    return {
        path: {method.upper() for method in operations}
        for path, operations in spec["paths"].items()
    }


def test_no_route_creates_a_session(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    paths = _paths(app)

    # The collection exists as a read-only listing, never as a creation target.
    assert paths.get("/api/v1/workbench/sessions") == {"GET"}
    # There is no top-level Session collection at all; only the item routes.
    assert "/api/v1/sessions" not in paths

    # Also catch a renamed creation route: no mutating verb may touch a Session
    # collection at all.
    for path, methods in paths.items():
        if path.rstrip("/").endswith("/sessions"):
            assert not (methods & _MUTATING), f"{path} exposes a mutating Session route"


def test_posting_a_session_is_a_404(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        # A served path with the wrong method is a 405; an unserved path is a 404.
        # Neither creates anything, which is the property under test.
        for path, expected in (("/api/v1/workbench/sessions", 405), ("/api/v1/sessions", 404)):
            response = client.post(
                path,
                headers={"Idempotency-Key": uuid4().hex},
                json={"task_id": "tsk_whatever"},
            )
            assert response.status_code == expected, (path, response.status_code, response.text)


def test_a_new_conversation_is_a_new_task(settings_store: SettingsStore) -> None:
    """The supported way to start a conversation is a Task, and it serves it."""

    app = create_app(settings_store)
    spec = app.openapi()
    # Task creation is the documented entry point for new work.
    assert "post" in spec["paths"]["/api/v1/cases/{case_id}/tasks"]
    # The old BFF Session detail/rename surface is gone; only the native
    # read-only workbench projection remains.
    assert "/api/v1/sessions/{session_id}" not in spec["paths"]
    assert "/api/v1/sessions/{session_id}/turns" not in spec["paths"]
    assert set(spec["paths"]["/api/v1/workbench/sessions"]) == {"get"}

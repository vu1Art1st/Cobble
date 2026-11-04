import time
from types import SimpleNamespace
from uuid import uuid4

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.components.reporter import DshReporterRunner, ReporterTurnInput, ReporterTurnOutput
from cobble.errors import ModelTurnError
from cobble.settings import SettingsStore


class FakeReporterRunner:
    mode = "model"

    def __init__(self, actions: list[ReporterTurnOutput | Exception]) -> None:
        self._actions = actions

    def run(self, request: ReporterTurnInput) -> ReporterTurnOutput:
        del request
        action = self._actions.pop(0)
        if isinstance(action, Exception):
            raise action
        return action


def _headers() -> dict[str, str]:
    return {"Idempotency-Key": uuid4().hex}


def _create_report_inputs(
    client: TestClient, *, environment: str = "production"
) -> tuple[str, str, str]:
    model = client.post(
        "/api/v1/workbench/model-profiles",
        headers=_headers(),
        json={
            "name": "Reporter model",
            "provider": "openai-compatible",
            "base_url": "https://model.invalid/v1",
            "model": "mock-model",
            "max_tokens": 4096,
            "environment": environment,
        },
    ).json()
    agent = client.post(
        "/api/v1/workbench/agent-profiles",
        headers=_headers(),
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
            "environment": environment,
        },
    ).json()
    case = client.post(
        "/api/v1/cases",
        json={"name": "Report case", "scope": "Local only", "environment": environment},
    ).json()
    task = client.post(
        f"/api/v1/cases/{case['id']}/tasks",
        json={"goal": "Produce a report"},
    ).json()
    return str(case["id"]), str(task["id"]), str(agent["id"])


def _wait_report(
    client: TestClient, report_id: str, status: str, *, min_attempt: int = 1
) -> dict[str, object]:
    deadline = time.monotonic() + 5
    while time.monotonic() < deadline:
        payload = client.get(f"/api/v1/workbench/reports/{report_id}").json()
        if payload["status"] == status and payload["attempt_count"] >= min_attempt:
            return payload
        time.sleep(0.02)
    raise AssertionError(f"report did not reach {status}: {payload}")


def test_report_queues_and_generates_persistent_markdown_artifact(
    settings_store: SettingsStore,
) -> None:
    runner = FakeReporterRunner(
        [
            ReporterTurnOutput(
                markdown="# Grounded report\n\nEvidence-backed.", generation_mode="model"
            )
        ]
    )
    app = create_app(settings_store, report_runner_override=runner)
    with TestClient(app) as client:
        case_id, task_id, agent_id = _create_report_inputs(client)
        created = client.post(
            "/api/v1/workbench/reports",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "Grounded report",
                "evidence_ids": [],
            },
        )
        report_id = created.json()["id"]
        completed = _wait_report(client, report_id, "completed")
        fetched = client.get(f"/api/v1/workbench/reports/{report_id}")
        content = client.get(f"/api/v1/workbench/reports/{report_id}/content")
        revisions = client.get(f"/api/v1/workbench/reports/{report_id}/revisions")
        event_types = {
            event.event_type
            for event in app.state.workbench_event_log.list_after(
                scope_kind="case", case_id=case_id, after_seq=0
            )
        }

    assert created.status_code == 202
    assert created.json()["status"] == "queued"
    assert completed["version"] == 1
    assert completed["generation_mode"] == "model"
    assert str(completed["artifact_id"]).startswith("art_")
    assert fetched.json()["artifact_id"] == completed["artifact_id"]
    assert content.status_code == 200
    assert content.headers["content-type"].startswith("text/markdown")
    assert "# Grounded report" in content.text
    assert revisions.status_code == 200
    assert {"report.started", "report.completed"} <= event_types
    assert revisions.json()["items"][0]["version"] == 1


def test_report_failure_preserves_last_revision_and_retry_creates_new_one(
    settings_store: SettingsStore,
) -> None:
    runner = FakeReporterRunner(
        [
            ReporterTurnOutput(
                markdown="# Stable report\n\nFirst revision.", generation_mode="model"
            ),
            ModelTurnError("provider stream ended", code="model.provider_turn_failed"),
            ReporterTurnOutput(
                markdown="# Stable report\n\nSecond revision.", generation_mode="model"
            ),
        ]
    )
    app = create_app(settings_store, report_runner_override=runner)
    with TestClient(app) as client:
        case_id, task_id, agent_id = _create_report_inputs(client)
        created = client.post(
            "/api/v1/workbench/reports",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "Stable report",
                "evidence_ids": [],
            },
        ).json()
        report_id = created["id"]
        first = _wait_report(client, report_id, "completed")
        failed = client.post(
            f"/api/v1/workbench/reports/{report_id}/retry",
            headers=_headers(),
        )
        failed_state = _wait_report(client, report_id, "failed", min_attempt=2)
        retried = client.post(
            f"/api/v1/workbench/reports/{report_id}/retry",
            headers=_headers(),
        )
        second = _wait_report(client, report_id, "completed", min_attempt=3)

    assert failed.status_code == 202
    assert failed_state["artifact_id"] == first["artifact_id"]
    assert failed_state["version"] == 1
    assert failed_state["failure"]["code"] == "model.provider_turn_failed"
    assert retried.status_code == 202
    assert second["version"] == 2
    assert second["artifact_id"] != first["artifact_id"]
    assert second["attempt_count"] == 3


def test_report_rejects_empty_or_non_markdown_output(settings_store: SettingsStore) -> None:
    runner = FakeReporterRunner(
        [
            ReporterTurnOutput(markdown="plain text only", generation_mode="model"),
            ReporterTurnOutput(markdown="", generation_mode="model"),
        ]
    )
    app = create_app(settings_store, report_runner_override=runner)
    with TestClient(app) as client:
        case_id, task_id, agent_id = _create_report_inputs(client)
        first = client.post(
            "/api/v1/workbench/reports",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "Invalid markdown",
                "evidence_ids": [],
            },
        ).json()
        first_state = _wait_report(client, first["id"], "failed")
        retried = client.post(f"/api/v1/workbench/reports/{first['id']}/retry", headers=_headers())
        second_state = _wait_report(client, first["id"], "failed", min_attempt=2)

    assert first_state["failure"]["code"] == "report.markdown_invalid"
    assert retried.status_code == 202
    assert second_state["failure"]["code"] == "report.empty_output"


class _FakeDshHarness:
    def __init__(self, config: object) -> None:
        self.config = config

    def start(self) -> None:
        return None

    def close(self) -> None:
        return None

    def resume_session(self, session_id: str) -> object:
        del session_id
        return object()

    def run(self, prompt: str, **kwargs: object) -> object:
        del prompt, kwargs
        return SimpleNamespace(
            session_id="session-report",
            final_response="# DSH report\n\nGenerated by fake provider.",
            finish_reason="stop",
            events=[],
            notifications=[],
            error_code=None,
            error_message=None,
        )


def test_report_uses_dsh_model_only_runner_with_fake_provider(
    settings_store: SettingsStore,
) -> None:
    runner = DshReporterRunner(
        settings_store.get_harness(),
        runtime_factory=lambda config: _FakeDshHarness(config),
    )
    app = create_app(settings_store, report_runner_override=runner)
    with TestClient(app) as client:
        case_id, task_id, agent_id = _create_report_inputs(client)
        created = client.post(
            "/api/v1/workbench/reports",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "DSH report",
                "evidence_ids": [],
            },
        ).json()
        completed = _wait_report(client, created["id"], "completed")

    assert completed["generation_mode"] == "model"
    assert completed["version"] == 1


def test_report_restart_recovers_running_state(settings_store: SettingsStore) -> None:
    runner = FakeReporterRunner(
        [
            ReporterTurnOutput(
                markdown="# Recovered report\n\nAfter restart.", generation_mode="model"
            )
        ]
    )
    first_app = create_app(settings_store, report_runner_override=runner)
    report_id = f"rpt_{uuid4().hex}"
    with TestClient(first_app) as client:
        case_id, task_id, agent_id = _create_report_inputs(client)
        with first_app.state.database.connect() as connection:
            challenge_id = connection.execute(
                "SELECT challenge_id FROM cases WHERE id = ?", (case_id,)
            ).fetchone()[0]
            connection.execute(
                """
                INSERT INTO reports (
                    id, schema_version, case_id, task_id, agent_profile_id, title,
                    status, input_evidence_ids_json, challenge_id, generation_mode,
                    input_summary_json, attempt_count, created_at, updated_at
                )
                VALUES (?, '1.0', ?, ?, ?, 'Recovered', 'running', '{"items":[]}',
                        ?, 'model', '{"allow_deterministic_fallback":false}', 1, ?, ?)
                """,
                (
                    report_id,
                    case_id,
                    task_id,
                    agent_id,
                    challenge_id,
                    "2026-10-31T00:00:00Z",
                    "2026-10-31T00:00:00Z",
                ),
            )
            connection.execute(
                """
                INSERT INTO report_attempts (
                    id, schema_version, report_id, attempt_no, generation_mode,
                    status, started_at
                )
                VALUES ('rat_recovery', '1.0', ?, 1, 'model', 'running',
                        '2026-10-31T00:00:00Z')
                """,
                (report_id,),
            )

    restarted = create_app(settings_store, report_runner_override=runner)
    with TestClient(restarted) as client:
        completed = _wait_report(client, report_id, "completed", min_attempt=2)

    assert completed["version"] == 1
    assert completed["attempt_count"] == 2


def test_deterministic_fallback_is_explicit_and_marked(settings_store: SettingsStore) -> None:
    runner = FakeReporterRunner(
        [ModelTurnError("provider disconnected", code="model.provider_turn_failed")]
    )
    app = create_app(settings_store, report_runner_override=runner)
    with TestClient(app) as client:
        case_id, task_id, agent_id = _create_report_inputs(client, environment="test")
        created = client.post(
            "/api/v1/workbench/reports",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "Fallback report",
                "evidence_ids": [],
                "allow_deterministic_fallback": True,
            },
        ).json()
        completed = _wait_report(client, created["id"], "completed")

    assert completed["generation_mode"] == "deterministic_fallback"
    assert completed["version"] == 1


def test_report_provider_timeout_is_terminal_failure(settings_store: SettingsStore) -> None:
    runner = FakeReporterRunner(
        [ModelTurnError("provider timed out", code="model.validation_timeout")]
    )
    app = create_app(settings_store, report_runner_override=runner)
    with TestClient(app) as client:
        case_id, task_id, agent_id = _create_report_inputs(client)
        created = client.post(
            "/api/v1/workbench/reports",
            headers=_headers(),
            json={
                "case_id": case_id,
                "task_id": task_id,
                "agent_profile_id": agent_id,
                "title": "Timeout report",
                "evidence_ids": [],
            },
        ).json()
        failed = _wait_report(client, created["id"], "failed")

    assert failed["failure"]["code"] == "model.validation_timeout"
    assert failed["artifact_id"] is None

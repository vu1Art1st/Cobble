from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.database import SqliteDatabase
from cobble.storage.evidence import EvidenceStore
from cobble.storage.tasks import TaskRepository
from cobble.tools.contracts import ToolCallRequest, ToolName, ToolRole


def test_case_and_task_api_round_trip(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        case_response = client.post(
            "/api/v1/cases",
            json={"name": "Authorized APK", "scope": "Local CTF sample"},
        )
        assert case_response.status_code == 201
        case = case_response.json()

        task_response = client.post(
            f"/api/v1/cases/{case['id']}/tasks",
            json={"goal": "Identify the flag validation path"},
        )
        assert task_response.status_code == 201
        task = task_response.json()

        cases_response = client.get("/api/v1/cases")
        loaded_case = client.get(f"/api/v1/cases/{case['id']}")
        loaded_task = client.get(f"/api/v1/tasks/{task['id']}")

    assert cases_response.status_code == 200
    assert cases_response.json()["cases"][0]["id"] == case["id"]
    assert loaded_case.json() == case
    assert loaded_task.json() == task
    assert task["status"] == "created"


def test_api_validation_errors_use_standard_envelope(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        response = client.post(
            "/api/v1/cases",
            json={
                "name": "Case",
                "scope": "CTF",
                "unexpected": "field",
            },
            headers={"x-request-id": "req_validation"},
        )

    assert response.status_code == 422
    body = response.json()
    assert body["ok"] is False
    assert body["error"]["code"] == "request.validation_failed"
    assert body["error"]["category"] == "invalid_request"
    assert body["error"]["request_id"] == "req_validation"


def test_timeline_and_sse_resume_after_last_event_id(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "Timeline", "scope": "CTF sample"},
        ).json()
        task = client.post(
            f"/api/v1/cases/{case['id']}/tasks",
            json={"goal": "Observe timeline"},
        ).json()
        event_log = app.state.task_event_log
        first = event_log.append(
            task_id=task["id"],
            kind="task.started",
            actor="test",
            payload={"message": "started"},
        )
        second = event_log.append(
            task_id=task["id"],
            kind="checkpoint.created",
            actor="test",
            payload={"checkpoint": 1},
        )

        timeline = client.get(
            f"/api/v1/tasks/{task['id']}/timeline",
            params={"after_seq": first.seq},
        )
        invalid_sse = client.get(
            f"/api/v1/tasks/{task['id']}/events",
            headers={"Last-Event-ID": "invalid"},
        )
        with client.stream(
            "GET",
            f"/api/v1/tasks/{task['id']}/events",
            headers={"Last-Event-ID": str(first.seq)},
        ) as stream:
            stream_lines: list[str] = []
            for line in stream.iter_lines():
                if line:
                    stream_lines.append(line)
                if line.startswith("data:"):
                    break

    assert timeline.status_code == 200
    assert [event["seq"] for event in timeline.json()["events"]] == [second.seq]
    assert invalid_sse.status_code == 400
    assert invalid_sse.json()["error"]["code"] == "event.last_event_id_invalid"
    assert f"id: {second.seq}" in stream_lines
    assert f'"kind":"{second.kind}"' in stream_lines[-1]


def test_sse_wakes_when_event_is_appended_after_subscribe(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "Live SSE", "scope": "CTF sample"},
        ).json()
        task = client.post(
            f"/api/v1/cases/{case['id']}/tasks",
            json={"goal": "Receive a live event"},
        ).json()
        with client.stream(
            "GET",
            f"/api/v1/tasks/{task['id']}/events",
        ) as stream:
            lines = stream.iter_lines()
            assert next(lines) == "retry: 1000"
            assert next(lines) == ""
            for line in lines:
                if line == ": keepalive":
                    break
            event = app.state.task_event_log.append(
                task_id=task["id"],
                kind="task.started",
                actor="test",
                payload={"message": "live"},
            )
            received: list[str] = []
            for line in lines:
                if line:
                    received.append(line)
                if line.startswith("data:"):
                    break

    assert f"id: {event.seq}" in received
    assert '"message":"live"' in received[-1]


def test_evidence_and_artifact_reads_are_case_scoped(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        first_case = client.post(
            "/api/v1/cases",
            json={"name": "Evidence A", "scope": "CTF sample"},
        ).json()
        second_case = client.post(
            "/api/v1/cases",
            json={"name": "Evidence B", "scope": "CTF sample"},
        ).json()
        storage_settings = settings_store.get_storage()
        database: SqliteDatabase = app.state.database
        artifacts: ArtifactStore = app.state.artifact_store
        evidence_store = EvidenceStore(database, artifacts, storage_settings)
        artifact = artifacts.put_bytes(
            case_id=first_case["id"],
            content=b"case-scoped evidence",
            mime_type="text/plain",
            source_kind="test",
        )
        chunk = evidence_store.add_chunk(
            case_id=first_case["id"],
            artifact_id=artifact.id,
            ordinal=0,
            locator="line:1",
            content="case-scoped evidence",
        )
        evidence = evidence_store.add_reference(
            case_id=first_case["id"],
            artifact_id=artifact.id,
            chunk_id=chunk.id,
            confidence="observed",
            locator="line:1",
            note="Directly observed in test evidence",
        )

        listed = client.get("/api/v1/evidence", params={"case_id": first_case["id"]})
        loaded = client.get(
            f"/api/v1/evidence/{evidence.id}",
            params={"case_id": first_case["id"]},
        )
        wrong_case = client.get(
            f"/api/v1/evidence/{evidence.id}",
            params={"case_id": second_case["id"]},
        )
        artifact_content = client.get(
            f"/api/v1/artifacts/{artifact.id}/content",
            params={"case_id": first_case["id"]},
        )
        missing_case_scope = client.get(f"/api/v1/artifacts/{artifact.id}/content")

    assert listed.status_code == 200
    assert [item["id"] for item in listed.json()["evidence"]] == [evidence.id]
    assert loaded.status_code == 200
    assert loaded.json()["confidence"] == "observed"
    assert wrong_case.status_code == 404
    assert wrong_case.json()["error"]["code"] == "evidence.not_found"
    assert artifact_content.status_code == 200
    assert artifact_content.content == b"case-scoped evidence"
    # ADR-0032: both names are served for one release cycle.
    assert artifact_content.headers["x-cobble-artifact-sha256"] == artifact.sha256
    assert artifact_content.headers["x-cairn-artifact-sha256"] == artifact.sha256
    assert missing_case_scope.status_code == 422
    assert missing_case_scope.json()["error"]["code"] == "request.validation_failed"


def test_approval_rejection_is_visible_through_review_api(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "Approval API", "scope": "CTF sample"},
        ).json()
        pending = app.state.tool_broker.execute(
            ToolCallRequest(
                case_id=case["id"],
                tool=ToolName.device,
                action="install",
                arguments={
                    "artifact_id": "art_0123456789abcdef0123456789abcdef",
                    "serial": "127.0.0.1:16384",
                },
                requester="model-worker",
                role=ToolRole.model_agent,
                idempotency_key="approval-api-reject",
            )
        )
        approvals = client.get(
            "/api/v1/approvals",
            params={"case_id": case["id"], "status": "pending"},
        )
        listed = approvals.json()["approvals"][0]
        decision = client.post(
            f"/api/v1/approvals/{pending.approval_id}/decision",
            json={
                "decision": "rejected",
                "actor": "local-operator",
                "reason": "Install is not required for this CTF sample",
                "arguments_sha256": listed["arguments_sha256"],
            },
        )
        mismatched = client.post(
            f"/api/v1/approvals/{pending.approval_id}/decision",
            json={
                "decision": "approved",
                "actor": "local-operator",
                "reason": "Wrong arguments",
                "arguments_sha256": "0" * 64,
            },
        )
        # A digest that does not match the pending arguments never decides.
        assert mismatched.status_code == 409
        assert mismatched.json()["error"]["code"] == "approval.arguments_mismatch"
        run = client.get(f"/api/v1/tool-runs/{pending.run_id}")
        listed_runs = client.get(
            "/api/v1/tool-runs",
            params={"case_id": case["id"]},
        )

    assert pending.status == "awaiting_approval"
    assert approvals.status_code == 200
    assert approvals.json()["approvals"][0]["id"] == pending.approval_id
    assert decision.status_code == 200
    assert decision.json()["status"] == "rejected"
    assert decision.json()["decided_by"] == "local-operator"
    assert run.status_code == 200
    assert run.json()["status"] == "failed"
    assert run.json()["error"]["code"] == "approval.rejected"
    assert listed_runs.status_code == 200
    assert listed_runs.json()["tool_runs"][0]["id"] == pending.run_id


def test_completed_task_projects_case_status_and_flag_evidence(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "Solved PCAP", "scope": "flag{...}"},
        ).json()
        task = client.post(
            f"/api/v1/cases/{case['id']}/tasks",
            json={"goal": "Recover the flag"},
        ).json()
        database: SqliteDatabase = app.state.database
        tasks = TaskRepository(database)
        tasks.transition(
            task_id=task["id"],
            from_state="created",
            to_state="done",
        )

        completed_case = client.get(f"/api/v1/cases/{case['id']}")
        captured = client.post(
            f"/api/v1/tasks/{task['id']}/flag-evidence",
            json={
                "flag": "flag{confirmed}",
                "note": "Confirmed in the captured Modbus stream",
            },
        )
        captured_again = client.post(
            f"/api/v1/tasks/{task['id']}/flag-evidence",
            json={
                "flag": "flag{confirmed}",
                "note": "Confirmed in the captured Modbus stream",
            },
        )
        evidence = client.get(
            "/api/v1/evidence",
            params={"case_id": case["id"]},
        )
        artifact = client.get(
            f"/api/v1/artifacts/{captured.json()['artifact_id']}/content",
            params={"case_id": case["id"]},
        )

    assert completed_case.json()["status"] == "completed"
    assert captured.status_code == 201
    assert captured.json()["confidence"] == "observed"
    assert captured_again.status_code == 201
    assert captured_again.json()["id"] == captured.json()["id"]
    assert [item["id"] for item in evidence.json()["evidence"]] == [captured.json()["id"]]
    assert (
        artifact.content
        == (
            f"task_id: {task['id']}\n"
            "flag: flag{confirmed}\n"
            "note: Confirmed in the captured Modbus stream\n"
        ).encode()
    )

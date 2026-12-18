import json
import sqlite3
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.errors import InvalidRequestError
from cobble.harness.prompt_state import PromptStateWriter
from cobble.prompts.registry import PromptRole
from cobble.settings import SettingsStore
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.database import SqliteDatabase
from cobble.storage.evidence import EvidenceStore
from cobble.storage.tool_runs import ToolRunRepository

_POLICY_FIELDS = (
    "policy_id",
    "context_window",
    "max_output_tokens",
    "safety_buffer_tokens",
    "warn_ratio",
    "compact_ratio",
    "trim_ratio",
    "block_ratio",
    "recent_tool_run_limit",
    "retrieval_max_chunks",
    "tool_output_summary_chars",
    "tool_output_preview_lines",
    "auto_compact",
    "summary_batch_size",
    "cold_digest_batch_size",
    "active_summary_limit",
    "summary_max_chars",
)


def _create_case_and_task(client: TestClient, name: str) -> tuple[str, str]:
    case = client.post(
        "/api/v1/cases",
        json={"name": name, "scope": "Local CTF sample only"},
    ).json()
    task = client.post(
        f"/api/v1/cases/{case['id']}/tasks",
        json={"goal": "Find the flag verifier"},
    ).json()
    return str(case["id"]), str(task["id"])


def _add_evidence(
    *,
    app: object,
    case_id: str,
    content: str,
    locator: str,
) -> str:
    state = app.state  # type: ignore[attr-defined]
    artifacts: ArtifactStore = state.artifact_store
    evidence: EvidenceStore = state.evidence_store
    artifact = artifacts.put_bytes(
        case_id=case_id,
        content=content.encode("utf-8"),
        mime_type="text/plain",
        source_kind="test",
    )
    chunk = evidence.add_chunk(
        case_id=case_id,
        artifact_id=artifact.id,
        ordinal=0,
        locator=locator,
        content=content,
    )
    reference = evidence.add_reference(
        case_id=case_id,
        artifact_id=artifact.id,
        chunk_id=chunk.id,
        confidence="observed",
        locator=locator,
        note="Directly observed test evidence",
    )
    return reference.id


def _add_completed_run(
    database: SqliteDatabase,
    *,
    case_id: str,
    task_id: str,
    key: str,
    summary: str,
) -> str:
    runs = ToolRunRepository(database)
    run, _ = runs.create(
        case_id=case_id,
        task_id=task_id,
        tool="evidence",
        action="search",
        risk="r0",
        status="running",
        requester="test",
        role="model_agent",
        idempotency_key=key,
        request={"query": key},
    )
    runs.finish(
        run_id=run.id,
        status="completed",
        result={"summary": summary},
        error=None,
        elapsed_ms=5,
    )
    return run.id


def _update_summary_thresholds(client: TestClient) -> None:
    active = client.get("/api/v1/settings/context-policy").json()
    update = {field: active[field] for field in _POLICY_FIELDS}
    update["summary_batch_size"] = 2
    update["cold_digest_batch_size"] = 1
    response = client.put("/api/v1/settings/context-policy", json=update)
    assert response.status_code == 200


def test_context_plan_selects_case_scoped_fts_without_copying_bodies(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        case_id, task_id = _create_case_and_task(client, "Context A")
        other_case_id, _ = _create_case_and_task(client, "Context B")
        evidence_id = _add_evidence(
            app=app,
            case_id=case_id,
            content="needle verifier compares candidate input",
            locator="line:1",
        )
        _add_evidence(
            app=app,
            case_id=other_case_id,
            content="needle verifier belongs to another case",
            locator="line:1",
        )

        response = client.post(
            f"/api/v1/tasks/{task_id}/context/plan",
            json={
                "role": "planner",
                "user_request": "Find the needle verifier",
                "search_query": "needle verifier",
            },
        )
        database: SqliteDatabase = app.state.database
        with database.connect() as connection:
            row = connection.execute(
                "SELECT plan_json FROM context_plans WHERE task_id = ?",
                (task_id,),
            ).fetchone()

    body = response.json()
    kinds = [segment["kind"] for segment in body["segments"]]
    assert response.status_code == 200
    assert body["state"] == "normal"
    assert body["sendable"] is True
    assert body["estimated"] is True
    assert "evidence" in kinds
    assert "retrieved_evidence" in kinds
    assert any(segment["source_id"] == evidence_id for segment in body["segments"])
    assert all("content" not in segment for segment in body["segments"])
    assert row is not None
    assert "needle verifier compares candidate input" not in str(row["plan_json"])
    assert "another case" not in str(row["plan_json"])


@pytest.mark.parametrize(
    ("request_size", "expected_state", "sendable"),
    [
        (22_500, "compact", True),
        (27_000, "block", False),
    ],
)
def test_context_plan_applies_policy_watermarks(
    settings_store: SettingsStore,
    request_size: int,
    expected_state: str,
    sendable: bool,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        case_id, task_id = _create_case_and_task(client, "Watermark")
        for index in range(3):
            _add_evidence(
                app=app,
                case_id=case_id,
                content=f"pressure needle marker {index}",
                locator=f"line:{index + 1}",
            )
        response = client.post(
            f"/api/v1/tasks/{task_id}/context/plan",
            json={
                "role": "planner",
                "user_request": "压" * request_size,
                "search_query": "needle",
            },
        )

    body = response.json()
    assert response.status_code == 200
    assert body["state"] == expected_state
    assert body["sendable"] is sendable
    if expected_state == "block":
        assert not any(item["kind"] == "retrieved_evidence" for item in body["segments"])
        assert body["dropped_reasons"]


def test_deterministic_phase_summary_and_cold_digest_cover_unsummarized_sources(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        case_id, task_id = _create_case_and_task(client, "Compaction")
        _update_summary_thresholds(client)
        database: SqliteDatabase = app.state.database
        first_run = _add_completed_run(
            database,
            case_id=case_id,
            task_id=task_id,
            key="summary-run-1",
            summary="Needle verifier reads the first candidate byte.",
        )
        second_run = _add_completed_run(
            database,
            case_id=case_id,
            task_id=task_id,
            key="summary-run-2",
            summary="Needle verifier rejects a mismatched candidate.",
        )

        compacted = client.post(
            f"/api/v1/tasks/{task_id}/context/compact",
            json={"force": False},
        )
        listed = client.get(f"/api/v1/tasks/{task_id}/context/summaries")
        second_compact = client.post(
            f"/api/v1/tasks/{task_id}/context/compact",
            json={"force": False},
        )
        with pytest.raises(sqlite3.IntegrityError), database.connect() as connection:
            connection.execute(
                "UPDATE context_summaries SET body = 'rewritten' WHERE task_id = ?",
                (task_id,),
            )

    created = compacted.json()["created"]
    assert compacted.status_code == 200
    assert [item["kind"] for item in created] == ["phase_summary", "cold_digest"]
    assert all(item["generator"] == "deterministic-fake-v1" for item in created)
    phase = created[0]
    assert {source["id"] for source in phase["sources"]} == {first_run, second_run}
    assert created[1]["sources"][0]["id"] == phase["id"]
    assert listed.status_code == 200
    assert len(listed.json()["summaries"]) == 2
    assert second_compact.status_code == 200
    assert second_compact.json()["created"] == []


def test_prompt_state_writer_publishes_hash_verified_dynamic_context(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        case_id, task_id = _create_case_and_task(client, "Prompt state")
        _add_evidence(
            app=app,
            case_id=case_id,
            content="dynamic evidence marker",
            locator="line:9",
        )
        planner = app.state.context_planner
        plan = planner.plan(
            task_id=task_id,
            role=PromptRole.planner,
            user_request="Use the dynamic evidence marker",
            search_query="dynamic evidence",
        )
        state_path = work_tmp_path / "dsh-home" / "cobble-prompt" / "state.json"
        writer = PromptStateWriter(
            prompts=app.state.prompt_registry,
            state_path=state_path,
        )
        record = writer.write(plan=plan, role=PromptRole.planner)
        state = json.loads(state_path.read_text(encoding="utf-8"))
        blocked = planner.plan(
            task_id=task_id,
            role=PromptRole.planner,
            user_request="阻" * 27_000,
        )
        with pytest.raises(InvalidRequestError) as raised:
            writer.write(plan=blocked, role=PromptRole.planner)

    assert record.plan_id == plan.record.id
    assert state["schema_version"] == "1.0"
    assert state["role"] == "planner"
    assert state["prompt_version_id"] == "planner@1.0.0"
    assert state["stable_prefix_sha256"] == record.stable_prefix_sha256
    assert state["dynamic_context_sha256"] == record.dynamic_context_sha256
    assert "dynamic evidence marker" in state["dynamic_context"]
    assert "<untrusted_data>" in state["dynamic_context"]
    assert raised.value.code == "context.plan_blocked"

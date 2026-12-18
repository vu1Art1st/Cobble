"""Phase 4D: the model runtime's enable path, its degradation contract, readback.

Two behaviours are pinned here because both are easy to break silently:

* a disabled runtime answers `503 model.runtime_disabled` **and still persists the
  turn as failed**, so the operator sees the attempt in the timeline instead of a
  turn that vanished;
* an enabled runtime's finished turn reads back the usage (tokens and the model
  that produced them), the finish reason and the tool runs it produced.
"""

from __future__ import annotations

import sys
from pathlib import Path

import pytest
from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.components.harness_control import HarnessControl
from cobble.settings import SettingsStore

# The fake harness and its small builders live with the Agent-turn tests. Import
# them by file so this module works whether pytest is started in control-plane/
# (the documented gate) or from the repository root.
sys.path.insert(0, str(Path(__file__).resolve().parent))
from test_agent_turns import AgentFakeHarness, _control, _create_task


def _usage_events(
    *, total_tokens: int = 15, tool_run_id: str | None = None
) -> list[dict[str, object]]:
    events: list[dict[str, object]] = [
        {
            "type": "assistant/message",
            "seq": 0,
            "data": {
                "message": {"role": "assistant", "content": []},
                "usage": {
                    "inputTokens": total_tokens - 5,
                    "outputTokens": 5,
                    "totalTokens": total_tokens,
                },
            },
        }
    ]
    if tool_run_id is not None:
        # A turn whose model step drove a ToolBroker run carries that run's id.
        events.append({"type": "assistant/message", "seq": 1, "tool_run_id": tool_run_id})
    events.append({"type": "turn/end", "seq": len(events), "data": {"reason": {"kind": "stop"}}})
    return events


def _agent_mode_without_a_runtime(settings_store: SettingsStore) -> HarnessControl:
    """Agent mode with the runtime switched off: the supported read-only build."""

    settings = settings_store.get_harness().model_copy(update={"enabled": False, "mode": "agent"})
    return HarnessControl(settings=settings, adapter=None)


def test_a_disabled_runtime_refuses_the_turn_but_still_records_it(
    settings_store: SettingsStore,
) -> None:
    app = create_app(
        settings_store,
        harness_control_override=_agent_mode_without_a_runtime(settings_store),
    )
    with TestClient(app) as client:
        status = client.get("/api/v1/harness/status").json()
        _, task_id = _create_task(client, "Runtime disabled")
        response = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Try to run a turn"},
        )
        turns = client.get(f"/api/v1/tasks/{task_id}/turns").json()["turns"]
        detail = client.get(f"/api/v1/turns/{turns[0]['id']}").json()
        with app.state.database.connect() as connection:
            session = connection.execute(
                "SELECT status, task_id FROM agent_sessions WHERE task_id = ?", (task_id,)
            ).fetchone()
        usage = client.get("/api/v1/usage/summary", params={"case_id": detail["case_id"]}).json()

    assert status["enabled"] is False
    assert response.status_code == 503
    error = response.json()["error"]
    assert error["code"] == "model.runtime_disabled"
    # Not retryable: retrying cannot enable a runtime the operator left off.
    assert error["retryable"] is False

    # The refusal is durable: one failed turn, bound to its Session, in the open.
    assert len(turns) == 1
    assert turns[0]["status"] == "failed"
    assert turns[0]["session_id"]
    assert detail["status"] == "failed"
    assert detail["error"]["code"] == "model.runtime_disabled"
    # Nothing was measured, so the turn carries no usage object at all rather
    # than a zeroed one that would look like a free call.
    assert detail["usage"] == {}
    assert session is not None and session["status"] == "failed"
    assert session["task_id"] == task_id
    assert usage["failed_calls"] == 1


def test_an_enabled_runtime_reads_back_usage_model_and_finish_reason(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    fake = AgentFakeHarness(events=_usage_events(total_tokens=42, tool_run_id="run_mcp_1"))
    app = create_app(settings_store, harness_control_override=_control(work_tmp_path, fake))
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Runtime enabled")
        turn = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "Run one real turn"},
        )
        detail = client.get(f"/api/v1/turns/{turn.json()['turn_id']}").json()
        turns = client.get(f"/api/v1/tasks/{task_id}/turns").json()["turns"]

    assert turn.status_code == 200, turn.text
    body = turn.json()
    assert body["total_tokens"] == 42
    assert body["provider"] == "cobble-mock"
    assert body["model"] == "cobble-mock"
    assert body["finish_reason"] == "stop"

    assert detail["status"] == "completed"
    assert detail["usage"]["total_tokens"] == 42
    assert detail["usage"]["model"] == "cobble-mock"
    assert detail["usage"]["provider"] == "cobble-mock"
    assert detail["finish_reason"] == "stop"
    assert detail["tool_run_ids"] == ["run_mcp_1"]
    assert detail["cancel_requested_at"] is None
    assert [item["status"] for item in turns] == ["completed"]


def _provider_failure(message: str) -> AgentFakeHarness:
    return AgentFakeHarness(
        finish_reason="error",
        events=[
            {"type": "assistant/message", "seq": 0, "data": {"usage": {"totalTokens": 3}}},
            {
                "type": "turn/end",
                "seq": 1,
                "data": {"reason": {"kind": "error", "message": message}},
            },
        ],
    )


@pytest.mark.parametrize(
    ("message", "code", "retryable"),
    [
        (
            "PI_AI_ERROR: RATE_LIMIT: too many requests (HTTP 429)",
            "model.provider_rate_limited",
            True,
        ),
        ("PI_AI_ERROR: request timed out after 600s", "model.provider_timeout", True),
        ("PI_AI_ERROR: QUOTA exhausted for this key", "model.provider_quota_exhausted", False),
        ("PI_AI_ERROR: upstream returned 500", "model.provider_turn_failed", False),
    ],
)
def test_a_provider_failure_has_a_stable_code_and_retry_hint(
    settings_store: SettingsStore,
    work_tmp_path: Path,
    message: str,
    code: str,
    retryable: bool,
) -> None:
    app = create_app(
        settings_store,
        harness_control_override=_control(work_tmp_path, _provider_failure(message)),
    )
    with TestClient(app) as client:
        _, task_id = _create_task(client, "Provider failure")
        response = client.post(
            f"/api/v1/tasks/{task_id}/turns",
            json={"role": "planner", "user_request": "One provider call"},
        )
        turns = client.get(f"/api/v1/tasks/{task_id}/turns").json()["turns"]

    assert response.status_code == 502, response.text
    error = response.json()["error"]
    assert error["code"] == code
    assert error["retryable"] is retryable
    assert [item["status"] for item in turns] == ["failed"]
    assert turns[0]["error"]["code"] == code

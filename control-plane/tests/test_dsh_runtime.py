from pathlib import Path
from types import SimpleNamespace

import pytest
from deepseek_harness.errors import HarnessError

from cobble.errors import DshRuntimeError
from cobble.harness.dsh_runtime import DshRuntimeAdapter, DshRuntimeConfig


class FakeHarness:
    def __init__(
        self,
        *,
        fail_start: bool = False,
        usage: dict[str, int] | None = None,
        events: list[dict[str, object]] | None = None,
        finish_reason: str = "stop",
    ) -> None:
        self.fail_start = fail_start
        self.usage = usage
        self.events = events
        self.finish_reason = finish_reason
        self.start_count = 0
        self.close_count = 0
        self.run_prompts: list[str] = []
        self.resumed: list[str] = []

    def start(self) -> None:
        self.start_count += 1
        if self.fail_start:
            raise HarnessError("fake start failure")

    def close(self) -> None:
        self.close_count += 1

    def run(
        self,
        input: str | list[dict[str, object]],
        *,
        session_id: str | None = None,
        on_notification: object = None,
    ) -> object:
        del on_notification
        if isinstance(input, list):
            raise AssertionError("test expects text input")
        self.run_prompts.append(input)
        assistant_event: dict[str, object] = {
            "type": "assistant/message",
            "seq": 0,
        }
        if self.usage is not None:
            assistant_event["data"] = {
                "message": {"role": "assistant", "content": []},
                "usage": self.usage,
            }
        return SimpleNamespace(
            session_id=session_id or "session-generated",
            final_response="COBBLE_ADAPTER_OK",
            finish_reason=self.finish_reason,
            events=self.events
            if self.events is not None
            else [
                assistant_event,
                {"type": "turn/end", "seq": 1},
            ],
            notifications=[SimpleNamespace(method="session.status")],
        )

    def resume_session(self, session_id: str) -> object:
        self.resumed.append(session_id)
        return SimpleNamespace(session_id=session_id)


def _config(work_tmp_path: Path) -> DshRuntimeConfig:
    dsh_home = work_tmp_path / "dsh-home"
    workspace = work_tmp_path / "workspace"
    dsh_home.mkdir()
    workspace.mkdir()
    patch = work_tmp_path / "fake.yml"
    patch.write_text("[]\n", encoding="utf-8")
    return DshRuntimeConfig(
        profile="cobble-sdk",
        patches=(patch,),
        dsh_home=dsh_home,
        workspace=workspace,
        provider="cobble-mock",
        model="cobble-mock",
        max_tokens=4096,
        env={"COBBLE_MOCK_API_KEY": "mock-key"},
    )


def test_runtime_adapter_runs_and_resumes_session(work_tmp_path: Path) -> None:
    fake = FakeHarness()
    adapter = DshRuntimeAdapter(_config(work_tmp_path), harness_factory=lambda _: fake)

    result = adapter.run("hello", session_id="session-input")
    adapter.resume_session("session-resumed")

    assert result.session_id == "session-input"
    assert result.final_response == "COBBLE_ADAPTER_OK"
    assert result.notification_count == 1
    assert result.usage.usage_source == "unavailable"
    assert result.usage.usage_complete is False
    assert fake.start_count == 1
    assert fake.run_prompts == ["hello"]
    assert fake.resumed == ["session-resumed"]
    assert adapter.status().running is True
    assert adapter.status().last_session_id == "session-resumed"


def test_runtime_adapter_extracts_provider_usage(work_tmp_path: Path) -> None:
    fake = FakeHarness(
        usage={
            "inputTokens": 12,
            "outputTokens": 5,
            "totalTokens": 17,
            "cacheReadTokens": 2,
            "cacheWriteTokens": 1,
            "reasoningTokens": 3,
        }
    )
    adapter = DshRuntimeAdapter(_config(work_tmp_path), harness_factory=lambda _: fake)

    result = adapter.run("hello", session_id="session-input")

    assert result.usage.input_tokens == 12
    assert result.usage.output_tokens == 5
    assert result.usage.total_tokens == 17
    assert result.usage.cache_read_tokens == 2
    assert result.usage.cache_write_tokens == 1
    assert result.usage.reasoning_tokens == 3
    assert result.usage.usage_source == "provider"
    assert result.usage.usage_complete is True


def test_runtime_adapter_aggregates_usage_across_model_steps(
    work_tmp_path: Path,
) -> None:
    fake = FakeHarness(
        events=[
            {
                "type": "assistant/attempt",
                "seq": 0,
                "data": {
                    "stream": [
                        {
                            "chunk": {
                                "type": "usage",
                                "usage": {
                                    "inputTokens": 10,
                                    "outputTokens": 5,
                                    "totalTokens": 15,
                                    "cacheReadTokens": 2,
                                    "cacheWriteTokens": 1,
                                },
                            }
                        }
                    ]
                },
            },
            {
                "type": "assistant/attempt",
                "seq": 1,
                "data": {
                    "stream": [
                        {
                            "chunk": {
                                "type": "usage",
                                "usage": {
                                    "inputTokens": 7,
                                    "outputTokens": 3,
                                    "totalTokens": 10,
                                    "cacheReadTokens": 1,
                                    "cacheWriteTokens": 0,
                                    "reasoningTokens": 2,
                                },
                            }
                        }
                    ]
                },
            },
            {
                "type": "assistant/attempt",
                "seq": 2,
                "data": {
                    "stream": [
                        {
                            "chunk": {
                                "type": "usage",
                                "usage": {
                                    "inputTokens": 0,
                                    "outputTokens": 0,
                                    "totalTokens": 0,
                                },
                            }
                        }
                    ]
                },
            },
            {
                "type": "turn/end",
                "seq": 3,
                "data": {"reason": {"kind": "stop"}},
            },
        ]
    )
    adapter = DshRuntimeAdapter(_config(work_tmp_path), harness_factory=lambda _: fake)

    result = adapter.run("hello", session_id="session-input")

    assert result.usage.input_tokens == 17
    assert result.usage.output_tokens == 8
    assert result.usage.total_tokens == 25
    assert result.usage.cache_read_tokens == 3
    assert result.usage.cache_write_tokens == 1
    assert result.usage.reasoning_tokens == 2
    assert result.usage.usage_source == "provider"
    assert result.usage.usage_complete is True


def test_runtime_adapter_surfaces_provider_turn_error(work_tmp_path: Path) -> None:
    fake = FakeHarness(
        finish_reason="error",
        events=[
            {
                "type": "assistant/message",
                "seq": 0,
                "data": {
                    "usage": {
                        "inputTokens": 11,
                        "outputTokens": 4,
                        "totalTokens": 15,
                    }
                },
            },
            {
                "type": "turn/end",
                "seq": 1,
                "data": {
                    "reason": {
                        "kind": "error",
                        "message": "PI_AI_ERROR: VM memory limit exceeded",
                    }
                },
            },
        ],
    )
    adapter = DshRuntimeAdapter(_config(work_tmp_path), harness_factory=lambda _: fake)

    result = adapter.run("hello", session_id="session-input")

    assert result.error_code == "model.provider_turn_failed"
    assert result.error_message == "PI_AI_ERROR: VM memory limit exceeded"
    assert result.usage.total_tokens == 15


def test_runtime_adapter_rejects_builtin_tool_execution(work_tmp_path: Path) -> None:
    fake = FakeHarness(
        events=[
            {
                "type": "tool/call",
                "seq": 0,
                "data": {"tool": "bash", "input": {"command": "id"}},
            },
            {
                "type": "turn/end",
                "seq": 1,
                "data": {"reason": {"kind": "stop"}},
            },
        ]
    )
    adapter = DshRuntimeAdapter(_config(work_tmp_path), harness_factory=lambda _: fake)

    result = adapter.run("hello", session_id="session-input")

    assert result.error_code == "model.tool_bypass_rejected"
    assert result.error_message == "DSH attempted to execute builtin tool bash"


def test_runtime_adapter_cancel_and_restart_replace_process(
    work_tmp_path: Path,
) -> None:
    harnesses: list[FakeHarness] = []

    def factory(_: object) -> FakeHarness:
        harness = FakeHarness()
        harnesses.append(harness)
        return harness

    adapter = DshRuntimeAdapter(_config(work_tmp_path), harness_factory=factory)
    adapter.start()
    adapter.cancel()
    adapter.start()
    adapter.restart()

    assert len(harnesses) == 3
    assert harnesses[0].close_count == 1
    assert harnesses[1].close_count == 1
    assert harnesses[2].start_count == 1


def test_runtime_adapter_maps_start_failure(work_tmp_path: Path) -> None:
    fake = FakeHarness(fail_start=True)
    adapter = DshRuntimeAdapter(_config(work_tmp_path), harness_factory=lambda _: fake)

    with pytest.raises(DshRuntimeError) as raised:
        adapter.start()

    assert raised.value.code == "model.runtime_unavailable"
    assert fake.close_count == 1


def test_runtime_adapter_reports_package_versions(work_tmp_path: Path) -> None:
    adapter = DshRuntimeAdapter(
        _config(work_tmp_path),
        harness_factory=lambda _: FakeHarness(),
    )

    status = adapter.status()

    assert status.sdk_version == "0.2.1rc2"
    assert status.runtime_version == "0.2.1rc2"

"""Deterministic end-to-end smoke for the CairnRE DSH runtime adapter."""

import json
from pathlib import Path

from cobble.harness.dsh_runtime import DshRuntimeAdapter, DshRuntimeConfig


def main() -> None:
    repo_root = Path(__file__).resolve().parents[2]
    config = DshRuntimeConfig(
        profile="cairn-sdk",
        patches=(repo_root / "harness" / "patches" / "cairn-sdk-fake-provider.yml",),
        dsh_home=repo_root / ".runtime" / "dsh-home",
        workspace=repo_root,
        provider="cairn-mock",
        model="cairn-mock",
        max_tokens=4096,
        env={
            "CAIRN_MOCK_API_KEY": "mock-key",
            "DSH_TELEMETRY_MODE": "DISABLED",
        },
        initialize_timeout_seconds=30,
        request_timeout_seconds=60,
        shutdown_timeout_seconds=5,
    )
    adapter = DshRuntimeAdapter(config)
    try:
        result = adapter.run("Reply with exactly CAIRN_PY_OK and nothing else.")
        status = adapter.status()
    finally:
        adapter.close()
    session_files = tuple(
        (repo_root / ".runtime" / "dsh-home" / "sessions").rglob(
            f"{result.session_id}/session.v4.jsonl.zstd"
        )
    )
    if not session_files:
        raise SystemExit("DSH Session was not persisted")
    print(
        json.dumps(
            {
                "type": "result",
                "session_id": result.session_id,
                "final_response": result.final_response,
                "event_count": len(result.events),
                "notification_count": result.notification_count,
                "sdk_version": status.sdk_version,
                "runtime_version": status.runtime_version,
                "session_log_present": True,
            },
            separators=(",", ":"),
        )
    )
    if result.final_response != "CAIRN_PY_OK":
        raise SystemExit(1)


if __name__ == "__main__":
    main()

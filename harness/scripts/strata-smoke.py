"""Run one real DSH turn through the pinned local Strata route."""

import json
from pathlib import Path

from cobble.harness.dsh_runtime import DshRuntimeAdapter, DshRuntimeConfig


def main() -> None:
    repo_root = Path(__file__).resolve().parents[2]
    config = DshRuntimeConfig(
        profile="cobble-sdk",
        patches=(repo_root / "harness" / "patches" / "cobble-strata.yml",),
        dsh_home=repo_root / "var" / "dsh-home",
        workspace=repo_root,
        provider="local-strata",
        model="strata",
        reasoning_effort="minimal",
        max_tokens=128,
        env={
            "COBBLE_STRATA_API_KEY": "cobble-local-placeholder",
            "DSH_TELEMETRY_MODE": "DISABLED",
        },
        initialize_timeout_seconds=60,
        request_timeout_seconds=300,
        shutdown_timeout_seconds=10,
    )
    adapter = DshRuntimeAdapter(config)
    try:
        result = adapter.run(
            "Reply with exactly COBBLE_STRATA_OK and nothing else."
        )
        status = adapter.status()
    finally:
        adapter.close()

    print(
        json.dumps(
            {
                "type": "result",
                "session_id": result.session_id,
                "final_response": result.final_response,
                "finish_reason": result.finish_reason,
                "event_count": len(result.events),
                "notification_count": result.notification_count,
                "provider": status.provider,
                "model": status.model,
                "sdk_version": status.sdk_version,
                "runtime_version": status.runtime_version,
            },
            separators=(",", ":"),
        )
    )
    if result.final_response != "COBBLE_STRATA_OK":
        raise SystemExit(
            f"unexpected Strata response: {result.final_response!r}"
        )


if __name__ == "__main__":
    main()

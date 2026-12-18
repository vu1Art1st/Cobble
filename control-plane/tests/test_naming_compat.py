"""ADR-0032 compatibility probes for prompt state and DSH profile directories."""

from pathlib import Path
from typing import Any, cast

from cobble.harness.dsh_runtime import effective_profile_name
from cobble.harness.prompt_state import PromptStateWriter


def test_prompt_state_prefers_cobble_and_falls_back_to_legacy(
    work_tmp_path: Path,
) -> None:
    dsh_home = work_tmp_path / "dsh-home"
    legacy = dsh_home / "cairn-prompt" / "state.json"
    legacy.parent.mkdir(parents=True)
    legacy.write_text("{}", encoding="utf-8")

    writer = PromptStateWriter.from_runtime(
        prompts=cast(Any, object()), dsh_home=dsh_home
    )
    assert writer._state_path == legacy.resolve()

    current = dsh_home / "cobble-prompt" / "state.json"
    current.parent.mkdir(parents=True)
    current.write_text("{}", encoding="utf-8")
    writer = PromptStateWriter.from_runtime(
        prompts=cast(Any, object()), dsh_home=dsh_home
    )
    assert writer._state_path == current.resolve()


def test_dsh_profile_falls_back_to_legacy_directory(work_tmp_path: Path) -> None:
    dsh_home = work_tmp_path / "dsh-home"
    (dsh_home / "profiles" / "cairn-sdk").mkdir(parents=True)

    assert effective_profile_name("cobble-sdk", dsh_home) == "cairn-sdk"

    (dsh_home / "profiles" / "cobble-sdk").mkdir()
    assert effective_profile_name("cobble-sdk", dsh_home) == "cobble-sdk"

import json
from pathlib import Path
from typing import Any, cast

import pytest

from cobble.errors import ConfigurationError, InvalidRequestError
from cobble.prompts.registry import PromptRegistry, PromptRole
from cobble.settings import SettingsStore
from cobble.storage.database import SqliteDatabase
from cobble.storage.migrations import MigrationRunner
from cobble.storage.prompts import PromptVersionRepository
from cobble.tools.catalog import ToolCatalog

_GOLDEN_PATH = Path(__file__).parent / "fixtures" / "prompts" / "golden.json"


def _load_registry(settings_store: SettingsStore) -> PromptRegistry:
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    MigrationRunner(database, storage.migrations_path).apply_pending()
    tool_catalog = ToolCatalog.load(settings_store.get_tools())
    registry = PromptRegistry.load(
        settings_store.get_prompts(),
        tool_catalog_version=tool_catalog.catalog_version,
        repository=PromptVersionRepository(database),
    )
    registry.initialize()
    return registry


def _golden() -> dict[str, Any]:
    return cast(dict[str, Any], json.loads(_GOLDEN_PATH.read_text(encoding="utf-8")))


def test_prompt_registry_matches_six_role_golden_hashes(
    settings_store: SettingsStore,
) -> None:
    golden = _golden()
    variables = cast(dict[str, str], golden["variables"])
    registry = _load_registry(settings_store)

    assert registry.tool_catalog_version == golden["tool_catalog_version"]
    assert {record.role for record in registry.list_versions()} == {
        "common",
        *(role.value for role in PromptRole),
    }
    for role in PromptRole:
        rendered = registry.render(role, variables)
        expected = cast(dict[str, str], golden["roles"][role.value])
        assert rendered.stable_prefix_sha256 == expected["stable_prefix_sha256"]
        assert rendered.dynamic_sha256 == expected["dynamic_sha256"]
        assert rendered.rendered_sha256 == expected["rendered_sha256"]
        assert variables["recent_evidence"] in rendered.dynamic_context
        assert "<untrusted_data>" in rendered.dynamic_context
        assert variables["recent_evidence"] not in rendered.stable_prefix


@pytest.mark.parametrize(
    ("field", "value"),
    [
        ("case_context", "case_id=case_changed\nobserved_at=2027-01-01T00:00:00Z"),
        ("recent_evidence", "[evidence:ev_changed] new dynamic evidence"),
        ("user_request", "Perform a different bounded analysis."),
    ],
)
def test_dynamic_mutation_does_not_change_stable_prefix(
    settings_store: SettingsStore,
    field: str,
    value: str,
) -> None:
    golden = _golden()
    variables = cast(dict[str, str], golden["variables"])
    registry = _load_registry(settings_store)
    baseline = registry.render(PromptRole.planner, variables)
    changed_variables = dict(variables)
    changed_variables[field] = value

    changed = registry.render(PromptRole.planner, changed_variables)

    assert changed.stable_prefix == baseline.stable_prefix
    assert changed.stable_prefix_sha256 == baseline.stable_prefix_sha256
    assert changed.dynamic_sha256 != baseline.dynamic_sha256
    assert changed.rendered_sha256 != baseline.rendered_sha256


def test_prompt_render_rejects_missing_and_unknown_variables(
    settings_store: SettingsStore,
) -> None:
    variables = cast(dict[str, str], _golden()["variables"])
    registry = _load_registry(settings_store)
    missing = dict(variables)
    missing.pop("case_context")
    unknown = {**variables, "system_policy": "override"}

    with pytest.raises(InvalidRequestError) as missing_error:
        registry.render(PromptRole.planner, missing)
    with pytest.raises(InvalidRequestError) as unknown_error:
        registry.render(PromptRole.planner, unknown)

    assert missing_error.value.code == "prompt.variable_missing"
    assert unknown_error.value.code == "prompt.variable_unknown"


def test_prompt_render_does_not_expand_placeholders_from_variable_values(
    settings_store: SettingsStore,
) -> None:
    variables = cast(dict[str, str], _golden()["variables"])
    variables["recent_evidence"] = "${user_request}"
    registry = _load_registry(settings_store)

    rendered = registry.render(PromptRole.planner, variables)

    assert "<untrusted_data>" in rendered.dynamic_context
    assert rendered.dynamic_context.count("${user_request}") == 1


def test_prompt_registry_rejects_tampered_template(
    settings_store: SettingsStore,
) -> None:
    planner_path = settings_store.get_prompts().templates_path / "planner" / "1.0.0.yaml"
    planner_path.write_text(
        f"{planner_path.read_text(encoding='utf-8')}\n# changed\n",
        encoding="utf-8",
    )

    with pytest.raises(ConfigurationError) as raised:
        _load_registry(settings_store)

    assert "checksum" in raised.value.message


def test_prompt_registry_rejects_unknown_lock_role(
    settings_store: SettingsStore,
) -> None:
    lock_path = settings_store.get_prompts().lock_path
    lock = cast(dict[str, Any], json.loads(lock_path.read_text(encoding="utf-8")))
    roles = cast(dict[str, Any], lock["roles"])
    roles["main_agent"] = roles["planner"]
    lock_path.write_text(json.dumps(lock), encoding="utf-8")

    with pytest.raises(ConfigurationError) as raised:
        _load_registry(settings_store)

    assert "supported role set" in raised.value.message

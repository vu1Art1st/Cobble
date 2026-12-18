import sqlite3
from pathlib import Path

import pytest
from fastapi.testclient import TestClient
from pydantic import ValidationError

from cobble.app import create_app
from cobble.context import ContextPolicyCatalog, ContextPolicyValues, ContextState
from cobble.errors import ConfigurationError
from cobble.settings import SettingsStore
from cobble.storage.context_policies import ContextPolicyRepository
from cobble.storage.database import SqliteDatabase
from cobble.storage.migrations import MigrationRunner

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


def _catalog(settings_store: SettingsStore) -> ContextPolicyCatalog:
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)
    MigrationRunner(database, storage.migrations_path).apply_pending()
    catalog = ContextPolicyCatalog.from_settings(
        settings_store.get_context_policy(),
        repository=ContextPolicyRepository(database),
    )
    catalog.initialize()
    return catalog


def test_context_policy_budget_watermarks(
    settings_store: SettingsStore,
) -> None:
    policy = _catalog(settings_store).active().policy

    assert policy.input_budget_tokens == 27648
    assert policy.evaluate(policy.threshold_tokens(policy.warn_ratio) - 1) is ContextState.normal
    assert policy.evaluate(policy.threshold_tokens(policy.warn_ratio)) is ContextState.summarize
    assert policy.evaluate(policy.threshold_tokens(policy.compact_ratio)) is ContextState.compact
    assert policy.evaluate(policy.threshold_tokens(policy.trim_ratio)) is ContextState.trim
    assert policy.evaluate(policy.threshold_tokens(policy.block_ratio)) is ContextState.block
    assert policy.evaluate(policy.context_window * 2) is ContextState.block


def test_context_policy_rejects_unordered_watermarks(
    settings_store: SettingsStore,
) -> None:
    policy = _catalog(settings_store).active().policy
    invalid = policy.model_dump(mode="json", exclude={"schema_version", "version"})
    invalid["warn_ratio"] = 0.85

    with pytest.raises(ValidationError, match="watermarks"):
        ContextPolicyValues.model_validate(invalid)


def test_context_policy_rejects_tampered_seed(
    settings_store: SettingsStore,
) -> None:
    policy_path: Path = settings_store.get_context_policy().policy_path
    policy_path.write_text(
        f"{policy_path.read_text(encoding='utf-8')}\n# changed\n",
        encoding="utf-8",
    )
    storage = settings_store.get_storage()
    database = SqliteDatabase.from_settings(storage)

    with pytest.raises(ConfigurationError) as raised:
        ContextPolicyCatalog.from_settings(
            settings_store.get_context_policy(),
            repository=ContextPolicyRepository(database),
        )

    assert "checksum" in raised.value.message


def test_prompt_and_context_policy_api_append_immutable_revisions(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)
    with TestClient(app) as client:
        prompt_response = client.get("/api/v1/prompts")
        initial_response = client.get("/api/v1/settings/context-policy")
        initial = initial_response.json()
        update = {field: initial[field] for field in _POLICY_FIELDS}
        update["context_window"] = 65536
        update["actor"] = "local-operator"
        updated_response = client.put("/api/v1/settings/context-policy", json=update)
        active_response = client.get("/api/v1/settings/context-policy")
        invalid_update = dict(update)
        invalid_update["warn_ratio"] = 0.9
        invalid_response = client.put(
            "/api/v1/settings/context-policy",
            json=invalid_update,
        )
        database: SqliteDatabase = app.state.database
        with pytest.raises(sqlite3.IntegrityError), database.connect() as connection:
            connection.execute(
                "UPDATE prompt_versions SET status = 'retired' WHERE role = 'planner'"
            )
        with pytest.raises(sqlite3.IntegrityError), database.connect() as connection:
            connection.execute(
                "UPDATE context_policies SET created_by = 'rewritten' WHERE version = 2"
            )

    prompts = prompt_response.json()["prompts"]
    assert prompt_response.status_code == 200
    assert prompt_response.json()["tool_catalog_version"] == "2026-10-29.1"
    assert [item["role"] for item in prompts] == [
        "common",
        "planner",
        "device_worker",
        "static_worker",
        "network_worker",
        "summarizer",
        "reporter",
    ]
    assert all("template_json" not in item for item in prompts)
    assert prompts[1]["stable_prefix_sha256"] == (
        "a9b85f8d3ff1623d7fd09564b7ba943958dda704a358b18a2a9885ac66593d7c"
    )
    assert initial_response.status_code == 200
    assert initial["version"] == 2
    assert initial["input_budget_tokens"] == 27648
    assert updated_response.status_code == 200
    assert updated_response.json()["version"] == 3
    assert updated_response.json()["context_window"] == 65536
    assert updated_response.json()["created_by"] == "local-operator"
    assert active_response.json() == updated_response.json()
    assert invalid_response.status_code == 422

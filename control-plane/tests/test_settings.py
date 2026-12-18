import logging
import shutil
from pathlib import Path

import pytest

from cobble.errors import ConfigurationError
from cobble.settings import SettingsStore


def _write_config(work_tmp_path: Path, *, host: str = "127.0.0.1") -> Path:
    config_directory = work_tmp_path / "config"
    config_directory.mkdir()
    project_config = Path(__file__).resolve().parents[1] / "config"
    shutil.copy2(project_config / "tools.yaml", config_directory / "tools.yaml")
    shutil.copy2(project_config / "tools.lock.json", config_directory / "tools.lock.json")
    shutil.copytree(
        project_config / "frida-templates",
        config_directory / "frida-templates",
    )
    shutil.copy2(
        project_config / "frida-templates.lock.json",
        config_directory / "frida-templates.lock.json",
    )
    shutil.copytree(
        Path(__file__).resolve().parents[1] / "prompts" / "templates",
        config_directory.parent / "prompts" / "templates",
    )
    for name in ("prompts.lock.json", "context-policy.yaml", "context-policy.lock.json"):
        shutil.copy2(project_config / name, config_directory / name)
    config_file = config_directory / "app.yaml"
    config_file.write_text(
        f"""
schema_version: "1.0"
server:
  host: "{host}"
  port: 8765
  log_level: "info"
  access_log: false
storage:
  data_root: "../data"
  sqlite_path: "../data/cobble.sqlite3"
  migrations_path: "../migrations"
  busy_timeout_ms: 5000
  artifact_read_limit_bytes: 1048576
  artifact_ingest_limit_bytes: 8388608
  chunk_max_chars: 65536
  search_default_limit: 20
  search_max_limit: 100
events:
  keepalive_seconds: 15
  retry_ms: 3000
device:
  adb_executable: "adb"
  frida_executable: "frida.exe"
  frida_ps_executable: "frida-ps.exe"
  frida_server_path: "frida-server"
  frida_templates_path: "frida-templates"
  frida_templates_lock_path: "frida-templates.lock.json"
  frida_expected_version: "16.7.19"
  frida_server_sha256: null
  default_serial: "127.0.0.1:16384"
  adb_server_host: "127.0.0.1"
  adb_server_port: 5037
  emulator_host: "127.0.0.1"
  emulator_port: 16384
  frida_server_port: 47042
  frida_session_ready_seconds: 2.0
  frida_session_lease_seconds: 43200
  frida_java_smoke_timeout_seconds: 10.0
reverse:
  jadx_executable: "jadx"
  jadx_expected_version: "1.5.6"
  jadx_max_source_bytes: 1048576
tools:
  catalog_path: "tools.yaml"
  lock_path: "tools.lock.json"
prompts:
  templates_path: "../prompts/templates"
  lock_path: "prompts.lock.json"
context_policy:
  policy_path: "context-policy.yaml"
  lock_path: "context-policy.lock.json"
harness:
  enabled: false
  mode: "diagnostic"
  profile: "cobble-sdk"
  patches: []
  prompt_state_patch: null
  dsh_home: "."
  workspace: "."
  provider: "cobble-mock"
  model: "cobble-mock"
  reasoning_effort: null
  max_tokens: 4096
  initialize_timeout_seconds: 30
  request_timeout_seconds: 120
  shutdown_timeout_seconds: 5
""".lstrip(),
        encoding="utf-8",
    )
    return config_file


def test_settings_load_resolves_relative_paths(work_tmp_path: Path) -> None:
    config_file = _write_config(work_tmp_path)

    store = SettingsStore.load(config_file, environ={})

    storage = store.get_storage()
    assert storage.data_root == (work_tmp_path / "data").resolve()
    assert storage.sqlite_path == (work_tmp_path / "data" / "cobble.sqlite3").resolve()
    assert storage.migrations_path == (work_tmp_path / "migrations").resolve()
    assert store.get_tools().catalog_path == (config_file.parent / "tools.yaml").resolve()


def test_settings_environment_overrides_yaml(work_tmp_path: Path) -> None:
    config_file = _write_config(work_tmp_path)
    adb_executable = work_tmp_path / "adb.exe"
    frida_executable = work_tmp_path / "frida.exe"
    frida_ps_executable = work_tmp_path / "frida-ps.exe"
    frida_server = work_tmp_path / "frida-server"

    store = SettingsStore.load(
        config_file,
        environ={
            "COBBLE_SERVER_PORT": "9876",
            "COBBLE_STORAGE_BUSY_TIMEOUT_MS": "7500",
            "COBBLE_DEVICE_ADB_EXECUTABLE": str(adb_executable),
            "COBBLE_DEVICE_FRIDA_EXECUTABLE": str(frida_executable),
            "COBBLE_DEVICE_FRIDA_PS_EXECUTABLE": str(frida_ps_executable),
            "COBBLE_DEVICE_FRIDA_SERVER_PATH": str(frida_server),
            "COBBLE_DEVICE_DEFAULT_SERIAL": "127.0.0.1:16384",
            "COBBLE_DEVICE_EMULATOR_PORT": "16384",
            "COBBLE_REVERSE_JADX_EXPECTED_VERSION": "1.5.6",
        },
    )

    assert store.get_server().port == 9876
    assert store.get_storage().busy_timeout_ms == 7500
    assert store.get_device().adb_executable == adb_executable.resolve()
    assert store.get_device().frida_executable == frida_executable.resolve()
    assert store.get_device().frida_ps_executable == frida_ps_executable.resolve()
    assert store.get_device().frida_server_path == frida_server.resolve()
    assert store.get_device().default_serial == "127.0.0.1:16384"
    assert store.get_device().emulator_port == 16384
    assert store.get_reverse().jadx_expected_version == "1.5.6"


def test_legacy_cairnre_env_names_still_work_with_a_warning(
    work_tmp_path: Path, caplog: pytest.LogCaptureFixture
) -> None:
    config_file = _write_config(work_tmp_path)

    with caplog.at_level(logging.WARNING):
        store = SettingsStore.load(
            config_file, environ={"CAIRNRE_SERVER_PORT": "9876"}
        )

    assert store.get_server().port == 9876
    assert any(
        "CAIRNRE_SERVER_PORT" in record.getMessage()
        and "deprecated" in record.getMessage()
        for record in caplog.records
    )


def test_new_env_name_wins_when_both_prefixes_are_set(
    work_tmp_path: Path, caplog: pytest.LogCaptureFixture
) -> None:
    config_file = _write_config(work_tmp_path)

    with caplog.at_level(logging.WARNING):
        store = SettingsStore.load(
            config_file,
            environ={
                "COBBLE_SERVER_PORT": "9123",
                "CAIRNRE_SERVER_PORT": "9876",
            },
        )

    assert store.get_server().port == 9123
    assert any("COBBLE_SERVER_PORT wins" in record.getMessage() for record in caplog.records)


def test_new_database_name_falls_back_to_legacy_file_until_migrated(
    work_tmp_path: Path, caplog: pytest.LogCaptureFixture
) -> None:
    config_file = _write_config(work_tmp_path)
    data_root = work_tmp_path / "data"
    data_root.mkdir()
    legacy = data_root / "cairnre.sqlite3"
    legacy.write_bytes(b"legacy")

    with caplog.at_level(logging.WARNING):
        store = SettingsStore.load(config_file, environ={})

    assert store.get_storage().sqlite_path == legacy.resolve()
    assert any("legacy SQLite database" in record.getMessage() for record in caplog.records)

    current = data_root / "cobble.sqlite3"
    current.write_bytes(b"current")
    assert SettingsStore.load(config_file, environ={}).get_storage().sqlite_path == current.resolve()


def test_settings_rejects_non_loopback_host(work_tmp_path: Path) -> None:
    config_file = _write_config(work_tmp_path, host="0.0.0.0")

    with pytest.raises(ConfigurationError) as raised:
        SettingsStore.load(config_file, environ={})

    assert raised.value.code == "configuration.invalid"


def test_settings_rejects_sqlite_path_outside_data_root(work_tmp_path: Path) -> None:
    config_file = _write_config(work_tmp_path)
    content = config_file.read_text(encoding="utf-8").replace(
        "../data/cobble.sqlite3",
        "../outside.sqlite3",
    )
    config_file.write_text(content, encoding="utf-8")

    with pytest.raises(ConfigurationError) as raised:
        SettingsStore.load(config_file, environ={})

    assert "inside the configured data root" in raised.value.message


def test_settings_reports_missing_configuration_file(work_tmp_path: Path) -> None:
    with pytest.raises(ConfigurationError) as raised:
        SettingsStore.load(work_tmp_path / "missing.yaml", environ={})

    assert raised.value.code == "configuration.invalid"


def test_settings_rejects_agent_mode_without_prompt_state_patch(
    work_tmp_path: Path,
) -> None:
    config_file = _write_config(work_tmp_path)
    content = config_file.read_text(encoding="utf-8")
    content = content.replace("enabled: false", "enabled: true", 1)
    content = content.replace('mode: "diagnostic"', 'mode: "agent"', 1)
    config_file.write_text(content, encoding="utf-8")

    with pytest.raises(ConfigurationError) as raised:
        SettingsStore.load(config_file, environ={})

    assert "Prompt state patch" in raised.value.message

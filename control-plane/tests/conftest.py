import os
import shutil
import subprocess
from collections.abc import Iterator
from pathlib import Path
from uuid import uuid4

import pytest

from cobble.settings import SettingsStore


@pytest.fixture
def work_tmp_path() -> Iterator[Path]:
    work_root = (Path.cwd() / "data" / "pytest-work").resolve()
    work_root.mkdir(parents=True, exist_ok=True)
    case_directory = work_root / uuid4().hex
    case_directory.mkdir()
    try:
        yield case_directory
    finally:
        shutil.rmtree(case_directory, ignore_errors=True)


@pytest.fixture
def settings_store(work_tmp_path: Path) -> SettingsStore:
    config_directory = work_tmp_path / "config"
    migrations_directory = work_tmp_path / "migrations"
    data_directory = work_tmp_path / "data"
    config_directory.mkdir()
    shutil.copytree(
        Path(__file__).resolve().parents[1] / "migrations",
        migrations_directory,
    )
    shutil.copy2(
        Path(__file__).resolve().parents[1] / "config" / "tools.yaml",
        config_directory / "tools.yaml",
    )
    shutil.copy2(
        Path(__file__).resolve().parents[1] / "config" / "tools.lock.json",
        config_directory / "tools.lock.json",
    )
    shutil.copytree(
        Path(__file__).resolve().parents[1] / "config" / "frida-templates",
        config_directory / "frida-templates",
    )
    shutil.copy2(
        Path(__file__).resolve().parents[1] / "config" / "frida-templates.lock.json",
        config_directory / "frida-templates.lock.json",
    )
    shutil.copytree(
        Path(__file__).resolve().parents[1] / "prompts" / "templates",
        config_directory.parent / "prompts" / "templates",
    )
    for name in ("prompts.lock.json", "context-policy.yaml", "context-policy.lock.json"):
        shutil.copy2(
            Path(__file__).resolve().parents[1] / "config" / name,
            config_directory / name,
        )
    config_file = config_directory / "app.yaml"
    config_file.write_text(
        """
schema_version: "1.0"
server:
  host: "127.0.0.1"
  port: 8765
  log_level: "info"
  access_log: false
  # Local test runs are not production; the legacy-route key requirement is
  # exercised explicitly in tests/test_legacy_idempotency.py.
  require_idempotency_key: false
storage:
  data_root: "../data"
  sqlite_path: "../data/cobble.sqlite3"
  migrations_path: "../migrations"
  busy_timeout_ms: 2500
  artifact_read_limit_bytes: 1048576
  artifact_ingest_limit_bytes: 8388608
  chunk_max_chars: 65536
  search_default_limit: 20
  search_max_limit: 100
events:
  keepalive_seconds: 1
  retry_ms: 1000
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
  frida_session_ready_seconds: 0.1
  frida_session_lease_seconds: 3600
  frida_java_smoke_timeout_seconds: 0.2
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
    data_directory.mkdir()
    return SettingsStore.load(config_file, environ={})


_REPO_ROOT = Path(__file__).resolve().parents[2]
_CORE_BINARY = _REPO_ROOT / "bin" / "cobble"


@pytest.fixture(scope="session")
def core_binary() -> Path:
    """Provide the Cobble core binary, building it once when it is absent.

    Tests that drive core writes request this fixture so a checkout without a
    build skips them explicitly instead of failing obscurely.
    """

    if _CORE_BINARY.exists() and os.access(_CORE_BINARY, os.X_OK):
        return _CORE_BINARY
    go = _REPO_ROOT / "tools" / "bin" / "go"
    environment = dict(os.environ, GOFLAGS="-mod=vendor", GOPROXY="off")
    result = subprocess.run(
        [str(go), "build", "-o", str(_CORE_BINARY), "./cmd/cobble"],
        cwd=_REPO_ROOT,
        env=environment,
        capture_output=True,
        text=True,
        check=False,
    )
    if result.returncode != 0 or not _CORE_BINARY.exists():
        pytest.skip(f"bin/cobble is absent and could not be built: {result.stderr.strip()[:200]}")
    return _CORE_BINARY


@pytest.fixture(autouse=True)
def auth_disabled_for_legacy_tests(monkeypatch: pytest.MonkeyPatch) -> None:
    """Legacy control-plane tests exercise the pre-auth API surface.

    Authentication is enabled by default in production; tests that cover the
    security domain remove this variable explicitly and drive setup/login.
    """

    monkeypatch.setenv("COBBLE_AUTH_DISABLED", "1")


@pytest.fixture(autouse=True)
def core_database(monkeypatch: pytest.MonkeyPatch, work_tmp_path: Path) -> Path:
    """Give every test its own core database, never the developer's var/data one."""

    database = work_tmp_path / "core" / "cobble.db"
    database.parent.mkdir(parents=True, exist_ok=True)
    monkeypatch.setenv("COBBLE_DB", str(database))
    monkeypatch.setenv("COBBLE_BINARY", str(_CORE_BINARY))
    # Never let a test create or read the developer's real master key.
    monkeypatch.setenv("COBBLE_MASTER_KEY_FILE", str(work_tmp_path / "core" / "master.key"))
    return database

import json
from pathlib import Path

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.components.harness_control import HarnessControl
from cobble.settings import HarnessSettings, SettingsStore


def _enabled_settings(work_tmp_path: Path) -> HarnessSettings:
    dsh_home = work_tmp_path / "dsh-home"
    workspace = work_tmp_path / "workspace"
    dsh_home.mkdir()
    workspace.mkdir()
    patch = work_tmp_path / "profile.yml"
    patch.write_text("[]\n", encoding="utf-8")
    return HarnessSettings(
        enabled=True,
        mode="diagnostic",
        profile="cobble-sdk",
        patches=(patch,),
        prompt_state_patch=None,
        dsh_home=dsh_home,
        workspace=workspace,
        provider="cobble-mock",
        model="cobble-mock",
        reasoning_effort=None,
        max_tokens=4096,
        initialize_timeout_seconds=30,
        request_timeout_seconds=60,
        shutdown_timeout_seconds=5,
    )


def test_harness_diagnostics_reports_disabled_state(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        response = client.get("/api/v1/harness/diagnostics")

    body = response.json()
    assert response.status_code == 200
    assert body["state"] == "disabled"
    assert body["enabled"] is False
    assert body["running"] is False
    assert body["sdk_available"] is True
    assert {check["id"] for check in body["checks"]} >= {
        "harness.enabled",
        "sdk.import",
        "workspace",
        "dsh_home",
        "patches",
    }
    assert str(work_tmp_path) not in json.dumps(body)


def test_harness_diagnostics_reports_ready_paths(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    settings = _enabled_settings(work_tmp_path)
    control = HarnessControl.from_settings(settings)
    app = create_app(settings_store, harness_control_override=control)

    with TestClient(app) as client:
        response = client.get("/api/v1/harness/diagnostics")

    body = response.json()
    assert response.status_code == 200
    assert body["state"] == "ready"
    assert body["enabled"] is True
    assert body["mode"] == "diagnostic"
    assert all(check["status"] in {"ok", "warning"} for check in body["checks"])


def test_legacy_profile_directory_produces_a_migration_hint(
    settings_store: SettingsStore, work_tmp_path: Path
) -> None:
    settings = _enabled_settings(work_tmp_path)
    legacy = settings.dsh_home / "profiles" / "cairn-sdk"
    legacy.mkdir(parents=True)
    control = HarnessControl.from_settings(settings)
    app = create_app(settings_store, harness_control_override=control)

    with TestClient(app) as client:
        body = client.get("/api/v1/harness/diagnostics").json()

    checks = {check["id"]: check for check in body["checks"]}
    assert checks["profile"]["status"] == "warning"
    assert "legacy profile cairn-sdk" in checks["profile"]["message"]
    assert "harness/profiles/cobble-sdk" in checks["profile"]["hint"]
    assert body["state"] == "ready"

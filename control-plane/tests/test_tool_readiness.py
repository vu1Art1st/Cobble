import json
from pathlib import Path

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.tools.readiness import OfflineToolReadiness


def _manifest(work_tmp_path: Path) -> tuple[Path, Path]:
    root = work_tmp_path / "repo"
    tools = root / "tools"
    (tools / "bin").mkdir(parents=True)
    executable = tools / "bin" / "ready-tool"
    executable.write_text("#!/bin/sh\nexit 0\n", encoding="utf-8")
    executable.chmod(0o755)
    not_executable = tools / "bin" / "data-tool"
    not_executable.write_text("not executable\n", encoding="utf-8")
    not_executable.chmod(0o644)
    manifest = tools / "manifest.json"
    manifest.write_text(
        json.dumps(
            {
                "version": 1,
                "tools": [
                    {
                        "name": "ready",
                        "category": "general",
                        "command": ["tools/bin/ready-tool"],
                        "risk": "low",
                    },
                    {
                        "name": "missing",
                        "category": "network",
                        "command": ["tools/bin/missing-tool"],
                        "risk": "medium",
                    },
                    {
                        "name": "not-executable",
                        "category": "archive",
                        "command": ["tools/bin/data-tool"],
                        "risk": "medium",
                    },
                    {
                        "name": "invalid",
                        "category": "forensics",
                        "command": ["../outside-tool"],
                        "risk": "high",
                    },
                ],
            }
        ),
        encoding="utf-8",
    )
    return root, manifest


def test_offline_tool_readiness_reports_manifest_entrypoints(
    work_tmp_path: Path,
) -> None:
    root, manifest = _manifest(work_tmp_path)
    readiness = OfflineToolReadiness(manifest, root=root)

    snapshot = readiness.snapshot()

    assert snapshot.state == "degraded"
    assert snapshot.available is True
    assert snapshot.total == 4
    assert snapshot.ready == 1
    assert snapshot.unavailable == 3
    assert {tool.status for tool in snapshot.tools} == {
        "ready",
        "missing",
        "not_executable",
        "invalid",
    }
    assert str(root) not in repr(snapshot.tools)


def test_tool_readiness_api_uses_injected_manifest(
    settings_store: SettingsStore,
    work_tmp_path: Path,
) -> None:
    root, manifest = _manifest(work_tmp_path)
    app = create_app(
        settings_store,
        tool_readiness_override=OfflineToolReadiness(manifest, root=root),
    )

    with TestClient(app) as client:
        response = client.get("/api/v1/tools/readiness")

    body = response.json()
    assert response.status_code == 200
    assert body["state"] == "degraded"
    assert body["total"] == 4
    assert body["ready"] == 1
    assert body["unavailable"] == 3
    assert body["tools"][0] == {
        "name": "ready",
        "category": "general",
        "risk": "low",
        "entrypoint": "tools/bin/ready-tool",
        "status": "ready",
    }


def test_offline_tool_readiness_rejects_duplicate_names(
    work_tmp_path: Path,
) -> None:
    root, manifest = _manifest(work_tmp_path)
    payload = json.loads(manifest.read_text(encoding="utf-8"))
    payload["tools"].append(payload["tools"][0])
    manifest.write_text(json.dumps(payload), encoding="utf-8")

    snapshot = OfflineToolReadiness(manifest, root=root).snapshot()

    assert snapshot.state == "degraded"
    assert snapshot.available is False
    assert snapshot.error == "Offline tool manifest contains duplicate names"
    assert snapshot.tools == ()


def test_offline_tool_readiness_fails_safely_without_manifest(
    work_tmp_path: Path,
) -> None:
    readiness = OfflineToolReadiness(work_tmp_path / "missing.json")

    snapshot = readiness.snapshot()

    assert snapshot.state == "degraded"
    assert snapshot.available is False
    assert snapshot.error == "Offline tool manifest is missing or invalid"
    assert snapshot.tools == ()

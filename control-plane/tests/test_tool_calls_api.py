from io import BytesIO
from zipfile import ZIP_DEFLATED, ZipFile

from fastapi.testclient import TestClient
from pydantic import BaseModel

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.tools.catalog import ToolActionDefinition
from cobble.tools.contracts import ToolCallRequest, ToolExecutionOutput, ToolName


class FakeInstallHandler:
    def execute(
        self,
        *,
        request: ToolCallRequest,
        definition: ToolActionDefinition,
        arguments: BaseModel,
        run_id: str,
    ) -> ToolExecutionOutput:
        del definition, arguments, run_id
        return ToolExecutionOutput(
            summary="Installed test APK",
            facts={"installed": True, "case_id": request.case_id},
            raw_output=b'{"installed":true}',
            raw_mime_type="application/json",
            preview=("install: success",),
        )


def _apk_bytes() -> bytes:
    buffer = BytesIO()
    with ZipFile(buffer, "w", compression=ZIP_DEFLATED) as archive:
        archive.writestr("AndroidManifest.xml", b"binary-manifest")
        archive.writestr("classes.dex", b"dex\n035\x00")
    return buffer.getvalue()


def test_tool_call_api_uses_operator_identity(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "UI tool call", "scope": "CTF local sample"},
        ).json()
        response = client.post(
            "/api/v1/tool-calls",
            json={
                "case_id": case["id"],
                "tool": "case",
                "action": "status",
                "arguments": {},
                "idempotency_key": "ui-case-status",
            },
        )
        run = client.get(f"/api/v1/tool-runs/{response.json()['run_id']}").json()

    assert response.status_code == 200
    assert response.json()["status"] == "completed"
    assert run["requester"] == "local_ui"
    assert run["role"] == "operator"


def test_tool_call_api_rejects_client_supplied_role(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "Rejected role", "scope": "CTF local sample"},
        ).json()
        response = client.post(
            "/api/v1/tool-calls",
            json={
                "case_id": case["id"],
                "tool": "case",
                "action": "status",
                "arguments": {},
                "idempotency_key": "ui-rejected-role",
                "role": "admin",
            },
        )

    assert response.status_code == 422
    assert response.json()["error"]["code"] == "request.validation_failed"


def test_ui_install_approval_replays_the_same_run(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    app.state.tool_broker._handlers[(ToolName.device, "install")] = FakeInstallHandler()

    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases",
            json={"name": "UI install", "scope": "CTF local sample"},
        ).json()
        artifact = client.post(
            f"/api/v1/cases/{case['id']}/artifacts/apk",
            params={"filename": "authorized.apk"},
            content=_apk_bytes(),
            headers={"Content-Type": "application/vnd.android.package-archive"},
        ).json()
        request = {
            "case_id": case["id"],
            "tool": "device",
            "action": "install",
            "arguments": {"artifact_id": artifact["id"]},
            "idempotency_key": "ui-install-approved",
        }
        pending = client.post("/api/v1/tool-calls", json=request)
        approval = client.get(
            "/api/v1/approvals",
            params={"case_id": case["id"], "status": "pending"},
        ).json()["approvals"][0]
        decision = client.post(
            f"/api/v1/approvals/{approval['id']}/decision",
            json={
                "decision": "approved",
                "actor": "local-operator",
                "reason": "Authorized APK install",
                "arguments_sha256": approval["arguments_sha256"],
            },
        )
        completed = client.post("/api/v1/tool-calls", json=request)
        run = client.get(f"/api/v1/tool-runs/{completed.json()['run_id']}").json()

    assert pending.status_code == 200
    assert pending.json()["status"] == "awaiting_approval"
    assert decision.status_code == 200
    assert completed.status_code == 200
    assert completed.json()["status"] == "completed"
    assert completed.json()["facts"]["installed"] is True
    assert run["status"] == "completed"

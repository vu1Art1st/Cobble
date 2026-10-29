from io import BytesIO
from zipfile import ZIP_DEFLATED, ZipFile

from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore


def _apk_bytes() -> bytes:
    buffer = BytesIO()
    with ZipFile(buffer, "w", compression=ZIP_DEFLATED) as archive:
        archive.writestr("AndroidManifest.xml", b"binary-manifest")
        archive.writestr("classes.dex", b"dex\n035\x00")
    return buffer.getvalue()


def _create_case(client: TestClient) -> str:
    response = client.post(
        "/api/v1/cases",
        json={"name": "Authorized APK", "scope": "CTF local sample"},
    )
    assert response.status_code == 201
    return str(response.json()["id"])


def test_apk_ingest_is_case_scoped_and_deduplicated(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)
    content = _apk_bytes()

    with TestClient(app) as client:
        case_id = _create_case(client)
        first = client.post(
            f"/api/v1/cases/{case_id}/artifacts/apk",
            params={"filename": "authorized.apk"},
            content=content,
            headers={"Content-Type": "application/vnd.android.package-archive"},
        )
        second = client.post(
            f"/api/v1/cases/{case_id}/artifacts/apk",
            params={"filename": "authorized-copy.apk"},
            content=content,
            headers={"Content-Type": "application/vnd.android.package-archive"},
        )
        listed = client.get("/api/v1/artifacts", params={"case_id": case_id})

    assert first.status_code == 201
    assert second.status_code == 201
    assert first.json()["id"] == second.json()["id"]
    assert first.json()["mime_type"] == "application/vnd.android.package-archive"
    assert first.json()["source_kind"] == "sample.apk"
    assert listed.json()["artifacts"] == [first.json()]


def test_apk_ingest_rejects_invalid_archive(settings_store: SettingsStore) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        case_id = _create_case(client)
        response = client.post(
            f"/api/v1/cases/{case_id}/artifacts/apk",
            params={"filename": "invalid.apk"},
            content=b"not-a-zip",
            headers={"Content-Type": "application/vnd.android.package-archive"},
        )

    assert response.status_code == 400
    assert response.json()["error"]["code"] == "artifact.apk_invalid"

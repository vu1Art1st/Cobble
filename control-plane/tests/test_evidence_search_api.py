from fastapi.testclient import TestClient

from cobble.app import create_app
from cobble.settings import SettingsStore
from cobble.storage.artifacts import ArtifactStore
from cobble.storage.evidence import EvidenceStore


def _create_case(client: TestClient, name: str) -> str:
    response = client.post(
        "/api/v1/cases",
        json={"name": name, "scope": "CTF local sample"},
    )
    assert response.status_code == 201
    return str(response.json()["id"])


def test_evidence_search_returns_case_scoped_snippets(
    settings_store: SettingsStore,
) -> None:
    app = create_app(settings_store)

    with TestClient(app) as client:
        case_id = _create_case(client, "JADX evidence")
        other_case_id = _create_case(client, "Other evidence")
        artifacts: ArtifactStore = app.state.artifact_store
        evidence = EvidenceStore(
            app.state.database,
            artifacts,
            settings_store.get_storage(),
        )
        artifact = artifacts.put_bytes(
            case_id=case_id,
            content=b'{"source":"class Target"}',
            mime_type="application/json",
            source_kind="tool.reverse",
        )
        other_artifact = artifacts.put_bytes(
            case_id=other_case_id,
            content=b'{"source":"class Target"}',
            mime_type="application/json",
            source_kind="tool.reverse",
        )
        reference = evidence.add_document(
            case_id=case_id,
            artifact_id=artifact.id,
            locator="jadx:class:com.example.Target",
            content="package com.example;\npublic class Target {}",
            note="Observed JADX source",
        )[0]
        evidence.add_document(
            case_id=other_case_id,
            artifact_id=other_artifact.id,
            locator="jadx:class:com.example.Target",
            content="package com.example;\npublic class Target {}",
            note="Other case",
        )
        response = client.get(
            "/api/v1/evidence/search",
            params={"case_id": case_id, "q": "Target"},
        )

    assert response.status_code == 200
    results = response.json()["results"]
    assert len(results) == 1
    assert results[0]["evidence_id"] == reference.id
    assert results[0]["artifact_id"] == artifact.id
    assert results[0]["locator"] == "jadx:class:com.example.Target"
    assert "public class Target" in results[0]["snippet"]

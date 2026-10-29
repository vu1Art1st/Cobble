# ADR-0022: APK Ingest, UI Tool Calls, and JADX Class Queries

> Status: accepted
> Date: 2026-10-26
> Owners: CairnRE maintainers
> Supersedes: ADR-0021 for the tool catalog version reference and JADX action arguments

## Context

The control plane can persist Artifacts and the ToolBroker can safely execute registered
actions, but the local UI has no bounded APK upload route and no operator execution route
for directly requested tools. `reverse.jadx_class` is registered in the catalog with a
class name only and has no handler.

Without a closed flow, an operator cannot upload an authorized sample, request an
approval-gated APK install from the Device page, or query a class from the same verified
sample.

## Decision

Add two REST contracts:

```text
POST /api/v1/cases/{case_id}/artifacts/apk?filename=<name>.apk
GET  /api/v1/artifacts?case_id=<case_id>
POST /api/v1/tool-calls
```

The APK upload body is bounded by
`storage.artifact_ingest_limit_bytes`, must have an `.apk` filename, and must be a readable
ZIP containing `AndroidManifest.xml` and at least one `classes*.dex`. The server stores
the body through `ArtifactStore`, records MIME type
`application/vnd.android.package-archive`, and uses `source_kind=sample.apk`.
No caller-supplied path is accepted.

The tool-call route constructs a `ToolCallRequest` with the fixed requester `local_ui`
and role `operator`. It does not accept a caller-supplied role or requester. All calls
still pass through ToolBroker catalog checks, argument models, approvals, leases,
Artifacts, and audit append.

`reverse.jadx_class` now requires a case-scoped `artifact_id` and `class_name`. The handler
verifies the APK MIME type and content hash, checks the configured exact JADX version,
runs JADX without a host shell or caller-controlled arguments, writes one temporary Java
source file below the data root, enforces `reverse.jadx_max_source_bytes`, and removes the
temporary file in all cases. The decompiled source becomes a ToolBroker Artifact; only a
bounded preview is returned to the UI.

The tool catalog version becomes `2026-10-26.5`, and both `tools.yaml` and
`tools.lock.json` must change together. Prompt golden hashes are regenerated because the
catalog version participates in the stable prefix.

## Alternatives considered

- Accept a local filesystem path for APK ingest. Rejected because it exposes arbitrary
  host paths and bypasses content-addressed Artifact storage.
- Let the Device page call ADB directly. Rejected because it bypasses ToolBroker approval,
  DeviceLane leases, and audit.
- Accept arbitrary JADX flags or JavaScript from the UI. Rejected because the action
  contract must remain semantic and bounded.
- Read decompiled JADX stdout directly. Rejected because JADX writes single-class source
  through a dedicated output file while logs use stdout/stderr.
- Add a multipart parser dependency for one endpoint. Rejected for this milestone; a raw
  bounded body with an explicit filename is sufficient for the local UI.

## Consequences

### Positive

- The local UI can complete APK ingest, approval-gated install, and JADX query without a
  shell or arbitrary path.
- APK identity, install input, and decompiled output share the same case-scoped Artifact
  and audit model.
- The JADX Java runtime is pinned through `mise`.

### Negative

- The synchronous local UI tool-call route can hold an HTTP request for the tool timeout.
- APK filenames are request metadata only; deduplicated Artifact identity remains the
  SHA256 and Artifact ID.
- JADX source output is capped at 1 MiB by default.

### Security and privacy

- Uploads and JADX inputs are case scoped and content verified.
- The tool-call route cannot elevate the caller role.
- APK install remains R2, single-use approval gated, and DeviceLane leased.
- JADX receives only fixed arguments and a verified Artifact path.
- Raw source is stored as an Artifact before a bounded preview reaches the UI.

## Migration and compatibility

No database migration is required. Existing Artifacts remain readable. Existing callers of
`reverse.jadx_class` must add `artifact_id`; the action had no handler before this ADR, so
no successful execution contract is broken.

`java = "liberica17-full-jdk"` is pinned in `mise.toml` because JADX 1.5.6 requires Java
11 or newer. The configured command remains `jadx`, resolved through `SettingsStore`.

## Verification

- API tests cover APK ingest, case isolation, deduplication, invalid ZIP rejection, and
  the fixed operator identity of UI tool calls.
- JADX handler tests cover success, version drift, bounded source output, and temporary
  file cleanup using a fake process runner.
- ToolBroker tests continue to cover approval, lease, idempotency, and Artifact creation.
- Live validation uses only the authorized `ModbusDroid.apk` sample.

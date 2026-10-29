# ADR-0006: Case audit hash chain and local export

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

Case, task, tool run, approval, and evidence records now exist across several tables and
Artifacts. A local reviewer needs an append-only case-level audit sequence that can detect
deletion, rewriting, or reordering, plus a portable export suitable for offline review.

The audit chain must not expose raw Artifact bytes or internal absolute paths through the
normal REST response. It complements, rather than replaces, detailed session and tool
records.

## Decision

Migration `0005_audit_chain` adds `audit_events` with a per-case monotonic `seq`,
canonical payload and payload SHA256, `prev_hash`, and `event_hash`. SQLite triggers reject
updates and deletes.

Event material includes event ID, case ID, sequence, schema version, kind, actor, payload,
payload hash, and creation time. The event hash is:

```text
SHA256(prev_hash_or_empty || canonical_event_material)
```

`GET /api/v1/audit/cases/{case_id}/verify` checks sequence continuity, previous hashes,
payload hashes, and recomputed event hashes.

`POST /api/v1/audit/cases/{case_id}/exports` writes a local bundle under:

```text
audit-exports/<case-id>-<timestamp>-<short-id>/
├── manifest.json
├── events.jsonl
└── verify-report.json
```

The API returns a relative export path and manifest hash, never an absolute path. Export
is created in a staging directory and atomically renamed.

Case creation, task creation, tool run lifecycle, approval decisions, and Artifact
creation append safe audit events at the component boundary. Raw Artifact content remains
content-addressed and is referenced by ID/hash only.

Audit events already written before a reviewed code change remain immutable. Schema or
material changes require a new audit version and migration.

## Alternatives considered

- Hash individual tables without a case-level sequence. Rejected because cross-record
  deletion and ordering would remain undetectable.
- Store full tool output in `audit_events`. Rejected because raw evidence belongs in
  Artifacts.
- Export a ZIP with credentials or absolute paths. Rejected because it increases accidental
  disclosure and is not needed for P0 portability.
- Automatically upload exports. Rejected because all audit data remains local unless the
  user explicitly moves it.

## Consequences

### Positive

- Case-level deletion, rewrite, and reordering can be detected offline.
- Exports contain manifests and hashes for independent verification.
- Audit payloads stay small and reference Artifacts by hash.

### Negative

- Business write and audit append are separate SQLite transactions at component boundaries.
  A crash between them can leave a business record without its planned audit event.
- Export directories require explicit user-managed retention and storage monitoring.

### Security and privacy

- Normal audit APIs never return absolute storage paths or raw Artifact bytes.
- Export directories remain inside the configured data root.
- Payloads are built from bounded identifiers and safe summaries.

## Migration and compatibility

`0005_audit_chain.sql` upgrades schema version 4 to 5. Its down script removes audit
events and triggers; other business tables and Artifact blobs remain.

## Verification

- Empty and populated chains verify successfully.
- Sequence gaps, modified payloads, and changed hashes fail verification.
- Append-only triggers reject update and delete.
- Export manifest hashes match bundle files and verification succeeds.
- API verify/export tests and all existing quality gates pass.

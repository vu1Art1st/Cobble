# ADR-0002: Case-scoped evidence and content-addressed artifacts

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

BE-01 established validated settings, SQLite transaction boundaries, and a checksummed
migration runner. The next backend milestone needs durable task records, raw artifact
storage, searchable evidence chunks, and case-scoped retrieval before API and Agent
workflows can depend on them.

Artifact bytes must live outside SQLite and be deduplicated by SHA256. At the same time,
evidence search and retrieval must never let one case discover another case's metadata or
content. A globally unique artifact row would either duplicate metadata across cases or
make case ownership ambiguous.

## Decision

Migration `0002_data_evidence` adds `tasks`, `artifacts`, `chunks`, `chunks_fts`, and
`evidence_refs`.

Artifact blobs use the relative layout:

```text
artifacts/blobs/sha256/<first-two>/<next-two>/<full-sha256>
```

Physical blobs are shared by SHA256, but every case receives its own `artifacts` row.
The database enforces `UNIQUE(case_id, sha256)`, not a global unique SHA256. Artifact
lookups always require both `case_id` and `artifact_id`.

Blob writes use a temporary file in the destination directory followed by atomic
`os.replace`. Existing blobs are re-hashed before reuse. Reads reject paths outside the
configured data root and verify the content hash again.

`chunks` are append-only. FTS rows are synchronized by SQLite triggers, and every search
query includes an exact `case_id` predicate inside the storage layer. Callers cannot
execute raw FTS SQL. Adjacent expansion always stays inside the same artifact and case.

The data layer exposes repositories only. REST and SSE contracts are intentionally not
changed in this milestone.

## Alternatives considered

- Store blobs in SQLite. Rejected because artifact content is the authoritative raw
  evidence source and can grow beyond safe database page-cache bounds.
- Use one global `artifacts` row per SHA256. Rejected because case ownership, deletion,
  and search isolation become ambiguous.
- Index chunks without an FTS trigger. Rejected because any missed repository path can
  leave stale or cross-case searchable content.
- Let callers submit FTS match expressions. Rejected because control characters and FTS
  syntax can create unstable or unexpectedly broad queries.
- Add evidence REST endpoints now. Deferred to the API milestone so this change stays
  focused on persistence and integrity behavior.

## Consequences

### Positive

- Artifact bytes are deduplicated without weakening case isolation.
- Search and expansion rules are centralized in `storage`.
- Chunk/FTS writes are atomic and protected by foreign keys.
- Future tool output can move into durable evidence without API redesign.

### Negative

- The same content read by two cases uses two metadata rows.
- Blob integrity checks trade CPU for deterministic local verification.
- FTS schema changes require rebuilding the virtual table.

### Security and privacy

- Artifact paths are never accepted from callers.
- Canonical path checks prevent traversal and symlink escape.
- Every FTS and artifact lookup requires a case ID.
- The raw evidence file remains authoritative; SQLite stores metadata and bounded chunks.

## Migration and compatibility

`0002_data_evidence.sql` upgrades schema version 1 to 2. Its down script removes the new
tables and triggers before returning `user_version` to 1. Existing `cases` rows remain
unchanged. Applying the down script deletes evidence metadata but does not delete
content-addressed blobs.

## Verification

- Artifact duplicate writes return existing case metadata and create one physical blob.
- The same blob can have separate case-scoped records without cross-case retrieval.
- FTS search covers class, function, shared library, URL, and package-name queries.
- Search and adjacent expansion reject cross-case access.
- Failed chunk inserts leave neither chunk nor FTS rows.
- `mise run check` and startup smoke tests must pass.

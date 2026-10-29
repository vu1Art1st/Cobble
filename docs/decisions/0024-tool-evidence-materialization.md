# ADR-0024: Tool Evidence Materialization and Case-Scoped Search

> Status: accepted
> Date: 2026-10-27
> Owners: CairnRE maintainers
> Supersedes: none

## Context

`reverse.jadx_class` stores raw JADX output as an Artifact, but it does not create an
Evidence reference or FTS chunk. The Device page can display a bounded source preview,
but the result cannot be opened from Evidence, searched later, or used by Context
Planning as observed evidence.

The control plane already has append-only `chunks`, `chunks_fts`, and `evidence_refs`
tables. What is missing is a controlled path from trusted tool output to those records.

## Decision

Extend `ToolExecutionOutput` with optional `ToolEvidenceDraft` entries. A handler may
provide trusted content, a semantic locator, a safe note, and evidence confidence.
ToolBroker persists these drafts only after the tool output Artifact and SHA256 exist.

`EvidenceStore.add_document` atomically:

- splits content by the configured `chunk_max_chars`;
- inserts append-only chunks and lets SQLite triggers populate FTS;
- creates one explicit Evidence reference per chunk;
- preserves the configured locator with `#chunk-N` suffixes when multiple chunks exist.

ToolBroker adds `evidence_id` and `evidence_ids` to the tool result facts. A terminal
idempotent replay returns the same evidence IDs and does not create duplicates.

`reverse.jadx_class` now emits decompiled source as an `observed` evidence draft with
locator `jadx:class:<class_name>`.

Add the read-only endpoint:

```text
GET /api/v1/evidence/search?case_id=<case_id>&q=<query>&limit=<n>
```

The route returns case-scoped snippets capped at 1000 characters, the originating
artifact ID, locator, rank, and the matching evidence ID when one exists. The exact
search route is declared before the dynamic evidence-detail route.

## Alternatives considered

- Let the JADX handler write directly to EvidenceStore. Rejected because the output
  Artifact ID is created by ToolBroker after the handler returns.
- Create evidence from the raw JSON Artifact after completion in the frontend. Rejected
  because UI must not mutate evidence or bypass ToolBroker.
- Return complete FTS chunks. Rejected because API responses must remain bounded.
- Add a database migration. Rejected because the existing append-only tables and FTS
  triggers already provide the required storage contract.

## Consequences

### Positive

- A successful JADX class query becomes an observed, searchable evidence record.
- Device, Evidence, and Context Planner now share one Evidence ID.
- Chunk and reference creation is atomic.

### Negative

- Large decompiled classes create multiple chunks and evidence references.
- Re-running the same semantic query with a new idempotency key creates new append-only
  chunks and evidence, which is intentional for auditability.

### Security and privacy

- Only trusted handler drafts can materialize evidence.
- Search always filters by `case_id`.
- API snippets are bounded and do not expose absolute paths.
- Artifact hash verification remains required before evidence creation.

## Migration and compatibility

No database migration is required. Existing tools that provide no evidence drafts retain
their current behavior. `GET /api/v1/evidence/search` is additive; existing list/detail
and artifact-content endpoints remain compatible.

The tool catalog version does not change because action names and argument schemas are
unchanged.

## Verification

- Broker tests prove an output handler creates a searchable observed reference linked to
  the tool Artifact and exposes `evidence_id` in result facts.
- API tests prove FTS search is case scoped and returns bounded snippets.
- JADX handler tests prove source content and semantic locator enter the evidence draft.

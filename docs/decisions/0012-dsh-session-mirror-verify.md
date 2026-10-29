# ADR-0012: DSH Session mirror verification API

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

The Session mirror stores a per-session hash chain, but clients need a deterministic way to
check that the mirrored sequence was not deleted, reordered, or rewritten before relying on
those metadata rows.

## Decision

Add:

```text
GET /api/v1/harness/sessions/{session_id}/verify
```

Verification first performs an incremental mirror of the existing Session source. It then
checks:

1. Sequence starts at 0 and is contiguous.
2. First `prev_hash` is null and later values match the previous event hash.
3. Every stored event hash recomputes from session ID, sequence, type, time, payload hash,
   and safe metadata.
4. The Session cursor matches the last mirrored event.

The response contains `ok`, event count, last sequence/hash, first bad sequence, and a stable
reason. It never returns event payloads or source paths.

## Alternatives considered

- Trust SQLite without verification. Rejected because manual edits and storage corruption
  must be detectable.
- Verify only sequence numbers. Rejected because reordered or edited metadata would pass.
- Return the raw mismatch. Rejected because errors may include sensitive values.

## Consequences

### Positive

- Mirror integrity is independently checkable by API.
- Verification also catches newly appended source events before checking.

### Negative

- Verification reads and decompresses the full Session source each call.
- P0 stores payload hashes, not body bytes, so source-body validation requires the source
  file and a fresh mirror comparison.

### Security and privacy

- Verification responses expose only chain state and a stable reason code.
- Source path and full event data remain internal.

## Migration and compatibility

No schema change. The route is additive and uses existing mirror tables.

## Verification

- Valid chains pass.
- Sequence gaps, previous-hash mismatches, and event-hash rewrites fail with a stable
  first-bad sequence.
- API verify tests confirm no sensitive prompt text is returned.

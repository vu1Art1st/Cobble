# ADR-0011: Incremental DSH Session v4 mirror

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

DSH Session Log is the authoritative model-visible history. CairnRE needs an incremental,
case-scoped mirror for audit and UI use, but the Session can contain full prompts, workspace
instructions, tool schemas, and absolute runtime context.

Session v4 compression uses concatenated zstd frames. The project also uses both headless
and SDK profiles, so the mirror must read multi-frame logs and tolerate active appends.

## Decision

Add `dsh_sessions`, `dsh_session_cursors`, and append-only `dsh_session_events`.

The mirror reads Session files only below `<dsh_home>/sessions`, validates the requested
Session ID, and requires a v4 Session header. It uses Python `zstandard` with
`read_across_frames=True`.

SQLite stores:

- Session identity and Session format version.
- Source relative path, source size, and SHA256.
- Mutable mirror cursor and coarse Session status.
- Event type, sequence, DSH event time, payload hash, safe metadata, and chain hashes.

SQLite does not store full prompt/message bodies or raw tool output. Those remain in the
controlled DSH Session file; the mirror stores hashes and redacted metadata only.

Mirror chain:

```text
event_hash = SHA256(previous_hash || canonical_json({
  session_id, seq, type, event_time_ms, payload_sha256, safe_meta
}))
```

Events are mirrored in sequence order. Gaps, duplicate sequence rewrites, source truncation,
header mismatch, or chain mismatch fail closed. Re-running the mirror is idempotent.

The turn API attempts to mirror the returned Session immediately. A missing Session file
returns zero mirrored events; an existing but invalid file fails the request. Explicit
mirror and read endpoints support recovery and background retry later.

API additions:

```text
POST /api/v1/harness/sessions/{session_id}/mirror
GET  /api/v1/harness/sessions/{session_id}
GET  /api/v1/harness/sessions/{session_id}/events
```

The event API returns only redacted metadata and hashes, never Session body text.

## Alternatives considered

- Store every Session event body in SQLite. Rejected because full prompts and tool output
  need encrypted exchange storage and belong outside normal business tables.
- Read only one zstd frame. Rejected because it loses all events after the header.
- Poll the whole file only from a background sweep. Rejected because turns and recovery need
  an explicit deterministic mirror command.
- Use the system `zstd` process for every read. Rejected because streaming, cross-platform
  packaging, and exception handling are simpler with the pinned Python binding.

## Consequences

### Positive

- Multiple concatenated zstd frames can be mirrored incrementally.
- Sensitive body text stays out of the normal SQLite evidence tables.
- Event sequence and hash-chain tampering are detectable.

### Negative

- The mirror cannot itself reconstruct prompt bodies; it must refer to the DSH Session file.
- Reading the full decompressed stream is simpler but less efficient than a compressed-byte
  cursor and can be optimized later.
- `dsh_sessions` metadata is mutable while its event log remains append-only.

### Security and privacy

- Session paths never enter API responses; only the relative source path is stored.
- Prompt and tool bodies are not returned by mirror APIs.
- Session IDs and files are constrained to the configured DSH home.
- Mirror failures are fail-closed.

## Migration and compatibility

`0006_dsh_session_mirror.sql` upgrades schema version 5 to 6. Its down script removes the
mirror tables and triggers. Existing task event logs and audit chains are unaffected.

## Verification

- Synthetic multi-frame zstd Session tests cover first mirror, idempotent replay, gaps, and
  source truncation.
- API tests cover mirror, status, redacted events, and turn-triggered mirroring.
- Real Python SDK fake-provider smoke mirrors a v4 Session.
- `scripts/check.ps1` and all existing DSH/spike tests pass.

# ADR-0010: Managed DSH runtime API

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

The official Python SDK and `DshRuntimeAdapter` pass the fake-provider spike. The FastAPI
control plane needs a bounded way to inspect, start, restart, cancel, resume, and run the
managed runtime without exposing subprocess or SDK details to the frontend.

DSH has no mid-turn cancel. Cancellation must therefore close the runtime process and let a
later start/resume operation recover durable Session state.

## Decision

Add additive harness endpoints:

```text
GET  /api/v1/harness/status
POST /api/v1/harness/start
POST /api/v1/harness/restart
POST /api/v1/harness/cancel
POST /api/v1/harness/sessions/{session_id}/resume
POST /api/v1/harness/turns
```

The status projection contains enablement, running state, profile, provider/model, SDK and
runtime versions, and the last Session ID. It never contains environment variables,
credentials, patches, or absolute paths.

The turn request contains prompt text, an optional Session ID, and an optional timeout. The
response contains the final response, finish reason, event count, notification count, and
Session ID. Detailed Session events remain in DSH Session Log pending the mirror work.

Harness startup remains lazy for turns. The API can explicitly start or restart it. Cancel
closes the managed runtime because no wire cancellation exists. Application shutdown closes
the runtime.

Configuration is loaded through `SettingsStore`. The initial profile is project-local
`cairn-sdk` with the fake-provider patch. Production profiles can replace it without API
changes.

## Alternatives considered

- Return raw SDK events from turn responses. Rejected because events may contain full prompt
  and runtime paths; event details belong in the controlled Session mirror API.
- Keep cancellation as a no-op. Rejected because it would leave the runtime alive and
  misrepresent the stop action.
- Start the runtime during FastAPI startup. Rejected because status and configuration
  inspection should remain available when the heavy runtime is down.
- Configure the SDK in route handlers. Rejected because configuration must flow through
  `SettingsStore`.

## Consequences

### Positive

- Frontend and future orchestrator get a stable runtime lifecycle contract.
- Local fake-provider operation can be exercised without a real model.
- Runtime shutdown is deterministic.

### Negative

- A cancelled turn is not resumable mid-step; the caller must start a new turn.
- Synchronous turn execution occupies one FastAPI worker thread.

### Security and privacy

- Harness API remains loopback-only.
- Credentials stay in the process environment/secret source and never appear in status.
- Session details wait for the redacted mirror API.

## Migration and compatibility

This is an additive API. No SQLite schema change is required. The existing health and case
APIs are unchanged.

## Verification

- API tests use a fake harness controller for start, run, resume, cancel, restart, disabled,
  and failure paths.
- A separate official Python SDK smoke covers the real local runtime process.
- `scripts/check.ps1` and the DSH manifest check must pass.

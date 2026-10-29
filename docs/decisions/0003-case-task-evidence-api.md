# ADR-0003: Case, task, evidence REST and resumable task events

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

BE-02 established case-scoped persistence for tasks, artifacts, chunks, FTS search, and
evidence references. The control plane now needs a stable REST surface and a persisted
task event stream so the frontend and future Agent runtime can observe work without using
SQLite directly.

The documented evidence and artifact routes omit a case identifier. Allowing those routes
to resolve by ID alone would weaken the case isolation already enforced by storage. SSE
also needs an append-only source of truth so reconnects do not depend on an in-memory
queue.

## Decision

Migration `0003_task_events` adds append-only `session_events`. Each event has a
case-scoped task ID, monotonically increasing per-task `seq`, event kind, actor,
canonical JSON payload, payload SHA256, and creation time. Updates and deletes are
rejected by SQLite triggers.

The P0 API surface becomes:

```text
POST /api/v1/cases
GET  /api/v1/cases
GET  /api/v1/cases/{case_id}
POST /api/v1/cases/{case_id}/tasks
GET  /api/v1/tasks/{task_id}
GET  /api/v1/tasks/{task_id}/timeline
GET  /api/v1/tasks/{task_id}/events
GET  /api/v1/evidence?case_id=...
GET  /api/v1/evidence/{evidence_id}?case_id=...
GET  /api/v1/artifacts/{artifact_id}/content?case_id=...
```

Evidence and artifact reads require an explicit `case_id` query parameter. The URL shape
matches the backend plan while preserving the stronger storage isolation rule.

Task creation records only durable task state. It does not fabricate a `task.started`
event because no Agent turn has started. Timeline and SSE return persisted events when
later Agent or tool components append them.

SSE supports `Last-Event-ID` as the last delivered per-task sequence number. Events are
read from SQLite before being emitted, and clients reconnect from the persisted log.
Keepalive comments are not business events.

All domain and validation failures use the CairnRE error envelope with a request ID.
FastAPI's default validation response is wrapped rather than exposed directly.

## Alternatives considered

- Return evidence by ID without a case ID. Rejected because it weakens case isolation and
  encourages unsafe ID-only lookups.
- Keep SSE events in memory only. Rejected because reconnects and process restarts would
  lose event history.
- Create a synthetic `task.started` event during task creation. Rejected because it
  misrepresents runtime state.
- Add Agent execution in the same milestone. Rejected because DSH/model integration is a
  separate blocked work package.
- Expose raw SQLite rows. Rejected because API contracts would leak storage details.

## Consequences

### Positive

- The frontend can create and inspect cases and tasks through stable HTTP contracts.
- SSE recovery uses the same durable events used by the timeline.
- Evidence and artifact access preserve case scope.
- Validation and domain errors share one client-facing envelope.

### Negative

- `case_id` must be supplied on evidence/artifact reads.
- Event kinds are validated in the component layer rather than by a database `CHECK`, so
  adding a kind requires contract review and tests.
- Task creation alone does not produce a runtime event.

### Security and privacy

- SSE payloads are bounded summaries and never replace stored evidence.
- Local API remains loopback-only.
- Artifact content is returned only after a case-scoped metadata lookup.
- Validation errors do not echo request bodies, tokens, or absolute paths.

## Migration and compatibility

`0003_task_events.sql` upgrades schema version 2 to 3 and only adds the event log.
`0003_task_events.down.sql` removes its triggers and table while preserving cases, tasks,
artifacts, chunks, and evidence references. Existing event consumers must tolerate
unknown future `kind` values after a contract update.

## Verification

- API tests create, list, and read cases and tasks through HTTP.
- Unknown fields return the standard error envelope with a request ID.
- Timeline events remain ordered and append-only.
- SSE returns events after `Last-Event-ID`.
- Evidence and artifact reads reject missing or mismatched case IDs.
- Migration apply, checksum verify, rollback, and reapply tests pass.
- Startup smoke test and `scripts/check.ps1` pass.

# ADR-0025: Frida Session Inspection API

> Status: accepted
> Date: 2026-10-27
> Owners: CairnRE maintainers
> Supersedes: none

## Context

Managed Frida sessions expose status, incremental output Artifacts, and template IDs
through ToolBroker actions, but the local UI and other control-plane consumers need
case-scoped read-only HTTP access.

## Decision

Add:

```text
GET /api/v1/frida/templates
GET /api/v1/frida/sessions?case_id=...
GET /api/v1/frida/sessions/{session_id}?case_id=...
GET /api/v1/frida/sessions/{session_id}/events?case_id=...
```

The APIs are read-only. They never start, stop, cancel, or mutate a session.

The events endpoint emits `frida.session` SSE snapshots at a configured bounded interval
and ends after the session reaches a terminal state.

Session queries require the case to exist and only return sessions whose immutable
`case_id` matches. The response includes status, template, package, target/CLI PIDs,
bounded output tail, and linked incremental Artifact IDs. It never exposes local
executable, log, or evidence paths.

Sessions remain process-local. The API reports only sessions owned by the current
CairnRE process; backend restart recovery is future work.

## Consequences

### Positive

- The frontend can render active/stopped Frida sessions without invoking tools.
- Template allowlist is discoverable without reading local files.
- Case isolation is enforced on every query.

### Negative

- Stopped sessions are lost on backend restart.
- API output is a bounded snapshot, not an SSE stream.

### Security and privacy

- No arbitrary path or process control is exposed.
- No raw credentials or absolute runtime paths are returned.

## Verification

- API tests cover template discovery, empty session lists, and unknown case rejection.
- Session manager tests cover list/detail projections and case-scoped lookup.

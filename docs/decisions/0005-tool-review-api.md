# ADR-0005: Tool run review and approval decision API

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

ToolBroker can persist approvals and runs, but a local operator currently has no HTTP
surface for reviewing them. Approval records must be visible before Agent execution is
enabled, and rejecting a request must not leave its run indefinitely in
`awaiting_approval`.

This API is intentionally review-only. Exposing direct tool execution would create a
second path around the future DSH Tool Runtime and needs a separate contract after the
Agent integration is defined.

## Decision

Add case-scoped review endpoints:

```text
GET  /api/v1/approvals?case_id=...&status=...
POST /api/v1/approvals/{approval_id}/decision
GET  /api/v1/tool-runs?case_id=...&limit=...
GET  /api/v1/tool-runs/{run_id}
```

Approval decisions are `approved` or `rejected` and require an actor and reason. Rejection
updates the bound run to `failed` in the same SQLite transaction as the approval decision,
with a safe `approval.rejected` error. Approval leaves the run in `awaiting_approval`
until the caller replays the original idempotency key through ToolBroker.

Tool run responses expose the normalized request, bounded result/error, status, risk,
timestamps, and elapsed time. They do not expose process command lines, internal absolute
paths, or raw Artifact bytes.

There is no `POST /api/v1/tools/execute` endpoint in P0. Tool execution remains an
internal Agent/DSH or future MCP Facade capability, always through ToolBroker.

## Alternatives considered

- Add a generic local execute endpoint. Rejected because it bypasses the planned DSH
  conversation, task authorization, and scope model.
- Let rejection leave the run awaiting approval. Rejected because the state would be
  misleading and consume retry logic.
- Return raw Artifact content with run details. Rejected because evidence reads already
  have a separate case-scoped route with integrity verification and size limits.

## Consequences

### Positive

- Approval queues can be displayed and decided through the local API.
- Rejections have deterministic run transitions.
- Tool execution remains a single trusted path.

### Negative

- The UI must still wait for Agent integration before it can initiate tool calls.
- Approval and execution remain two deliberate calls.

### Security and privacy

- Tool-run and approval lists require a case ID or approval ID.
- Error and result payloads are already bounded by ToolBroker.
- No process path, Shell command, or raw evidence is returned by the review API.

## Migration and compatibility

No schema change is required. The routes are additive and use the existing
`tool_runs`/`approvals` records introduced by ADR-0004.

## Verification

- A pending R2 approval appears in the case-scoped approval list.
- A rejection moves the run to failed and is visible through Tool Run REST.
- Approval and run details contain no raw Artifact bytes.
- Existing ToolBroker replay, SSE, migration, and startup tests continue to pass.

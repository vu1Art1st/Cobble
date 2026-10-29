# ADR-0004: ToolBroker approvals, leases, and external process boundary

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

CairnRE now exposes case, task, evidence, and event APIs, but it does not yet have the
single execution boundary required by the project rules. Tool calls must be constrained
to registered tool/action pairs, validated twice, tied to an idempotency key, persisted
before execution, and linked to Artifacts. High-risk device operations require an
explicit approval record, while device writers require a single-writer lease.

This milestone can proceed without a model, real ADB, Frida, or a physical device. The
Broker and process wrapper can be verified with fake handlers and fake executables.

## Decision

Migration `0004_tool_broker` adds:

- `tool_runs` for immutable request hashes and mutable lifecycle status.
- `approvals` for pending, approved, rejected, consumed, and expired decisions.
- `tool_artifacts` for the ordered relationship between a run and stored Artifacts.
- `leases` for expiring single-writer lane ownership.

The checked-in `backend/config/tools.yaml` is the initial catalog and
`backend/config/tools.lock.json` pins its SHA256 and catalog version. Unknown tool/action
pairs fail before a run is created. Each action identifies its risk level, lane, writer
flag, argument model, timeout, and whether it is idempotent.

The initial catalog implements a minimal action set across all six model-facing tools:

```text
case.status
device.info
device.install
frida.preflight
frida.start
reverse.jadx_class
network.summary
evidence.search
```

Only `case.status` and `evidence.search` receive built-in handlers in this milestone.
Other registered actions remain unavailable until their REA, ADB, Frida, IDA, or network
adapters are implemented and reviewed.

Every `ToolCallRequest` requires an idempotency key. A second call with the same
case-scoped key returns the existing run instead of executing the handler again.

R2/R3 actions are bound to an approval fingerprint over tool, action, normalized
arguments, and case. Approval records are single-use. The Broker consumes an approved
record only when the matching request is replayed. Pending approvals return a structured
`awaiting_approval` result without running the handler.

Writer actions acquire a lane lease with an owner run ID and expiration. A conflicting
live lease is rejected. Lease release occurs in `finally`, including handler failure.

All external commands use `ExternalProcess`, which requires an exact allowlisted
executable path, argv arrays, a bounded working directory, timeout, output caps, and
process-tree termination. `shell=True` and command-string execution are prohibited.
No real executable is enabled in the initial tool catalog.

Raw handler output is stored as an Artifact before a bounded result envelope is returned.
The Broker does not expose arbitrary paths, URLs, Shell, PowerShell, Bash, or raw device
commands.

## Alternatives considered

- Put execution logic directly into API routes. Rejected because API remains a schema and
  error boundary.
- Let handlers decide whether to request approval. Rejected because approval policy must
  be centralized and independent of handler implementation.
- Treat approved records as permanently reusable. Rejected because R2/R3 approvals must
  not silently authorize future calls with different arguments.
- Use process-wide locks for DeviceLane. Rejected because restart recovery and ownership
  need persisted expiration.
- Enable real ADB/Frida handlers immediately. Rejected because it requires local tool
  decisions, device authorization, and real-device safety review.

## Consequences

### Positive

- Tool invocation has one idempotent, auditable path.
- High-risk calls cannot execute without a matching single-use approval.
- Device writers cannot overlap through separate tasks.
- Raw output retention precedes model-visible summaries.

### Negative

- Six additional tables and lifecycle states must be maintained.
- Registered but unimplemented actions fail explicitly until adapters are added.
- Approval replay requires the caller to retain the original idempotency key.

### Security and privacy

- The catalog lock prevents silent tool-risk changes.
- Argument fingerprints are case-bound and canonical.
- External commands use exact executable allowlists and no shell.
- Tool errors never include command strings, stack traces, secrets, or absolute paths.

## Migration and compatibility

`0004_tool_broker.sql` upgrades schema version 3 to 4. Its down script removes the new
approval, lease, run, and artifact-link tables. Existing cases, tasks, events, evidences,
and content-addressed blobs remain unchanged.

No public tool execution REST endpoint is added in this milestone. Tool execution is an
internal component until the Agent/DSH and approval UI contracts are ready.

## Verification

- Catalog lock mismatch and unknown action tests fail closed.
- Pydantic argument validation rejects unknown fields.
- Idempotent replay returns the original run and does not call the handler twice.
- R2 calls queue approval; approval is case-bound and single-use.
- DeviceLane lease conflict, expiration, and release are covered.
- ExternalProcess tests cover success, output truncation, timeout, nonzero exit, and
  cancellation.
- Raw output becomes an Artifact before result persistence.
- `scripts/check.ps1`, migration rollback, and startup smoke tests pass.

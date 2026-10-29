# ADR-0008: DSH runtime client boundary for the Python control plane

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

The project-local DSH runtime and fake provider are verified. The official TypeScript SDK
client starts the runtime, performs initialize, sends prompts, receives Session events and
status notifications, and shuts down cleanly.

CairnRE control plane is Python. DSH documentation identifies an official Python SDK with
the same wire protocol, but that Python package is not present in the current uv/Node
locks and its exact package name and release artifact have not been verified.

The DSH wire has no mid-turn cancel. Abandoning a turn requires closing the runtime
process; a subsequent turn needs a new runtime and may resume the persisted Session.

## Decision

Use the official Python SDK:

- `deepseek-harness-sdk==0.2.1rc2`
- `deepseek-harness-runtime-bin==0.2.1rc2`

The Python SDK owns the bundled runtime process and exposes initialize, prompt, Session
events, notifications, resume, and close. CairnRE wraps it in `DshRuntimeAdapter` and does
not maintain a second JSON-RPC implementation or a Node sidecar.

The SDK ships inline type metadata but no `py.typed` marker. The adapter uses narrow
`import-untyped` annotations on the official imports; strict mypy remains enabled for all
CairnRE code.

The adapter's `cancel()` closes the runtime because the wire has no mid-turn cancel. A
future turn starts a new runtime and resumes the persisted Session when needed.

## Alternatives considered

- Official DSH Python SDK, exact version and hash. Selected and verified.
- Official Node SDK sidecar. Reuses the verified client but adds one process and a small
  project-owned bridge protocol.
- Minimal Python JSON-RPC implementation. Rejected as default because it duplicates
  upstream teardown, notification, and protocol validation behavior.
- Continue using the standalone harness smoke scripts as the production integration.
  Rejected because they do not provide lifecycle and event APIs to FastAPI components.

## Consequences

### Positive

- Preserves the official client implementation and protocol behavior.
- Keeps DSH version and runtime lifecycle explicit.

### Negative

- Python SDK distribution must be located and supply-chain verified.
- A Node sidecar adds one child process and a bridge contract.

### Security and privacy

- Runtime environment remains allowlisted.
- Session events are bounded and treated as untrusted for API projection.
- No Provider credential is passed to the harness smoke tools.

## Migration and compatibility

No schema or API change is required for the adapter itself. The installed TypeScript SDK
client remains a test probe and does not become the production runtime path.

## Verification

- `scripts/dsh-python-sdk-smoke.ps1` passes initialize, fake prompt, events, notifications,
  idle, and shutdown.
- The adapter unit tests cover start, run, resume, cancel, restart, status, and error
  mapping.
- Exact SDK and Windows runtime wheel hashes are recorded in the Python SDK manifest.
- `scripts/check.ps1` and the deterministic DSH spike remain mandatory.

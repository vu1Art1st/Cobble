# ADR-0021: Managed Frida Sessions

> Status: accepted
> Date: 2026-10-26
> Owners: CairnRE maintainers
> Supersedes: ADR-0020 for persistent Frida session behavior

## Context

ADR-0020 added bounded one-shot ADB and Frida handlers. It deliberately rejected
persistent Frida spawn and attach sessions because the ToolBroker lifecycle did not yet
have child-session ownership.

The next stage needs:

- application enumeration through `frida-ps`;
- managed spawn and attach sessions;
- explicit stop and cancellation;
- a DeviceLane lease that remains owned for the full session lifetime.

## Decision

Add seven catalog actions:

```text
frida.ps
frida.spawn
frida.spawn_template
frida.attach
frida.stop
frida.session
frida.java_smoke
```

`frida.ps` is R1 read-only and uses the configured `frida-ps` executable with JSON
output.

`frida.spawn` and `frida.attach` are R2 writer actions. They require approval and
DeviceLane acquisition. The handler receives its Tool Run ID, starts a managed Frida CLI
process, extends the same lease to the configured session TTL, and returns
`retain_writer_lease=true`. ToolBroker does not release the lease after completion.

`frida.spawn_template` has the same lifecycle as `spawn`, but selects one template ID
from the checksum-locked allowlist.

Sessions have the form `fs_<32 hex>`. The manager allows one active session per device
serial. Reusing a device while a session is active fails with
`device.frida_session_conflict`.

`frida.stop` is R2 but not a writer in the catalog. It requires approval, does not acquire
a second lease, stops the managed Frida CLI process tree, and releases the original
session lease.

`frida.session` is R1 read-only and returns session status, the latest bounded output, and
incremental Artifact references.

`frida.java_smoke` is a bounded R2 one-shot operation. It runs the locked
`java_smoke.js` template with Frida quiet mode and an explicit timeout, parses the
`cairn.java_smoke` marker and target PID, and lets Frida exit normally. It does not create
a persistent session.

Frida CLI is launched without a host shell, with:

- the exact configured executable;
- loopback Frida server host and port;
- `-f <package> --kill-on-exit` for spawn;
- `-p <pid>` for attach;
- a checksum-locked template from a fixed allowlist, not model-supplied JavaScript;
- `--exit-on-error` and auto-reload disabled.

The initial allowlist is:

```text
heartbeat
java_smoke
```

`backend/config/frida-templates.lock.json` pins the SHA256 of every JavaScript file.
Unknown or tampered templates fail before a process starts.

The process is kept alive through stdin pipe ownership. A session becomes successful
after it remains alive through the configured ready wait. If it exits early, the lease is
released and the handler fails closed.

Unexpected process exit is handled by a daemon watcher that removes the session and
releases its lease. Application shutdown stops all sessions and releases all retained
leases. Startup clears all leases after marking dangling Tool Runs interrupted because
process-local Frida owners cannot survive a backend restart.

The watcher also captures new process output increments as case-scoped `text/plain`
Artifacts and links them to the session's starting Tool Run. `frida.session` is a
read-only polling action returning status, latest bounded output, and incremental Artifact
references.

## Alternatives considered

- Embed the Frida Python API in the FastAPI process. Rejected by the process-boundary and
  ToolBroker rules.
- Treat `frida.spawn`/`attach` as synchronous one-shot commands. Rejected because session
  lifetime and cancellation would be lost.
- Let `frida.stop` acquire the DeviceLane lease. Rejected because the session already owns
  the lease; stop must release the original owner instead.
- Accept arbitrary Frida JavaScript from model output. Rejected; execution is limited to
  checksum-locked templates.

## Consequences

### Positive

- Spawn and attach become auditable persistent Tool Runs.
- DeviceLane ownership spans the entire Frida session.
- `stop` and application shutdown terminate the full CLI process tree.
- Deterministic fake runner tests cover attach PID selection, spawn arguments, conflicts,
  and lease release.

### Negative

- The managed process may buffer Frida console output; readiness is therefore based on
  process stability rather than a mandatory console marker.
- Hook scripts, message streaming, and session output streaming remain future work.
- Sessions are process-local and are not automatically reattached after backend restart.

### Security and privacy

- No shell, arbitrary script, path, URL, or target-supplied command is accepted.
- Spawn and attach require explicit approval.
- Only one Frida session can own a device at a time.
- Session output enters ToolBroker Artifacts and remains case-scoped.

## Migration and compatibility

The tool catalog version becomes `2026-10-26.1`. Prompt Golden hashes are updated because
the stable tool catalog version participates in the stable prefix.

No database migration is required. Retained leases use the existing `leases` table.

## Verification

- ToolBroker retention test proves the DeviceLane lease survives handler completion.
- Session tests cover attach PID selection, spawn `--kill-on-exit`, one-session-per-device,
  lease release, and managed process shutdown.
- `frida.ps` live validation returns running MuMu applications.
- Template tests reject unknown and tampered scripts.
- Session tests verify incremental output Artifacts and Tool Run links.
- Live TeslaMultiSCADA attach and stop completed with approval; the target remained running
  and the DeviceLane lease was released.
- Live TeslaMultiSCADA spawn and stop completed with approval. The spawned PID was
  reported and `--kill-on-exit` removed the spawned application after stop.
- Live TeslaMultiSCADA `java_smoke` completed with the fixed template; the reported
  Process ID was extracted and the spawned application was removed on exit.
- Live `frida.spawn` polling produced an incremental session Artifact before stop; stop
  then released the lease and removed the spawned application.
- Live `frida.spawn_template` with `java_smoke` produced a stop-time output Artifact and
  released the lease after process cleanup.

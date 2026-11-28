# ADR-0007: Project-local DSH runtime and pi-ai fake-provider spike

> Status: accepted
> Date: 2026-10-21
> Owners: CairnRE maintainers
> Supersedes: none

## Context

The previous global DSH installation could not provide a reproducible project lock,
profile isolation, or the missing `dsh-llm-pi-ai` plugin. The operator removed the global
package and approved a project-local installation. A provider-free spike is required
before CairnRE builds the Python runtime adapter and Session Mirror.

## Decision

DSH is installed only under `harness/` with pnpm. The runtime lock uses
`@deepseek-ai/dsh@0.2.1-rc.2`, `dsh-llm-pi-ai@0.2.1-rc.2`, and pinned fake-provider test
packages. `pnpm-lock.yaml`, profile locks, package versions, and package integrity hashes
are checked into `manifests/`.

The `scripts/dsh.ps1` wrapper always invokes the local binary and sets:

```text
DSH_HOME=<repo>/.runtime/dsh-home
```

> Amendment (2026-11-28): both the Windows wrappers (`scripts/dsh.ps1`,
> `scripts/dsh-profiles.ps1`) and `.runtime/dsh-home` are gone. The project-local DSH
> home is now `<repo>/var/dsh-home`, resolved from `control-plane/config/app.yaml`
> (`harness.dsh_home`). The decision itself — project-local, Git-ignored DSH runtime
> with profile isolation — is unchanged.

Profile templates live under `harness/profiles/` and are synchronized into the isolated
home by `scripts/dsh-profiles.ps1`. Runtime profiles, sessions, and plugin `node_modules`
remain Git-ignored.

The fake-provider spike uses `dsh-llm-mock-server` as an Anthropic Messages-compatible
loopback endpoint. `harness/patches/cairn-fake-provider.yml` disables DeepSeek, telemetry,
Web, Shell, filesystem, skill, goal, and child-agent surfaces, leaving only the core
Agent, Session, Token Meter, and pi-ai mock route.

DSH Session format v4 compression uses concatenated zstd frames. A single-frame decoder
that stops after the first frame reads only the session header. CairnRE tooling must use
a multi-frame decoder such as `zstd -dc` or an equivalent streaming reader.

The accepted runtime behavior is:

- A successful fake completion writes `request/header`, `request/context`,
  `assistant/message`, Usage, compact stream, `step/end`, and `turn/end`.
- A stalled request terminated at the process tree writes `assistant/attempt` with
  zero Usage and a `TRANSPORT/terminated` failure, followed by an error `turn/end`.
- Re-running headless with the same `--session-id` appends new sequence-numbered events
  and can complete the session without rewriting prior events.

No real model, device, REA, or online provider is used in this spike.

## Alternatives considered

- Continue using the global DSH binary. Rejected because it cannot be version-locked or
  shipped with project-specific plugins.
- Switch the local installation to npm preemptively. Rejected because the pnpm-local
  build passed CLI, profile, plugin, fake-provider, cancellation, and resume tests.
- Enable the full headless tool catalog. Rejected because the spike needs deterministic
  provider behavior without granting unrelated host tools.
- Treat process termination as a clean cancellation event. Rejected because DSH records
  it as a transport failure; CairnRE must separately persist the user-intended cancel.
- Read only the first zstd frame. Rejected because it loses all events after the header.

## Consequences

### Positive

- DSH core and plugins are reproducible without a global installation.
- Project profiles and Session Logs are isolated from user-level DSH state.
- Session reconstruction and crash behavior are verified before mirror implementation.
- The local pnpm installation is proven sufficient; npm fallback is not required now.

### Negative

- The local install contains native build scripts and a large dependency tree.
- Profile setup requires pnpm access to a writable store outside restricted sandboxes.
- Headless process cancellation appears as a transport error rather than a dedicated
  cancelled reason.

### Security and privacy

- Fake mode disables shell, filesystem, Web, skill, and subagent tools.
- The mock provider binds loopback and uses a non-secret test key.
- Session logs contain the full workspace instructions and absolute Session path; normal
  logs and SSE must not expose them.
- Runtime logs and profiles remain under Git-ignored `.runtime/`.

## Migration and compatibility

There is no production data migration. Global DSH was uninstalled and its stale mise shim
was removed by `mise reshim`. A future upgrade must change the package lock, profile
locks, manifests, and spike report together.

## Verification

- `dsh --version` from the local binary returns `0.2.1-rc.2`.
- `cairn-headless` config dump loads `dsh-llm-pi-ai`.
- Mock server receives one `/v1/messages` request and returns `CAIRN_FAKE_OK`.
- Session inspector reports full system/user prompt, tool schema, provider/model,
  assistant message, and Usage.
- Stall termination records `assistant/attempt`, zero Usage, and `TRANSPORT`.
- Resuming the interrupted Session appends events and completes successfully.

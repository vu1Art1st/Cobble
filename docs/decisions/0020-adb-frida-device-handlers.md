# ADR-0020: ADB and Frida Device Handlers

> Status: accepted
> Date: 2026-10-26
> Owners: CairnRE maintainers
> Supersedes: none
> Superseded by: ADR-0021 for managed Frida session behavior

## Context

The ToolBroker catalog has registered `device.info`, `device.install`,
`frida.preflight`, and `frida.start`, but those actions previously failed with
`tool.handler_unavailable`.

The local MuMu baseline is x86_64 Android 12 with ADB host port `16384`, not the
earlier AArch64 and port `5555` assumptions. ADB and Frida versions, executable paths,
server hashes, ports, and the default device serial must be configured through
`SettingsStore`.

## Decision

Add a `device` settings object containing:

- optional resolved paths for `adb`, Frida CLI, and the Android Frida server;
- Frida CLI and server version/hash expectations;
- the default ADB serial;
- loopback-only ADB and Frida endpoints;
- MuMu's ADB host port `16384` and the project Frida remote port `47042`.

Implement four handlers:

```text
device.info
device.install
frida.preflight
frida.start
```

All process execution uses `ExternalProcessRunner` with exact executable allowlists and
the case data root as the only working directory.

`device.info` and `frida.preflight` are read-only. `device.install` and `frida.start`
remain catalog R2 writer actions, so ToolBroker requires a single-use approval and a
DeviceLane lease.

`device.install` accepts only a case-scoped Artifact with APK MIME metadata and resolves
its verified content path without loading the complete file into model context.

`frida.preflight` verifies the locked CLI version, server SHA256, device ABI, server ELF
architecture, and optional package presence.

`frida.start` pushes the locked server to `/data/local/tmp/fs19`, forwards the fixed
configured port, launches it through `su` on loopback, and requires the server process to
remain alive as root. Android 12 emulators do not expose `system_server` to an
unprivileged Frida server, so an existing non-root server is stopped and replaced. This
handler starts the server only. Persistent Frida spawn sessions are defined by ADR-0021.

## Alternatives considered

- Accept arbitrary executable paths or shell commands from model arguments. Rejected
  because it bypasses ToolBroker and ExternalProcess allowlists.
- Resolve `adb` and Frida paths inside handler code. Rejected because configuration must
  flow through `SettingsStore`.
- Read the complete APK into memory before install. Rejected because Artifact content can
  exceed the model-visible and process-output limits.
- Implement long-running
  Frida spawn sessions inside the current synchronous handler. Rejected because the
  existing ToolBroker lifecycle has no durable child-session ownership yet.

## Consequences

### Positive

- Registered device and Frida actions now produce real, auditable Tool Runs.
- MuMu x86_64 and port `16384` are represented explicitly.
- APK install does not expose or buffer arbitrary file paths.
- Deterministic fake-process tests can cover success and failure paths without a device.

### Negative

- Live validation still requires MuMu, ADB, and an approved device connection.
- `frida.start` does not yet support persistent spawn or attach sessions.
- The configured Frida server is stored under ignored `.runtime/` and must be restored on
  a new machine.

### Security and privacy

- Only semantic actions are model-facing; there is no generic shell or path argument.
- Device writer actions remain approval-gated and leased.
- Raw outputs enter case-scoped Artifacts; previews remain bounded.
- Device endpoints must be loopback-only.

## Migration and compatibility

`device` is a required settings section. Existing local configurations must add the
portable values shown in `backend/config/app.yaml`; handlers fail closed when an optional
executable or server path cannot be resolved.

No database migration is required. The tool catalog action names and risk levels remain
unchanged.

## Verification

- Settings tests cover path and port environment overrides.
- Handler tests cover device properties, APK artifact install, Frida version/server hash,
  x86_64/AArch64 mismatch, server push, launch, forwarding, and process health check.
- ToolBroker approval and lease tests continue to pass.
- Live MuMu validation completed for `device.info`, `frida.preflight`, and an approved
  TeslaMultiSCADA root Frida server start. `device.install` still needs an authorized APK.

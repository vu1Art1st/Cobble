# ADR-0009: Phase 2 reverse, pwn, emulation, and debugger tool families

> Status: proposed  
> Date: 2026-10-21  
> Owners: CairnRE maintainers  
> Supersedes: none

## Context

CairnRE Phase 1/P0 focuses on mobile app reverse engineering. Phase 2 extends the product to
general CTF reverse engineering and pwn, including ELF, PE/EXE, DLL, Mach-O, WASM, firmware,
script runtimes, and many CPU architectures. The new workflows need Ghidra, GDB/pwndbg, Rizin,
QEMU, Wine, Wasmtime/Wasmer, and containerized execution.

The existing model-facing tool contract defines six coarse-grained tool families. Adding these
capabilities by exposing arbitrary CLI commands or shell access would violate the ToolBroker,
approval, audit, and evidence boundaries established by `RULES.md` and the engineering specs.

## Decision

Phase 2 extends the tool catalog instead of bypassing it:

- Extend the existing `reverse` family for universal binary and WASM analysis actions.
- Add a `pwn` family for mitigation inspection, libc identification, crash reproduction,
  binary patching, exploit generation, and exploit verification.
- Add an `emulate` family for QEMU user/system, Wine, WASM, script runtime, and fixed-digest
  container execution.
- Add a `debugger` family for semantic debugger operations such as breakpoints, stepping,
  registers, bounded memory reads, backtraces, and locals.

Every action has an explicit JSON Schema, risk level, resource lease, timeout, cancellation
path, output bound, approval requirement, and audit event. Debuggers expose semantic actions
rather than arbitrary GDB/lldb commands. Emulation and container actions use case-scoped
workspaces, loopback-only networking by default, and exact image/tool versions.

The detailed roadmap is `docs/phase2-ctf-reverse-pwn-plan.md`.

## Alternatives considered

- Expose a generic shell tool and allow the model to compose commands. Rejected because it
  removes authorization, output bounding, process recovery, and audit guarantees.
- Add one generic `binary_analyze` action for every format. Rejected because format-specific
  semantics and safety controls would collapse into an ambiguous contract.
- Integrate all tools into the Python process. Rejected because Ghidra, GDB, QEMU, Wine, and
  Docker must remain process-isolated and independently recoverable.
- Defer pwn support until after all reverse formats are complete. Rejected because shared
  artifact, debugger, and evidence foundations make staged parallel maturity practical.

## Consequences

### Positive

- General CTF reverse and pwn workflows retain one auditable execution path.
- High-risk dynamic execution and debugging can be explicitly approved and revoked.
- Evidence and FTS can represent binary metadata, pseudocode, WASM, crashes, and exploit runs.
- Tool-specific output remains bounded for model context.

### Negative

- The catalog and test matrix grow substantially.
- Every new action needs schema, fake adapter, permission, timeout, and audit tests.
- Some tools require WSL, Wine, Docker, or QEMU and therefore have platform-specific lifecycle
  handling.

### Security and privacy

- No arbitrary shell, arbitrary debugger command, arbitrary file path, or unrestricted network
  access is exposed to the model.
- Emulation and container runs use case-scoped storage and default to no external network.
- Attaching to processes not created or managed by CairnRE is prohibited.
- Exploits can be marked verified only after isolated local verification and evidence capture.

## Migration and compatibility

This ADR does not change existing Phase 1 tools or wire contracts. Phase 2 begins only after
the P0 tool catalog, approval, lease, and audit foundations pass acceptance. Existing `reverse`
actions remain backward compatible; new actions require catalog and schema version updates.

## Verification

- Contract tests for every new action using fake Ghidra, debugger, emulation, and exploit tools.
- Approval tests for R2 actions and lease tests for debugger/emulation resources.
- Golden binary and pwn sample suites from `docs/phase2-ctf-reverse-pwn-plan.md`.
- Isolation tests proving no host filesystem escape, no unapproved network, and no orphan process.
- Offline acceptance for the primary reverse and pwn workflows.


# 0028: Expose Harness Diagnostics and Offline Tool Readiness

- Status: accepted
- Date: 2026-10-31

## Context

The local workbench needs to show why Agent harness turns are unavailable and
which offline tools are usable before a Case starts. Starting the harness or
executing each tool just to build a status page would be slow and could trigger
approval, network, or process side effects.

The checked-in `tools/manifest.json` already declares offline executables.
It contains 22 entries with relative entrypoints, categories, risk levels, and
arguments. The control plane did not expose that declaration to the UI.

## Decision

Add two read-only endpoints:

- `GET /api/v1/harness/diagnostics` inspects the configured `HarnessControl`
  without starting DSH. It reports SDK availability, package versions, runtime
  state, workspace and `dsh_home` accessibility, profile patches, and the Agent
  mode Prompt-state patch. It never returns host paths or environment values.
- `GET /api/v1/tools/readiness` reads `tools/manifest.json` and checks each
  declared entrypoint for existence and execute permission. It never executes a
  tool, invokes a package manager, or accesses the network.

Harness diagnostics use `disabled`, `ready`, or `degraded`. Tool readiness uses
`ready` or `degraded`, with per-tool statuses of `ready`, `missing`,
`not_executable`, or `invalid`. Absolute paths and parent traversal in manifest
entrypoints are rejected.

A missing or invalid tool manifest returns a safe degraded response instead of
failing application startup. This keeps partial and mini profiles inspectable.

## Consequences

The workbench can render backend truth without parsing shell output or reading
generated files. Existing harness status and tool execution contracts remain
unchanged.

Tool readiness is an installation check, not a functional smoke test. Runtime
health for Ghidra, Frida, Android devices, and Python libraries still belongs to
their dedicated handlers and `tools/bin/cobble-toolcheck`.

Downloads remain out of scope. When the network is unavailable or too slow, the
UI reports missing entrypoints and the product continues to operate with the
remaining offline tools.

## Verification

- Harness diagnostics must not initialize or start the SDK runtime.
- API responses must not contain configured absolute paths.
- Tool readiness must pass with all 22 entries on a complete offline install.
- Missing, non-executable, duplicate, and traversal entries must fail safely.
- Control-plane tests, Ruff, and strict mypy must pass.

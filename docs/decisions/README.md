# Architecture Decision Records

Use an ADR when a change affects architecture, a public contract, data schema, Prompt structure, permissions, concurrency, or a pinned upstream.

## Process

1. Copy `0000-template.md` to the next four-digit identifier.
2. Record context, alternatives, decision, consequences, migration, and verification.
3. Link the ADR from the affected plan or specification.
4. Do not rewrite an accepted ADR; supersede it with a new one.

## Status values

- `proposed`
- `accepted`
- `rejected`
- `superseded`
- `deprecated`

## Current Harness Decisions

- `0007-local-dsh-pi-ai-runtime.md`
- `0008-dsh-python-runtime-client.md`
- `0010-harness-runtime-api.md`
- `0011-dsh-session-mirror.md`
- `0012-dsh-session-mirror-verify.md`
- `0013-strata-local-runtime.md`
- `0014-prompt-context-registry.md`
- `0015-context-planning-and-summaries.md`
- `0016-dsh-prompt-state-bridge.md`
- `0017-agent-turn-coordinator.md`
- `0018-task-state-checkpoints-recovery.md`
- `0019-intent-loop-and-usage-ledger.md`
- `0020-adb-frida-device-handlers.md`
- `0021-managed-frida-sessions.md`
- `0022-apk-ingest-tool-calls-jadx.md`
- `0023-frontend-lockfile-isolation.md`
- `0024-tool-evidence-materialization.md`
- `0025-frida-session-inspection-api.md`

- `0026-cobble-native-runtime-boundary.md`
- `0027-native-subagent-shell-web.md`
- `0028-harness-diagnostics-tool-readiness.md`
- `0029-cobble-native-backend-workbench.md`
- `0030-profile-namespace-tool-mapping.md`
- `0031-dual-graph-boundary-and-single-writer.md`
- `0032-naming-unification-and-compat-window.md`
- `0033-dsh-reuse-boundary.md`
- `0034-native-agent-runtime-and-toolbroker.md`（原生 Go core + in-process norma + core 单写者 + ToolBroker 统一 + 双模一体 + 旧 DSH 对话路径处置；见 `docs/prtseek-replication/status/phase-1.md`）

## Binding Architecture Baseline

ADR-0029 is the binding decision for backend ownership and workbench scope. It is reinforced by ADR-0034: the native Go core runs the in-process norma agent runtime, core is the sole writer of agent/session/turn/tool/evidence facts, and every tool call goes through the Cobble ToolBroker. ADR-0031 (single writer / dual graph) and ADR-0033 (DSH is optional diagnostics, not the agent kernel) remain in force. Older ADRs remain valid only where they do not conflict with ADR-0029/0034.

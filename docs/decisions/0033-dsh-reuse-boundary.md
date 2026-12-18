# 0033: DSH reuse boundary — no base migration

- Status: accepted
- Date: 2026-12-18
- Owners: Cobble core
- Supersedes: none
- Constrains: 0029

## Context

DeepSeek Harness (DSH) 0.2.1-rc.2 is a full agent host: 305 packages, Cordis /
Typert RPC (`/api` and `/api/remote.mux`) with no documented REST API, and a
prebuilt web dist injected with `window.__DSH_BOOT__`. Its stable external
boundaries are `dsh-acp` (stdio JSON-RPC) and the SDK. It has no task, CTF
challenge, evidence, report, submission or MCP-configuration pages.

Cobble already consumes the high-value parts: model adapters, ACP/SDK turn
protocol, JSONL session mirroring and token accounting. The question is whether
Cobble should move its base onto DSH.

## Decision

**Cobble does not migrate onto DSH as its base, does not fork DSH, and does
not adopt the DSH Web UI as its shell.** Keep the current boundary:

- DSH provides model inference, Agent turns, tool intents and read-only session
  JSONL mirroring only.
- `harness/patches/cobble-model-only.yml` keeps all DSH built-in tool plugins
  disabled; ToolBroker remains the only execution authority.
- `session_mirror.py` mirrors JSONL read-only and never writes core facts.
- DSH integration uses `dsh-acp`/SDK, not internal `ctx.remote` protocols.
- DSH UX patterns (write-only secrets, field-level diagnostics, model
  discovery, namespaced dictionaries) are borrowed as patterns, not code.

Reopen this decision only if one of these occurs:

1. DSH publishes a documented public REST/embedding API with explicit
   multi-user/multi-tenant support.
2. DSH open-sources its frontend with an official host-embedding contract.
3. Cobble's workbench scope outgrows its frontend and DSH covers tasks/evidence
   pages.
4. DSH reaches 1.0 with a compatibility promise for plugin contracts.

## Alternatives considered

- **DSH Web UI + API as the shell.** Rejected: Cobble's task/evidence/report
  domains would become DSH plugins, the 5.5k-line frontend would be discarded,
  and DSH session/settings controllers would become a second writer (violating
  ADR-0029).
- **DSH plugin/profile packaging.** Partially adopted later only for profile
  layering and plugin management; it does not make DSH the execution kernel.
- **Fork DSH.** Rejected: maintaining 305 tightly peer-pinned packages loses
  upstream upgrades and duplicates the session/settings authority.

## Consequences

### Positive

- Core remains the single fact/write authority.
- DSH upgrades are bounded by ACP/SDK and the JSONL mirror format.
- Workbench domain pages remain owned by Cobble.

### Negative

- Cobble maintains its own workbench UI and task/evidence pages.
- Each DSH rc upgrade can break mirror field mappings; every upgrade runs
  `m6_harness_test.sh` and the smoke scripts.

### Security and privacy

- No DSH tool may bypass ToolBroker; adding a plugin requires it to be
  explicitly disabled in the model-only patch.
- Session mirror data stays read-only and scoped to the local workspace.

## Migration and compatibility

No runtime migration. DSH remains an optional runtime behind
`CAIRNRE_HARNESS_ENABLED` (renamed per ADR-0032).

Rollback is not needed: the boundary is the current state.

## Verification

- `harness/patches/cobble-model-only.yml` contains no enabled DSH tool plugin.
- `m6_harness_test.sh` and the DSH smoke scripts pass against the pinned
  runtime.
- Control-plane tests assert the mirror is read-only and that model-only
  provider routing works through ACP/SDK.

# ADR-0016: Local DSH Prompt State Bridge

> Status: accepted
> Date: 2026-10-25
> Owners: CairnRE maintainers
> Supersedes: none

## Context

ADR-0014 established immutable Prompt templates and deterministic stable-prefix hashes.
ADR-0015 added bounded Context Plans. DSH 0.2.1-rc.2 exposes `ctx.systemPrompt.section()`
for the stable system prefix and `ctx.systemPrompt.context()` for durable dynamic model
context.

CairnRE must connect those two layers without forking DSH, putting evidence in the stable
prefix, or introducing a second Prompt renderer in the Agent adapter.

## Decision

CairnRE ships the local Cordis plugin `@cairnre/dsh-prompt` version `0.1.0`. It has no runtime
dependency beyond Node built-ins and the DSH `systemPrompt` service.

Python publishes an atomically replaced Prompt state file containing:

- Role and Prompt version ID.
- Canonical stable-prefix material and hash.
- Exact stable-prefix text and hash.
- Exact dynamic PromptContext text and hash.
- Context Plan ID and hash.
- Estimated input tokens and configured input budget.

The plugin reads the file during Prompt assembly and validates all hashes before exposing any
text. A missing, malformed, or modified file fails assembly closed.

The plugin registers:

```text
PromptSection  cairn:stable-prefix    order -900   interpolate=false
PromptContext  cairn:dynamic-context  order 1000   required=true, interpolate=false
```

The stable section contains S0 common policy, S1 role contract, S2 output contract, Prompt
version IDs, and the tool catalog version. The dynamic context contains only Context Plan
selection rendered through the role template, with evidence and user-controlled text marked
`untrusted_data`.

Blocked Context Plans are never published to DSH. Publishing uses a temporary file in the DSH
home followed by atomic replacement, so the plugin never reads a partially written state.

## Plugin loading

The `cairn-sdk` and `cairn-headless` profiles link the checked-in local plugin by exact local
dependency. `harness/patches/cairn-prompt-state.yml` is an explicit opt-in patch; it does not
change a profile unless the caller also supplies a Prompt state path or relies on the
`DSH_HOME/cairn-prompt/state.json` default.

This ADR does not enable the bridge on the existing generic harness turn endpoints. Agent
turn wiring must publish a Context Plan before starting or reusing the DSH runtime; generic
Session smoke tests remain independent of CairnRE Prompt policy.

## Alternatives considered

- Parse Prompt YAML independently in the Node plugin. Rejected because it would create a
  second source of Prompt truth.
- Pass the stable prefix through a user message. Rejected because it would contaminate the
  cache prefix and lose system-policy precedence.
- Put dynamic context in a static PromptSection. Rejected because every case or evidence
  change would invalidate the stable prefix.
- Fork `dsh-system-prompt`. Rejected by the project boundary.
- Let the plugin silently use a default policy when state is missing. Rejected because Prompt
  failures must fail closed.

## Consequences

### Positive

- DSH consumes the same stable/dynamic split verified by Python Golden Tests.
- Plugin output can be inspected directly in Session `system/message` and `user/message`
  events.
- Prompt state can change between turns without restarting DSH.
- The plugin is local, pinned, and replaceable without forking upstream.

### Negative

- The state file contains bounded dynamic evidence text under local DSH home and must remain
  excluded from Git.
- Agent orchestration must publish state before a DSH turn; the generic harness endpoints do
  not do this yet.

### Security and privacy

- Plugin hashes cover both stable material and exact dynamic text.
- Dynamic evidence remains marked untrusted.
- Blocked plans cannot be published.
- The plugin exposes no filesystem or network tools.

## Verification

- Node self-tests verify section/context registration and tamper rejection.
- A fake-provider DSH smoke verifies the stable marker appears only in `system/message`.
- The same smoke verifies the dynamic marker appears only in required `user/message` context.
- Python tests verify atomic state publication and blocked-plan rejection.
- Profile lockfiles and local plugin source hashes are pinned in manifests.

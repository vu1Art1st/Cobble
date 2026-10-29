# ADR-0017: Mode-Gated Agent Turns and Immutable Session Binding

> Status: accepted
> Date: 2026-10-25
> Owners: CairnRE maintainers
> Supersedes: none

## Context

ADR-0010 exposes a generic managed-harness turn that accepts arbitrary prompt text and an
optional DSH Session ID. ADR-0014 and ADR-0015 add immutable Prompt versions and Context Plans.
ADR-0016 adds a DSH Prompt state plugin but deliberately does not connect it to generic harness
turns.

A production model turn must not bypass case scope, task identity, role, Context Policy,
Context Plan persistence, or Prompt hashes. The plugin also reads one process-wide state path,
so concurrent prompt-bound turns could overwrite each other's dynamic context.

## Decision

CairnRE introduces two mutually exclusive harness modes:

- `diagnostic`: existing `/api/v1/harness/*` behavior, no Prompt-state plugin.
- `agent`: Prompt-state plugin enabled; generic harness turns are rejected; Agent turns use
  the new task-level API.

`SettingsStore` validates `harness.mode`. A separate optional
`harness.prompt_state_patch` is appended only in `agent` mode.

New endpoint:

```text
POST /api/v1/tasks/{task_id}/turns
```

Request:

```json
{
  "role": "planner",
  "user_request": "Identify the flag verifier",
  "search_query": "flag verifier",
  "session_id": null
}
```

`case_id` is derived from the task and is not client-selectable. The response includes the
case/task/Session identity, Context Plan ID, Prompt hashes, watermark state, estimated tokens,
input budget, final response, event counts, and mirrored event count.

Every prompt-bound turn follows this sequence while holding one process-wide turn lock:

1. Resolve task and case.
2. Validate an existing Session binding or reserve a new DSH Session ID.
3. Build and persist a Context Plan.
4. Reject `block` plans without starting DSH.
5. Atomically publish Prompt state.
6. Create or update the Agent Session binding.
7. Run DSH.
8. Mirror the Session.
9. Persist terminal status, task events, and case audit events.

Only one prompt-bound turn may execute at a time in P0. The lock covers Context Plan creation,
Prompt state publication, DSH execution, and mirror. This avoids the global state-file race
without introducing per-Session runtimes prematurely.

## Session binding

Migration `0009_agent_turns.sql` adds mutable `agent_sessions` records with immutable identity:

- `id`: CairnRE-reserved DSH Session ID.
- `case_id`, `task_id`, `role`: immutable identity.
- `status`: `running`, `completed`, `failed`, or `interrupted`.
- `last_context_plan_id`, `last_run_at`, timestamps.

A Session cannot change case, task, or role. Callers that change role must create a new
Session. Reusing a Session ID outside its bound case/task/role fails before Prompt state is
published.

## Failure semantics

- Blocked Context Plan: reject before DSH start or Session creation.
- Prompt state publication failure: reject; no model run.
- Existing Session binding mismatch: reject; no state publication.
- DSH startup failure: mark the reserved binding `failed`.
- DSH turn failure after startup: mark `interrupted` and attempt Session mirror.
- Mirror failure: do not report turn success; mark the binding `interrupted`.
- Application restart: no in-memory prompt-bound turn is considered running; persisted bindings
  remain available for explicit resume through a later Agent turn.

## Compatibility

`diagnostic` mode preserves the ADR-0010 generic harness API and smoke tests. `agent` mode
returns stable error `harness.turn_mode_agent_only` for generic `/harness/turns`. The default
checked-in app configuration uses `agent` mode; test and SDK diagnostic scripts explicitly
select `diagnostic` mode.

Strata and LM Studio remain disconnected. All integration tests use the fake provider.

## Alternatives considered

- Add optional task fields to generic `/harness/turns`. Rejected because callers could still
  bypass Policy and audit by omitting them.
- Run diagnostic and Agent modes simultaneously in one DSH process. Rejected because plugin
  load state and Prompt state ownership would be ambiguous.
- Run two DSH processes in P0. Rejected because lifecycle, Session storage, and resource cost
  outweigh the benefit for a local single-user tool.
- Use one state file without a turn lock. Rejected because concurrent requests can publish a
  different Context Plan between DSH assembly reads.
- Store Session identity only in the frontend. Rejected because backend enforcement is required
  to prevent cross-case leakage.

## Consequences

### Positive

- Every Agent model turn has a case/task/role and immutable Context Plan.
- Diagnostic compatibility remains explicit.
- Session cross-case or role reuse is rejected in the backend.
- Prompt publication and DSH execution have one defined ordering.

### Negative

- P0 cannot execute prompt-bound turns in parallel.
- Agent mode disables generic harness turns.
- Session mapping adds one mutable local table.

### Security and privacy

- Client cannot choose a case independently from the task.
- Session binding mismatch fails before Prompt state publication.
- Blocked plans never reach DSH.
- API responses expose hashes and IDs, not Prompt or evidence bodies.

## Verification

- Existing diagnostic harness tests pass with explicit diagnostic mode.
- Agent turn creates a bound fake-provider Session and current Context Plan.
- Missing, mismatched, cross-case, and role-changing Session reuse fails.
- Blocked Context Plan never starts DSH.
- Concurrent requests execute serially and preserve their respective plan IDs.
- DSH failure, mirror failure, interrupted status, task events, and audit events are covered.
- Checked-in default configuration uses agent mode; fake SDK/API smoke uses diagnostic mode.

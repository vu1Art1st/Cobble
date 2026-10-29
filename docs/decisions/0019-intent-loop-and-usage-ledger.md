# ADR-0019: Intent Execution Loop and Usage Ledger

> Status: accepted
> Date: 2026-10-25
> Owners: CairnRE maintainers
> Supersedes: none

## Context

ADR-0017 and ADR-0018 provide one prompt-bound turn plus task checkpoints and recovery. The
system still lacks persistent intents, automatic ToolBroker execution, worker summarization,
and an always-on ledger for DSH attempts.

The next backend stage must remain deterministic under the fake provider. Model output is
untrusted and cannot execute tools directly; every action must pass through ToolBroker.

## Decision

Add:

```text
POST /api/v1/tasks/{task_id}/orchestrate
GET  /api/v1/tasks/{task_id}/intents
POST /api/v1/tasks/{task_id}/intents/{intent_id}/resume
GET  /api/v1/usage/summary?case_id=...
GET  /api/v1/llm/calls/{call_id}
```

### Intent loop

`orchestrate` accepts `user_request`, optional `search_query`, optional planner
`session_id`, and `max_intents` from 1 to 10.

The loop is:

1. Run the planner through the existing prompt-bound Agent turn.
2. Parse the planner final response as a strict JSON object containing `intents`.
3. Validate each intent against the ToolBroker catalog and argument schemas.
4. Persist intents in `task_intents` before executing any action.
5. Execute intents sequentially through ToolBroker with stable idempotency keys.
6. Run a role-appropriate worker turn for each completed low-risk intent.
7. Persist an `intent` checkpoint after each intent.
8. Return `completed`, `partial`, `awaiting_approval`, or `failed`.

Tool and lane to worker mapping:

```text
case|evidence -> summarizer
device|frida -> device_worker
reverse -> static_worker
network -> network_worker
```

An approval-required action stops the loop and leaves the task `paused`. The existing approval
decision endpoint automatically resumes the linked intent:

- `approved`: ToolBroker consumes the approval and executes the same idempotent run, then the
  worker turn and remaining pending intents continue.
- `rejected`: the linked intent becomes `failed`, no worker turn runs, and the task returns to
  `planning` with a failure checkpoint.

The explicit intent resume endpoint exists for recovery when automatic continuation fails.
Tool failure stops the loop and leaves the task `planning` with a `partial` result and failure
checkpoint. Invalid planner JSON fails before any tool execution.

The planner may propose only actions already registered in the checked-in tool catalog.
Arguments are parsed as JSON data and validated again by ToolBroker. No shell command, path,
URL, or unregistered action is accepted.

### Usage Ledger

Migration `0011_intents_and_usage.sql` also adds:

- `llm_calls`: one CairnRE logical model call.
- `llm_attempts`: one DSH/provider round trip.

`0012_checkpoint_reasons.sql` extends the task-checkpoint reason constraint for `intent`,
`intent_failure`, and `intent_approval`. It rebuilds and copies the existing immutable
checkpoint table instead of editing the already-published `0010` migration.

Agent turns write `pending` call and attempt rows before `DshRuntimeAdapter.run`. Terminal
status, elapsed time, usage, and stable error code are written after completion, cancellation,
stream failure, or startup failure.

Usage fields persist separately:

```text
input_tokens
output_tokens
total_tokens
cache_read_tokens
cache_write_tokens
reasoning_tokens
usage_source
usage_complete
```

Provider-reported usage is preferred. Missing usage is stored as `usage_source=unavailable`
and `usage_complete=false`; it is never replaced by zero without that marker.

Usage summary is case-scoped and reports calls, attempts, status counts, token totals, and
incomplete-usage count.

## Consequences

### Positive

- Planner output becomes auditable, bounded intents instead of direct tool execution.
- Tool calls remain inside ToolBroker approval, lease, artifact, and audit boundaries.
- Every model round trip has a ledger row even when usage is missing.
- Fake-provider tests can deterministically exercise the complete loop.

### Negative

- One orchestration request can create multiple DSH Sessions and checkpoints.
- Planner output parsing adds a strict JSON contract.
- Usage spool replay and cost pricing remain future work.

### Security and privacy

- Model output is never executed as a command.
- Unknown tools, actions, and malformed arguments fail closed.
- Usage ledger stores metrics and IDs, not Prompt or response bodies.

## Verification

- Planner JSON parsing accepts valid intents and rejects unknown/malformed actions.
- Intent rows preserve immutable identity and stable idempotency keys.
- Sequential ToolBroker execution creates linked tool runs.
- Approval-required intents move the task to paused.
- Approval decisions automatically resume or fail the linked intent.
- Rejection never starts a worker turn or executes the rejected tool handler.
- Worker roles map from tool lanes.
- Success, partial, failure, cancel, and unknown-action paths are covered.
- Usage rows cover provider usage and missing usage.
- `GET /usage/summary` remains case-scoped.

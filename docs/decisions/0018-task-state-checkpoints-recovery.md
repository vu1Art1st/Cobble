# ADR-0018: Task State Machine, Checkpoints, and Recovery

> Status: accepted
> Date: 2026-10-25
> Owners: CairnRE maintainers
> Supersedes: none

## Context

ADR-0017 adds one prompt-bound Agent turn but leaves the task in its creation state. A backend
restart cannot identify which tasks were executing, and there is no durable checkpoint,
manual recovery, or wrap-up boundary.

CairnRE needs a minimal recoverable execution state machine now, before adding real tool lanes
or model providers.

## Decision

Task execution uses the existing task states with these transition rules:

```text
created -> planning
paused|interrupted -> planning          recover
planning -> dispatching -> executing
executing -> checkpointing
checkpointing -> planning|done
planning -> paused                      context block
planning|paused|interrupted -> reporting
reporting -> checkpointing
active states -> interrupted            startup/failure recovery
```

A normal successful Agent turn returns to `planning` after its checkpoint. It does not mark the
task done. `done` is reached only through reporter wrap-up.

Migration `0010_task_checkpoints.sql` adds append-only `task_checkpoints`:

- `generation`: task-local monotonic sequence.
- `reason`: `turn`, `context_blocked`, `failure`, `manual`, `wrap_up`, `intent`,
  `intent_failure`, or `intent_approval`.
- `task_state`: state recorded at checkpoint creation.
- `last_event_seq`: task event high-water mark.
- `agent_session_id` and `context_plan_id`: optional stable references.
- `payload_json` and SHA256: IDs, Prompt hashes, finish reason, and safe summary.

Checkpoint payloads do not duplicate Prompt, evidence, or tool-output bodies.

New APIs:

```text
POST /api/v1/tasks/{task_id}/checkpoints
GET  /api/v1/tasks/{task_id}/checkpoints
POST /api/v1/tasks/{task_id}/recover
POST /api/v1/tasks/{task_id}/wrap-up
```

`recover` is allowed only for `paused` or `interrupted`; it moves the task to `planning` and
returns the latest checkpoint, if present. It never automatically executes another model turn.

`wrap-up` runs the reporter role in a new Agent Session, creates a `wrap_up` checkpoint, emits
`task.completed`, and moves the task to `done`. It cannot reuse a planner Session because the
case/task/role Session binding is immutable.

## Events and audit

The task event contract adds `task.state_changed`. Existing `task.started`,
`task.interrupted`, `checkpoint.created`, `task.completed`, and `task.failed` retain their
meaning.

Every successful state transition and checkpoint is also appended to the case audit chain.
Task event and audit payloads contain only IDs, states, hashes, and bounded summaries.

## Startup recovery

At application startup, tasks left in `planning`, `dispatching`, `executing`,
`checkpointing`, or `reporting` are changed to `interrupted` with reason
`process_restart`. Agent Sessions left `running` are also marked `interrupted`.

No background turn is automatically restarted. The operator must call `recover` and then send
a new Agent turn.

## Failure semantics

- Context `block`: checkpoint reason `context_blocked`, task `paused`.
- DSH startup failure: checkpoint reason `failure`, task `interrupted`.
- DSH turn or mirror failure: checkpoint reason `failure`, task `interrupted`.
- Manual checkpoint failure does not alter task state.
- Wrap-up failure: checkpoint reason `failure`, task `interrupted`.
- A task in `done` rejects new turns, checkpoints, recovery, and wrap-up.

## Alternatives considered

- Keep task status at `created`. Rejected because restart recovery and UI state would be false.
- Mark each successful turn `done`. Rejected because CTF analysis is multi-turn and wrap-up is
  an explicit reporting phase.
- Use DSH Session history as the only checkpoint. Rejected because CairnRE needs case/task
  state, Prompt hashes, and source-event high-water marks without parsing Session bodies.
- Automatically resume every interrupted task at startup. Rejected because it can duplicate
  tool actions and surprise the local operator.
- Run reporter in the planner Session. Rejected because role identity is immutable.

## Verification

- State transition and invalid-transition tests.
- Automatic turn checkpoint and manual checkpoint tests.
- Startup active-task to interrupted test.
- Recover paused/interrupted task test.
- Reporter wrap-up to done and failure tests.
- Task event sequence and case audit verification.
- Fake-provider API smoke includes checkpoint, recover, and wrap-up.

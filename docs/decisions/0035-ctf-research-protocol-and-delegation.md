# 0035: CTF Research Protocol, Four Roles, Delegation Tree, Shared Budget and Outcome Schema

- Status: accepted
- Date: 2026-12-20
- Owners: Cobble core / architecture
- Extends: ADR-0034 (native agent runtime + unified ToolBroker + core single writer)
- Constrains: 0029, 0031, 0033, 0034

## Context

ADR-0034 delivered the native Go agent runtime (in-process norma v0.4.3), the unified
Cobble ToolBroker and the core-owned agent tables (schema v17). Phase 2 adds long-running
CTF research (4h roles), evidence-linked exit checks, four collaborating roles
(`triage`/`command`/`solver`/`writeup`), asynchronous child sessions, a shared model-call
budget, and a four-state/four-level outcome report. These additions go beyond ADR-0034's
"single session, single agent" data model and need explicit architecture rules.

Portions are adapted from prtseek v2.1.0 (AGPL-3.0, commit
`5871f19acb6a7a29b98c03dc81fbfaefc58f517c`) research/delegation/outcome logic; see
`docs/licensing/provenance.md` for the file-by-file record and modifications.

## Decision

1. **Schema v18 (additive, core single writer)**
   - `agent_sessions` gains `agent_key` (role, default `triage`, immutable after creation),
     `parent_session_id`, `root_session_id` (root = self) and `depth` (root = 0). Legacy
     sessions migrate to `triage`/root=self/depth=0.
   - New `agent_roles` (key/name/description/system_prompt/run_seconds/max_turns/
     default_model_profile_id/enabled/builtin/timestamps) seeded with four built-in roles:
     `triage`, `command`, `solver` (default 14400s) and `writeup` (default 1800s). Phase 2
     exposes read-only listing; role editing UI is phase 4. Any future write path must go
     through core with single-writer/version/audit semantics.
   - New `agent_delegations` (parent/child/root/role/task/state/delivered) and
     `agent_workflow_runs` (root_session_id, state, model_calls, budget_limit, deadline_at,
     started_at, finished_at) for restart-safe workflow accounting and child listing.
   - `agent_outcomes` gains `state`, `verification_level`, `criterion`, `verification`,
     `artifacts_json`, `experiment_id`, baseline/result/acceptance evidence JSON, `turn_id`,
     `updated_at`; legacy `status`/`confidence` columns are kept populated for the old
     `GET /outcomes` shape. Outcome history is retained; `overview` shows the latest row
     (default `unverified` when no report was filed).
   - Rollback: v18 is additive (`ALTER TABLE ADD COLUMN` guarded by `pragma_table_info`,
     `CREATE TABLE IF NOT EXISTS`). Back up `var/data/cobble.db` before downgrading; older
     binaries ignore the new columns/tables.

2. **Research memory is file-based under the session directory**
   - `<sessions>/<id>/.research/{state.json,run.json,write.lock,evidence/t000001-<nonce>.json,
     experiments/exp-<hex>/}`. Paths are validated against the session root (no absolute
     paths, traversal, symlinks, NTFS-style names), writes use temp file + fsync + rename,
     and concurrent writers serialize through an OS file lock (non-Unix fallback: process
     mutex). Limits: state ≤4 MiB, ≤512 entries, ≤2048 observations, ≤32 KiB per captured
     observation, ≤16 MiB local evidence file.
   - `t...` observations are created only by the host after a real non-research/non-
     delegation tool result, linked to `agent_tool_runs`/`agent_evidence`/`artifacts`, and
     store redacted input/output with SHA256. Failed/denied tools are recorded as
     observations when a real execution failed; denied/rejected/cancelled calls are not
     evidence. `r...` entries and `exp-*` ids are allocated only by the host; models cannot
     forge them.
   - Research tools (`research_record`, `research_recall`, `research_experiment`,
     `research_status`, `report_outcome`, `delegate_agent`, `delegate_agents`, `wait_agents`,
     `cancel_agent`) are registered in `BuildTools` and execute through
     `ToolBroker.Execute`; there is no model-side bypass. Role visibility and executor role
     checks apply (`research_status` only triage/command/solver; `delegate_agents` only
     command).
   - Research memory is mounted for every role; the completion gate (`run.json` +
     host continuation) applies only to triage/command/solver. If research state is
     unreadable the run degrades to a single tool-less text request (`chat_only`) instead of
     failing or forging research state.

3. **Host-enforced "end ≠ complete"**
   - A natural text end while research state is `active` injects a bounded continuation
     prompt into the same session (norma `Session.Prompt`). Three consecutive end checks
     without new non-polling tool evidence mark the run `stalled` (not success) and keep
     the checkpoint. `completed`/`blocked` from `research_status` are the compliant exits;
     `blocked` needs an external blocker enum plus `resume_when` (environment needs fresh
     tool evidence). Pending/uncollected direct children block completed/blocked.
   - `research_status(completed)` requires evidence IDs that exist, hash-check against disk,
     are produced in the current run (monotonic `t` id ≥ run-start `NextID`) and include a
     successful non-research/non-delegation tool observation.
   - Repeated identical failing tool inputs are blocked after 3 failures (before execution,
     with the denial recorded as a governed tool run); a new `research_record(kind=decision)`
     citing that failure observation and a later successful observation unlocks one
     controlled retry. Polling/delegation tools do not count as new evidence.

4. **Shared budget, deadlines and context injection**
   - One root workflow owns a `RunBudget` (default 200 logical model calls, configurable via
     `COBBLE_AGENT_CALL_BUDGET` 1..100000). Every provider `Complete`/`Stream` request in the
     root and all descendants (including compaction and continuation requests) reserves one
     call; transport retries remain provider-internal. The used count is mirrored into
     `agent_workflow_runs`.
   - Root deadline = root role `run_seconds` (4h/30min), optionally capped by
     `COBBLE_AGENT_MAX_DURATION`; child deadline = min(parent remaining, child role
     `run_seconds`). `Engine.now` is injectable for deterministic tests. Budget/deadline
     exhaustion produce explicit `budget_exhausted`/`timeout` run + research states.
   - At each real tool-bearing model request (i.e. not a compaction/summarizer request),
     after norma compaction, the bounded `ContextSummary` (≤~14 KiB, reserved seats per
     kind) and current run state JSON are appended to the dynamic system tail; static
     system/prefix content stays stable. Completion/blocked status seals a local reply to
     avoid spending another model call.
   - Research context is file-backed so restarts/resume re-read `.research`.

5. **Delegation tree**
   - `delegate_agent` (synchronous, any role → another built-in role, never itself),
     `delegate_agents` (command only; 1–6 distinct solver tasks; async), `wait_agents`
     (1–30s, default 20s, returns when any result is ready and marks terminal results
     delivered) and `cancel_agent` (direct children and their descendants only).
   - Limits per root workflow: ≤8 active children, ≤24 total children, depth ≤4 (a depth-4
     session cannot delegate further). Each child is a real `agent_sessions` row with its
     own workspace/uploads/transcript/research/events/approvals and inherits the parent's
     effective model, budget, root deadline and response context. Children may read
     ancestors'/root uploads/workspace/evidence via the file tools (read-only, absolute
     paths, symlink-checked) and can write only their own workspace.
   - Root turn end/stop/failure/budget exhaustion cancels and drains every descendant before
     the root run is finalized. A child's completion drains its own descendants. On core
     restart, running runs/turns/workflows/delegations are marked `interrupted` and never
     replayed.
   - Approvals are stored/decided per child session; the parent rail/children API surfaces
     pending approval IDs and counts so a child never waits on an invisible approval.
   - Evidence for `report_outcome` is valid only from the current session or its delegated
     descendants (never ancestors/siblings), with hash verification. Artifacts must be real
     regular files inside the current session's workspace.

6. **Outcome report**
   - `report_outcome` is optional and may be upserted multiple times; it never replaces
     Cobble flag grounding or platform submission. States: `unverified|partial|blocked|verified`;
     levels: `inference|observed|reproduced|accepted`. `verified` requires a verification
     explanation and at least one successful non-report/non-delegation tool observation and
     cannot be `inference`. `reproduced` requires an existing `research_experiment`
     `exp-*` directory and distinct, correctly ordered baseline/result observations in the
     current session; `accepted` requires `acceptance_evidence` (a successful tool
     observation) also listed in `evidence`. Destructive/forged receipts cannot be verified
     beyond these host checks (documented limitation).

7. **Model and role binding (minimal)**
   - Effective model = session override (non-empty and not `default`) > role
     `default_model_profile_id` > global default. Children inherit the parent's effective
     model. BFF `ModelProfile` CRUD is not yet bridged into core in phase 2; the Models page
     text now states the two configurations explicitly (no misleading "not effective" claim).
     Bridging/unification remains phase 5 scope (documented in phase-2 status).

## Consequences

### Positive

- Long-running CTF research with explicit, evidence-linked exits; natural text endings can
  no longer be misreported as completion.
- Multi-agent collaboration uses real sessions with independent workspaces, approvals and
  transcripts while sharing one budget/deadline; no orphan runs after root stop/restart.
- Outcomes and evidence are auditable/verifiable in core and visible in the workbench.
- All new capabilities remain inside ToolBroker + core single-writer boundaries.

### Negative

- More SQLite tables/columns and file-based research state to back up/roll back.
- Research gates default to triage/command/solver; automated tests must script
  `research_status` or use the writeup role.
- Additional model calls from continuation checks (bounded to 3 idle checks, counted in the
  shared budget).

### Security and privacy

- Research state/evidence paths confined to the session directory; lock + atomic write;
  symlink/traversal rejection; credential redaction on observation capture and research
  fields; unknown fields rejected by strict JSON decoders; size/count limits.
- Delegation enforces role/depth/capacity limits and direct-parent authorization for
  cancellation; child read-only ancestor access is symlink-checked and never writable.
- Outcome evidence requires subtree membership + byte/hash verification; artifact paths
  must resolve inside the current workspace; denied/rejected/cancelled tool runs never
  count as evidence.
- Budget/deadline/provider errors have explicit terminal reasons; no fake `completed`.

## Verification

- Go: `internal/agent/phase2_core_test.go`, `phase2_delegation_test.go` (roles, research
  record/recall/experiment/hash/tamper, status validation, continuation/stall/writeup
  exemption, outcome states/levels/tree/artifacts, async delegation/wait/cancel/capacity/
  depth, shared budget, injected-clock deadline, restart interruption, child isolation,
  writeup artifacts, files aggregation) and `internal/blackboard/agent_v18_test.go`
  (v17→v18 migration).
- Playwright `frontend/playwright-agent-phase2.mjs` and phase-1 regression
  `frontend/playwright-agent-phase1.mjs`.
- Full gate results are recorded in `docs/prtseek-replication/status/phase-2.md`.

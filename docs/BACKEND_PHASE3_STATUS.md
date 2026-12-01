# Backend Phase 3 Status

> Date: 2026-11-28
> Branch: `codex/backend-phase3`
> Baseline: `94766d2` (main)
> Contract delta: `docs/WORKBENCH_API_CONTRACT.md` section 13

This file records Phase 3 progress honestly. It is updated per slice; a slice is
only marked done when its gate output is recorded here.


## Phase 3A · Project / Challenge into Cobble core

### Done

- Core schema migration v14 (`internal/blackboard/workbench_projects.go`), additive
  and idempotent, adding `projects`, `workbench_challenges`,
  `workbench_challenge_attachments`, `workbench_case_scopes`, and
  `workbench_domain_events`. Existing runtime `challenges` (platform `pid`) is
  untouched.
- Stable core domain service (`internal/workbench`) owning import policy:
  idempotent re-import, `source_hash` conflict refusal, identity conflict
  detection, environment isolation, attachment/case-scope child writes, export,
  apply, rebuild, archive.
- Core command surface for the BFF: `cobble wb-status|wb-export|wb-import|wb-rebuild`
  with one-JSON-object stdout and a machine-readable stderr error envelope
  (`source_hash_conflict`, `identity_conflict`, `unknown_project`, `invalid_input`).
- Core-emitted domain events for project/challenge/attachment/case-scope/projection
  transitions.
- Core write API and ordered protocol: `CreateProject`/`CreateChallenge` mint
  `prj_`/`chal_` ids and derive `source_id`, while `UpdateProject`/
  `UpdateChallenge`/`ArchiveProject`/`ArchiveChallenge` enforce optimistic
  `expected_revision` and never rewrite `source_hash` on local edits (Phase 2 BFF
  semantics). `cobble wb-apply` executes `{"operations":[…]}` in order and fails
  fast with `revision_conflict` / `unknown_challenge`.
- BFF integration boundary `control-plane/src/cobble/core/client.py`: the only
  module allowed to speak the core protocol. It maps core error codes onto the BFF
  taxonomy (`source_hash_conflict`/`identity_conflict` → `ConflictError`,
  `unknown_project` → `ResourceNotFoundError`, `invalid_input` →
  `InvalidRequestError`, anything else → `StorageError`) and reports a missing or
  stale binary, timeouts, malformed stdout, and non-JSON stderr safely.
- Contract delta section 13.1.

### 3A step 2: the BFF stopped authoring these facts

`ProjectChallengeService` now drives core for every Project/Challenge create,
update, archive, and for the challenge half of `import-bundle`; the repository
gained `upsert_project` / `upsert_challenge` / `replace_projection`, which only
copy core's records. `create_app` builds the client from the environment
(`COBBLE_BINARY`, `COBBLE_DB`) and accepts an override for tests. Concurrent
core writes from the control plane are safe because core's SQLite connections now
carry a 5s `busy_timeout`.

**Are Project/Challenge off the BFF primary-write path? Yes, for create/update/
archive/import, and the event stream for those facts is core's.** The remaining
control-plane-owned pieces are the artifact store and its `challenge_attachments`
links, plus Case records; those stay Phase 2 resources, which is also why
case/session/task events are still BFF-authored.

### 3A step 3: the SSE stream carries core events

`cobble wb-events --since <seq>` reads core's append-only domain event stream
(the returned cursor is the highest sequence read, so an environment-filtered
reader still advances past other environments' events). The BFF's new
`CoreEventProjector` copies new core events into the durable `workbench_events`
log, keeping core's `event_id`, payload and timestamp and adding only the BFF
stream sequence and scope columns. Appends are idempotent by `event_id`, and
migration `0021` adds a per-environment cursor
(`workbench_core_event_cursors`) that only ever moves forward, so an interrupted
projection resumes rather than re-emitting. The service no longer hand-authors
project/challenge events; `challenge.imported` and `case.created` stay
BFF-authored because they describe BFF-owned case and artifact work.

### Evidence

- `tools/bin/go vet ./...` → exit 0.
- `tools/bin/go test -count=1 ./...` → 15 packages ok, 0 failures.
- `tools/bin/gofmt -l` on all touched files → no output.
- `internal/workbench` tests cover: idempotent re-import (row unchanged, exactly
  one event), hash conflict refusal with row preservation, identity conflict (both
  directions), unknown/mismatched project, child stability across re-import,
  delete-and-rebuild parity, second rebuild without duplication, environment
  isolation, six invalid-input cases, and reopen-after-migration.
- CLI smoke (temp DB, production env): import #1 `created=2,replayed=0` →
  import #2 `created=0,replayed=2` → status `1/1/1/1` → export 1496 B →
  rebuild `before == after`, `created=2` → renamed payload exits 1 with
  `{"error":{"code":"source_hash_conflict",…}}` and the stored row is unchanged.
- `control-plane`: `mypy --strict src` → Success (132 files);
  `pytest -q` → 321 passed (exit 0, no failures); `ruff check`/`ruff format --check` clean on every file
  this phase touches.
- Core write protocol smoke (temp DB): `project.create` minted
  `prj_2f4beda6…` (revision 1) → `challenge.create` + `project.update` in one batch
  (revisions 1 and 2) → stale `expected_revision` exits 1 with
  `{"error":{"code":"revision_conflict","message":"operation 0 (project.update): …"}}`
  and the stored revision stays 2.
- `tests/test_projects_core_ownership.py::test_stream_events_are_core_events`
  compares the BFF event log against `wb-events`: identical `event_id`, `type`,
  `created_at` and payload; re-projecting appends nothing; a second write appends
  exactly one more core event.
- `control-plane/tests/test_projects_core_ownership.py` proves the ownership
  claim end to end: after a BFF-created Project/Challenge, core's export holds
  those exact ids and hashes; deleting the challenge rows and rewriting the
  project's name/revision in the BFF database, then calling
  `rebuild_projection("production")`, restores the authoritative name and
  revision from core. A second test shows a stale `If-Match` is refused by core
  and still surfaces as the published `resource.revision_conflict` / 409.
- `control-plane/tests/test_core_client.py` (20 tests) covers count parsing, event cursor parsing, flag passing,
  non-integer and missing counts, all four core error-code mappings, unknown
  codes, non-JSON stderr, malformed stdout, a missing binary, temp-file payload
  passing, and a real `bin/cobble` roundtrip (import → idempotent re-import →
  status → export → rebuild parity → refused hash conflict).

### Baseline gate caveat (pre-existing, not introduced here)

`ruff check .` over the whole control plane reports 46 `UP037` findings across 26
files, and `ruff format --check .` wants to reformat
`src/cobble/storage/audit.py` and `src/cobble/tools/readiness.py`. Both were
reproduced against baseline `94766d2` (e.g. `git show 94766d2:… | ruff check -`
yields the same `UP037`). They are therefore recorded as pre-existing debt rather
than fixed inside this phase.

### 3A is complete

All three steps landed: core owns the Project/Challenge domain and its events, the
BFF drives every write through `wb-apply`, and the BFF event stream now carries
core's own events. Nothing in 3A reads/writes `projects`/`challenges` in the BFF
except as a rebuildable projection.

## Phase 3B · Secret store

### Done: the core-side store

`internal/secretstore` + migration V15 (`secrets`, `secret_versions`,
`secret_references`) give core an encrypted credential store:

- **AEAD, standard library only.** AES-256-GCM with a fresh random nonce per
  version and the secret name *and* version as associated data, so a ciphertext
  swapped between names or versions fails authentication.
- **The key is separate from the ciphertext.** `COBBLE_MASTER_KEY` (hex or
  base64, 32 bytes) or a key file created `0600` and refused if it is group- or
  world-readable; `key_fingerprint` identifies the key without revealing it.
- **Versions and rollback.** `rotate` appends a version, `rollback` moves the
  pointer back and is itself reversible; `rollback` proves the target still
  decrypts before adopting it.
- **Reference checks.** `secret-delete` refuses while an owner references the
  secret and names every owner; `secret-reference list|add|remove` maintains that
  registry.
- **Health without decryption for the caller.** `secret-list`/`secret-check`
  report `ok|unreadable`, which is what the control plane will mirror instead of
  the value.
- **Redaction.** Only `secret-get` prints a value. Metadata responses, list,
  check, reference output and every error envelope carry name, hint, scope,
  version, fingerprint and health — never a value, nonce or ciphertext.

Evidence:

- `internal/secretstore/secretstore_test.go` (10 tests): round trip; a
  second, out-of-band SQLite connection confirms the plaintext appears in no
  table while the hint does; wrong master key and corrupted ciphertext both fail
  closed with `ErrUnreadable`; a ciphertext opened under another name or version
  fails; rotate keeps history and rollback restores both directions; a secret
  still decrypts after close/reopen; delete is refused while referenced (the error
  names the owner) and succeeds after the reference is removed; key-file lifecycle
  covers `0600` creation, reload stability, the environment override, and refusal
  of a `0644` key file; `AllChecks` flips a secret from `ok` to `unreadable` when
  its ciphertext is damaged.
- End-to-end CLI run against a scratch database: set → reference → refused delete
  (`secret_referenced`, owner named) → rotate → rollback (value restored) → wrong
  key (`secret_unreadable`, exit 1) → `0644` key file (`master_key_invalid`,
  exit 1) → reference removed → delete. `grep` over the database file and the key
  file finds no plaintext; the key file is `0600`.

### Done: the control plane was switched over

- `configuration_resources` / `configuration_versions` gained `secret_refs_json`;
  every create/update stores each secret leaf in core and keeps only
  `{name, hint, version}`. `secret_json` is written `{}` and read only by the
  migration.
- Reads never decrypt: `credential_configured`, `credential_hint`,
  `header_names` and `environment_key_names` come from the references. A probe
  gets a resolved *copy* for one call via `with_resolved_secrets`.
- Ownership is registered (`configuration:<resource_id>`), so core's delete
  refusal names the configuration that still uses the secret.
- A configuration rollback restores the earlier revision's references and rolls
  the core secret back to the recorded version, so the credential itself returns.
- `migrate_plaintext_secrets()` runs in the app lifespan: legacy plaintext (live
  rows and version rows, with the append-only trigger recreated around the
  rewrite) is moved into core and the columns emptied. `restore_plaintext_secrets()`
  is the down path, and `plaintext_secret_state()` reports anything left in the
  clear.

Evidence: `tests/test_configuration_secrets.py` (9 tests) asserts that the value
appears in no control-plane table (resources, versions and audit payloads are
dumped and searched), that the API never returns it on any read path, that a probe
receives it while the stored record stays empty, that rollback restores both the
reference and the core value, that MCP responses list header *names* only, that
the legacy migration purges both tables and leaves the credential usable, that the
restore down path returns the value, that the immutability trigger is back after
the version rewrite, and that the migration state and audit rows hold no value.

### Found and fixed here

`PATCH /model-profiles/{id}` with `api_key` stored the literal mask `**********`
(pydantic's `SecretStr` dumps as the mask under `model_dump(mode="json")`), so a
rotated credential was silently replaced by ten asterisks. Present since the
baseline; caught by the new rollback test, which now reads the stored value back
out of core. The route reads `request.api_key.get_secret_value()` instead.

## Phase 3C · Workbench product write APIs

### Done

- **Approval decisions bind to the reviewed arguments.** `POST
  /api/v1/approvals/{id}/decision` now requires `arguments_sha256`; the digest is
  compared inside the transaction that flips the status, so deciding by approval
  id alone is impossible. Missing digest → `422`; wrong digest →
  `409 approval.arguments_mismatch` with the approval left pending. The audit row
  records the digest the reviewer was bound to.
- **Task controls.** `POST /api/v1/tasks/{id}/{pause,resume,cancel,retry}` with
  `can_pause` / `can_resume` / `can_cancel` / `can_retry` on every task response.
  Refusals are typed (`task.not_pausable`, `task.not_paused`,
  `task.not_cancellable`, `task.not_retryable`); `pause` and `cancel` are
  idempotent no-ops when already applied, so a retried request cannot
  double-apply. Each applied action records its own timeline event and audit row.
  The state machine gained `cancelled` as a target from every non-terminal state
  and an explicit retry path from `failed` / `cancelled` back to `planning`.
- **Workspace settings.** `GET`/`PUT /workbench/settings` plus a version history,
  with `expected_revision` optimistic concurrency and a `settings.updated` global
  event per write. `retentionDays` is the only writable field because it is the
  only one the backend enforces: it sets the Idempotency-Key reservation window,
  and a test proves a real reservation moves from the built-in 25 hours to the
  stated number of days. The six fields with no consumer are reported as
  read-only or unsupported with the interface that owns each, and writing one is
  refused rather than silently stored.
- **Turn cancellation.** `POST /turns/{id}/cancel` records a request and the
  coordinator that owns the turn settles it `cancelled` — whether the run comes
  back as a teardown error (the real adapter cancels by closing the runtime, since
  DSH has no mid-turn wire cancel) or as a completed answer. The task goes to
  `interrupted`, not `failed`, so an operator decision is not misreported as a
  defect and the work stays resumable; the unfinished call is booked as
  `interrupted`/`cancelled` in the usage ledger. Already-settled turns are
  idempotent no-ops.
- **Flag ledger (CandidateFlag/Submission).** Core gained one read verb
  (`wb-candidates`) and the BFF exposes `GET
  /challenges/{id}/candidates` returning core's candidates, their grounding
  derivations and the submission ledger, typed and never persisted. Unknown
  challenges 404 from the BFF projection before core is called.
- **Session detail and title.** `GET /sessions/{id}` composes identity, status,
  case scope, turn aggregates (`turn_count`, `last_turn_id`, last status/reason,
  last error) and LLM usage aggregates from the runtime's own records;
  `PATCH /sessions/{id}` sets `title` and nothing else, so a client cannot
  declare a Session completed. The title is bounded by the API *and* a database
  trigger, and a rename publishes `session.renamed` plus a case audit row.
  `agent_profile_id` is deliberately absent: this build has no AgentProfile
  entity, and inventing the field would be a fact with no source.
- **Turn history.** Every Agent turn now persists a first-class record
  (`workbench_turns` + `workbench_turn_messages`, migration 0023) with turn
  number, status, finish reason, usage, LLM call, tool run ids, error and bounded
  message excerpts, readable through `GET /tasks/{id}/turns`,
  `GET /sessions/{id}/turns`, `GET /turns/{id}` and `GET /turns/{id}/messages`.
  `POST /tasks/{id}/turns` returns `turn_id` / `turn_status`, so the client needs
  no second lookup. A turn is settled once and never rewritten, which is the
  precondition for a cancel path that races the running thread.
- **Configuration delete.** `DELETE` on each of the three configuration kinds
  returns `204`, requires `If-Match` and `Idempotency-Key`, releases the core
  secret references it registered, and emits `config.deleted` (kind, name,
  revision, environment — no credential). It is refused with
  `409 configuration.in_use` while a project uses the resource as its default, so
  a project can never point at something that is gone. Deleting a resource
  cascades its version and per-resource audit rows (migration 0014); the deletion
  stays visible in the event stream. Setting a *default* needed no new endpoint —
  `PATCH /projects/{id}` already carries `default_model_id` / `default_agent_id`.
- **ToolDefinition catalog read.** `GET /api/v1/tool-definitions` returns native
  actions from the checksum-locked catalog (`execution_allowed: true`, with risk,
  lane, writer, idempotency, argument model and timeout) and discovered MCP tools
  (`execution_allowed: false`, with schema digest, revision and allowlist status),
  plus the catalog version and digest. Filters: `source`, `server_id`,
  `allowlist_status`.

Evidence: `tests/test_tool_definitions_api.py` (4 tests) checks the native list is
unique, allowlisted and carries authorization metadata (`device.install` is a
writer at `r2`, `case.status` is not a writer), that a discovered tool is listed as
`pending` with `execution_allowed: false` and does not leak into the native list,
that bad filter values are rejected, and that no server credential appears in the
response. The approval binding is covered by the updated broker, control-plane,
agent-turn and tool-call tests: one asserts a body without the digest is `422`,
another that a wrong digest is `409 approval.arguments_mismatch`.

### Turn history: the design decision, before building it

Contract §4.4/§4.6 describe a product Session and Turn that do not exist in this
build. Two candidate sources were checked, and neither can serve as-is:

- `GET /workbench/sessions` projects `agent_sessions`, which is the *per-role
  prompt binding* (planner / device_worker / …), not a product Session with a
  title, turn count and last turn. Overloading it would conflate two different
  things.
- `dsh_session_events` is the DSH mirror: hashes, `meta_json` and a hash chain,
  with message content deliberately redacted. It is a verification mirror, not a
  conversation log, so it cannot answer "what did the turn say".

The BFF already executes these turns itself (`AgentTurnCoordinator.run`
orchestrates planner -> harness -> checkpoint and returns the final response,
finish reason, usage, llm call id and tool runs), and already stores the
per-invocation pieces in its own tables (`agent_sessions`, `context_plans`,
`task_checkpoints`, `llm_calls`, `tool_runs`). So the missing piece is a
first-class **Turn record** for that existing execution, not a new authority:
persist one row per invocation (running -> terminal, with usage and tool run ids)
plus bounded message rows, and read them back through `GET /tasks/{id}/turns`,
`GET /turns/{id}` and `GET /turns/{id}/messages`.

Turn **cancel** is the part that needs care: a turn runs synchronously inside the
serialization lock, so cancelling means interrupting the harness run and letting
the coordinator settle the turn as `cancelled`, not writing a status the running
thread will overwrite. It lands together with the harness-side interruption, and
before the Session/Turn endpoints are advertised to the frontend.

## Documentation ownership

Per the Phase 3 brief, `docs/WORKBENCH_FRONTEND.md` belongs to the frontend phase
and the backend leaves it untouched - the backend's channel is this file. Earlier
backend rounds had updated it; that was reverted, and everything they recorded
lives here: the per-item available/still-unavailable list below is the input the
frontend phase should sync into `docs/WORKBENCH_FRONTEND.md`.

## 3D · Contract and compatibility closeout

- **Legacy mutations are classified, not guessed.** `src/cobble/api/compat.py` is
  the whole policy: 18 fact-creating legacy routes require an `Idempotency-Key`,
  10 idempotent controls are exempt *with a recorded reason*, and every workbench
  mutation stays required. A test asserts each classified route is one the
  application actually serves, so the list cannot drift from the routing table.
- **Deprecation is dated.** Every response from a deprecated route carries
  `Deprecation: true` and `Sunset: Wed, 30 Jun 2027 00:00:00 GMT` (removal
  release: post-Phase-4), including refusals. A concrete successor is advertised
  as `Link: <...>; rel="successor-version"`; a templated successor is left to the
  table rather than emitted with placeholders in it.
- **The requirement is deployment policy.** `server.require_idempotency_key`
  defaults to true (override `CAIRNRE_SERVER_REQUIRE_IDEMPOTENCY_KEY`); the test
  fixture relaxes it, production keeps it. Relaxing removes only the requirement:
  a volunteered key still gets replay protection, verified by a test that cancels
  a task twice with one key and gets the recorded answer both times.
- **Contract delta.** `docs/WORKBENCH_API_CONTRACT.md` gained chapter 14, listing
  what the delta added and the removal plan with field-by-field successors.
  No Phase 1/2 section semantics were rewritten.

- **Event coverage.** The stream now reports Task controls (`task.paused`,
  `task.resumed`, `task.cancelled`, `task.retry_requested`), `approval.decided`,
  `config.secret_ref_set` / `config.secret_ref_removed`, and `settings.updated`.
  Secret reference events name the paths and never the values. Session
  (`session.renamed`) and Turn (`turn.cancel_requested`) were already reported and
  now have stream assertions where those flows are tested.
  **CandidateFlag and Submission register no event type on purpose**: the BFF has
  no write path for either, so a type here would advertise a stream that can never
  fire. A test asserts that absence, so adding one later is a deliberate act.

Still open in 3D: DTO/error-code gaps found during real frontend integration,
which needs the frontend running against this BFF.

### Not yet done in 3C

> Disposition (Phase 4, 2026-12-01): items 1, 2 and 5 below are closed — see
> [`BACKEND_PHASE4_STATUS.md`](BACKEND_PHASE4_STATUS.md) §7 for the row-by-row
> discharge. Item 1 is closed as a **decision** (permanently absent), not as an
> implementation.

1. `POST /sessions` (explicit Session creation). The runtime binds a Session only
   when it has a Context Plan and a Turn, so an operator-created empty Session
   would be a fact with no execution behind it - that needs a decision, not just
   an endpoint. Detail, rename and turn cancel are done.
2. CandidateFlag create/ground/reject and Submission create. Grounding needs
   core's replay provider and the orchestrator verification path, so a BFF write
   endpoint would duplicate that logic or fake a verdict; reads are done.
3. ~~Settings read/write/version/audit~~ - done, scoped to the one field the
   backend enforces. The survey that produced the scope:

   | Field | Home | Verdict |
   | --- | --- | --- |
   | `retentionDays` | idempotency reservation TTL (`idempotency._RETENTION`) | writable and enforceable: the stored value sets `expires_at` on new reservations |
   | `logLevel` | `settings.server.log_level` from the process environment | read-only: it is startup configuration, so a write is refused with a reason rather than silently ignored |
   | `environment` | per-request field on Project/Challenge | already a real fact; a global default would be a second one |
   | `concurrency` | `max_concurrency` on the configuration resources | owned by `/workbench/configuration` |
   | `requireFlagConfirmation` | `submission_policy` on the Challenge | per-Challenge fact, not a global switch |
   | `autoApproveReadonly` | approvals are operator-decided | no autonomous auto-approval exists; wiring one is a security decision, not a settings row |
   | `redactSecrets` | the Session mirror always redacts | always on, and must not become switchable off |

   Storage: a `workspace_settings` row per environment with a `revision`, versions
   in a history table, and `expected_revision` on write. Audit: `audit_events.case_id`
   is `NOT NULL`, so a global Settings write cannot use the case chain;
   `workbench_events.scope_kind` already allows `global`, which is where it goes.
   `GET` must report the effective values, the read-only ones, and the unsupported
   ones with the interface that owns each - never a value that is not enforced.
5. Idempotency and revision coverage over the new writes, with the 3D
   compatibility pass. (The idempotency middleware already covers every mutation
   under `/api/v1/workbench/`, DELETE included.)

### Not yet done in 3B

> Disposition (Phase 4, 2026-12-01): item 2 is closed (the release is in
> `ConfigurationService.delete` and is asserted by the event-coverage test). Item 1
> is carried over: `restore_plaintext_secrets()` is migration `0023`'s documented
> down path, so dropping the column is a release-cycle decision, not a code change
> — see [`BACKEND_PHASE4_STATUS.md`](BACKEND_PHASE4_STATUS.md) §7.

1. Drop `secret_json` from both tables once no field database needs the rollback
   target (migration 0023, down path = `restore_plaintext_secrets()`).
2. Deregister the owner reference when a configuration is deleted (that DELETE
   endpoint lands with 3C).

## Phase 3C · Workbench product write APIs

Not started. Session/Turn/Task-action/Approval(`arguments_sha256`)/CandidateFlag/
Submission/ToolDefinition/Settings/configuration-delete-default-rollback remain
unimplemented from the frontend's point of view
(`docs/WORKBENCH_FRONTEND.md`, "Unsupported backend surfaces").

## Phase 3D · Contract and compatibility closeout

Partially started: contract section 13 and the core error-code/envelope contract
exist. Legacy `/cases` and `/tasks` mutations are still outside the unified
idempotency middleware, and no `Deprecation`/`Sunset` schedule is published yet.

## Required answers (current)

- **Are Project/Challenge off BFF primary-write?** **Yes.** Core owns the domain
  model, schema, policy and events; every create/update/archive/import goes
  through `wb-apply`, and the BFF's tables are a projection it rebuilds from a
  core export. What is *not* moved: artifact content and the `challenge_attachments`
  artifact links, plus Case records, all of which remain control-plane resources.
- **Are secrets off plaintext SQLite?** **Yes.** Model/MCP credentials go to
  core's AES-256-GCM store and the BFF writes `secret_json = '{}'`; no serving
  path reads it. Every write registers its owner, so core refuses to delete a
  secret a configuration still uses. The legacy column is emptied by a startup
  migration (with a restore down path) and is dropped in a later migration.

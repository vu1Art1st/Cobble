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
  `pytest -q` → 203 passed (exit 0, no failures); `ruff check`/`ruff format --check` clean on every file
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

### Not yet done in 3B

1. Wire the control plane onto the store: typed client, `secret-set|get|list`
   verbs behind the configuration API, and reference registration when a
   configuration names a secret.
2. Migrate `configuration_resources.secret_json` into core, then drop the column
   (with a down path) and stop returning secrets from any BFF response.
3. Redaction assertions across BFF logs, audit rows, SSE payloads, error
   responses and test output.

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
- **Are secrets off plaintext SQLite?** **Core is ready; the BFF is not switched
  over yet.** Core now has a real secret store (AES-256-GCM, master key separate
  from the ciphertext, versions, rollback, reference checks, health) reachable
  through `cobble secret-*`. The control plane still reads and writes
  `configuration_resources.secret_json` in plaintext: wiring the BFF onto the
  store, migrating that column and deleting it are the remaining 3B work, so the
  old plaintext answer still holds for the BFF database.

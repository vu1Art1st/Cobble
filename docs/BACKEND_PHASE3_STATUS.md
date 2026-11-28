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
- Contract delta section 13.1.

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

### Not done yet (3A remainder)

- BFF routes still read/write their own `projects`/`challenges` tables. Core is
  not yet in the BFF write path, so **the BFF is still the primary writer**.
- BFF primary-write removal, projection rebuild-from-core in the BFF, and
  republishing the workbench SSE stream from core events are pending.

## Phase 3B · Secret Store

Not started. API keys, MCP headers/env, and platform credentials are still stored
in control-plane SQLite columns as plaintext.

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

- **Are Project/Challenge off BFF primary-write?** **No, not yet.** Core now owns
  the domain model, schema, policy, and event emission, and exposes a stable
  import/export/rebuild surface, but the BFF still serves and writes its own
  tables. The remaining 3A step is routing the BFF through core and deleting the
  primary-write path.
- **Are secrets off plaintext SQLite?** **No.** Phase 3B has not started.

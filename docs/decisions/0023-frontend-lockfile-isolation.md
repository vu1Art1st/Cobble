# ADR-0023: Frontend Lockfile Isolation

> Status: accepted
> Date: 2026-10-26
> Owners: CairnRE maintainers
> Supersedes: none

## Context

The frontend was added to the root pnpm workspace, which made `pnpm-lock.yaml` contain
both CairnRE UI dependencies and the pinned DSH Harness graph. `manifests/dsh.lock.json`
pins the SHA256 of the root lockfile. Any frontend dependency update therefore changed
the DSH lock hash even when no Harness package changed, causing a false lockfile contract
failure.

## Decision

Keep `harness/` in the root pnpm workspace and make `frontend/` its own pnpm workspace
with `frontend/pnpm-lock.yaml`.

The root `pnpm-lock.yaml` remains the DSH base lockfile pinned by
`manifests/dsh.lock.json`. Frontend dependencies are installed and frozen separately:

```text
pnpm install --frozen-lockfile
pnpm --dir frontend install --frozen-lockfile
```

`mise run install` and `mise run sync` execute both commands. Harness profile lockfiles
remain independent and continue to be checked by `verify-harness-manifest.ps1`.

## Alternatives considered

- Update the DSH base lock hash whenever frontend dependencies change. Rejected because
  unrelated UI changes would keep invalidating the Harness contract.
- Pin only the DSH package entry instead of a lockfile. Rejected because transitive
  resolver drift would no longer be detectable.
- Keep one shared lock and remove the lockfile hash check. Rejected because it weakens
  the frozen Harness baseline.

## Consequences

### Positive

- DSH base lock verification no longer depends on frontend dependency updates.
- Frontend and Harness dependency graphs can be upgraded and reviewed independently.
- Both graphs still fail closed with frozen lockfiles.

### Negative

- Two pnpm installation commands and lockfiles must be maintained.
- CI and local setup must install the frontend workspace explicitly.

### Security and privacy

- Both lockfiles pin exact integrity hashes.
- The DSH base lock and profile locks remain independently verifiable.
- No network access is required when packages are already cached or in the offline store.

## Migration and compatibility

The root workspace drops `frontend`. The frontend gains
`frontend/pnpm-workspace.yaml` and `frontend/pnpm-lock.yaml`. Existing frontend commands
using `pnpm --dir frontend` remain valid.

## Verification

- `pnpm install --frozen-lockfile` succeeds for the root DSH workspace.
- `pnpm --dir frontend install --frozen-lockfile` succeeds for the frontend workspace.
- `mise run harness-check` validates the restored root lockfile hash.
- Frontend typecheck, tests, and build continue to pass.

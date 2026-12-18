# 0032: Naming unification and compatibility window

- Status: accepted
- Date: 2026-12-18
- Owners: Cobble maintainers
- Supersedes: none

## Context

The codebase still carries the absorbed CairnRE name in environment variables,
database/file names, DSH profile and patch names, provider ids, npm package
names, HTTP headers, localStorage keys, test sentinels and prompt templates.
The Phase 5 review counted roughly 410 occurrences across about 104 files,
concentrated in the control plane, harness assets, docs and a few frontend
files. Go core and the Python worker have no occurrences.

A blind rename would silently lose configuration (old env vars would fall back
to defaults), make historical SQLite data appear to disappear, break DSH
profile discovery and split model usage by provider id.

## Decision

1. **Target naming.** `CAIRNRE_*` → `COBBLE_*` (group layout preserved);
   `CAIRN_*` test/run markers → `COBBLE_*`; `VITE_CAIRN_*` → `VITE_COBBLE_*`;
   npm `cairnre-*` / `@cairnre/*` → `cobble-*` / `@cobble/*`; DSH profile and
   patch names `cairn-*` → `cobble-*`; provider ids `cairn-mock`/`cairn-strata`
   → `cobble-mock`/`cobble-strata` (old ids remain readable); database and
   prompt state names `cairnre.sqlite3`/`cairn-prompt/` →
   `cobble.sqlite3`/`cobble-prompt/`; symbols `CairnError`/`CairnApiError` →
   `CobbleError`/`CobbleApiError`; header
   `X-Cairn-Artifact-SHA256` → `X-Cobble-Artifact-SHA256`; git assets
   `harness/*/cairn-*` → `harness/*/cobble-*`.
2. **Historical documents are not rewritten.** `docs/PROJECT_HISTORY.md`, ADRs
   0001–0030 and `docs/migration/` keep their historical wording.
3. **Three compatibility classes.**
   - **A, persistent surfaces** (env vars, database file name, DSH profile name,
     localStorage keys, provider ids, HTTP headers): new name wins, old name is
     still accepted with a deprecation WARN for at least one release cycle.
     Conflicting values resolve to the new name and warn. Old data files and
     old profile directories are never deleted.
   - **B, cross-end atomic surfaces** (npm package name + lockfiles + patches,
     the SHA256 header between server and frontend): switched atomically in one
     change, with no alias.
   - **C, internal-only** (`CairnError`, comments, log prefixes, docstrings):
     hard-switched once.
4. **Database migration is copy-only.** A new default file
   `control-plane/data/cobble.sqlite3` is introduced, but when the old
   `cairnre.sqlite3` exists and the new one does not, startup falls back to the
   old file with a WARN (or an explicit `--migrate-db` copies it after a backup
   under `var/backup/`). Rename is not used and the old file is never removed.
5. **Deprecation window**: one release cycle (about 4–6 weeks). Removing the
   aliases is a separate change after the window.
6. **Test sentinels change together.** `CAIRN_*_OK`/`*_MARKER` values, the fake
   provider and the asserting tests must move in the same change so a mismatch
   cannot produce a false green.

## Alternatives considered

- **Big-bang rename with no aliases.** Rejected: old env vars silently fall
  back to defaults and old databases look empty.
- **Keep Cairn names forever.** Rejected: product identity remains ambiguous
  and grep-based audits keep reporting false positives.
- **Rewrite historical ADRs.** Rejected: ADRs are historical records; rewriting
  them destroys the audit trail.

## Consequences

### Positive

- One product name across config, runtime and docs.
- Old installations survive the switch without manual data surgery.
- History remains truthful.

### Negative

- The alias layer is temporary code that must be removed after the window.
- Provider ids will appear in two forms in old usage rows until reports merge
  them; old rows are not rewritten.

### Security and privacy

- Conflicting old/new env values log a warning without printing secrets.
- No credential or database content is copied outside its existing location;
  migration backups stay under `var/backup/`.

## Migration and compatibility

Phased order: P1 `CairnError`; P2 `CairnApiError`/`VITE_CAIRN_*`; P3 test
sentinels; P4 harness directories, patches, plugin names and provider id; P5
npm scope/package names and lockfiles atomically; P6 env alias layer and
`start.sh` dual-mode `/proc/<pid>/environ` port lookup; P7 database file and
prompt-state directory with copy-only migration; P8 prompt template and
operational docs. Removal of aliases is outside this phase.

Rollback: P1–P5 are revertible by git; P6's alias layer is itself the rollback
insurance; P7 leaves the old file in place so rollback is a configuration
change.

## Verification

- `rg -i cairn` outside the whitelist (`PROJECT_HISTORY.md`, ADRs 0001–0030,
  `docs/migration/`) returns nothing.
- Starting with only `CAIRNRE_SERVER_PORT` set logs a WARN and serves on that
  port; setting both prefers `COBBLE_*`.
- Starting without creating a new database reads the old cases/evidence;
  creating a new database uses it.
- With only `$DSH_HOME/profiles/cairn-sdk` present, diagnostics gives a clear
  migration hint.
- A frontend with old localStorage keys keeps its view, theme and selected
  case; both SHA256 response headers are accepted.
- Full gates: `start.sh build/status` (bash + zsh), `go vet/test`, `pytest`,
  `pnpm build`, `m6_harness_test.sh`, Playwright suites.

# ADR-0030: Profile capability namespaces map to manifest tool namespaces

> Status: accepted
> Date: 2026-11-28
> Owners: Cobble core
> Supersedes: none
> Related: ADR-0027 (native subagent/shell/web namespaces), ADR-0029 (backend boundary)

## Context

`profiles/{contest,full,mini}.yaml` declare a `tools` list that is a set of
**capability namespaces** — `case`, `device`, `frida`, `reverse`, `network`,
`evidence`, `shell`, `web`, `subagent`. That vocabulary is authoritative in two
places: `internal/profiles` (`allowedTools` / `Namespaces()`) and the control
plane (`control-plane/src/cobble/tools/contracts.py`, `enum ToolName`, documented
as "the only model-facing tool namespaces").

`tools/manifest.json` is a different registry: the worker's whitelist of **22
executable commands** (`file`, `tshark`, `rabin2`, `python_crypto`, …).

`cmd/cobble run` joined the two with `manifest.Filter(profile.Tools)`, but
`Filter` compared profile entries against `Tool.Name` while its own doc comment
promised "tool namespaces". The intersection was therefore always empty, so
every profile produced `profile exposes no tools` and exited 1. The defect
shipped with `dd160c3` and meant `cobble run`, `scripts/m4_test.sh` and
`scripts/m5_test.sh` could never pass, while `start.sh check` still reported
"检查通过" because it only validated the contest platform connection.

A decision is required because the three repairs (map namespaces onto tools,
rewrite the profiles as tool lists, or add a `namespace` field to the manifest)
all change a product contract.

## Decision

Keep the profiles' semantics: a profile's `tools` list always means **capability
namespaces**. Teach the manifest to speak the same vocabulary.

1. `tools/manifest.json` gains a required `namespace` on every tool. A tool has
   exactly one primary namespace.
2. `internal/tools.Manifest.Filter` matches `Tool.Namespace` only — never
   `Tool.Name` — and returns `(filtered *Manifest, unmatched []string)`. The
   unmatched list preserves declaration order and is deduplicated.
3. `cmd/cobble` gains a `profile-check` subcommand that runs before any state is
   opened, and `start.sh check` invokes it before `platform-check`, so a profile
   that exposes no tools fails at deploy time instead of at first round.
4. Declared-but-unimplemented namespaces are reported, not fatal: `full` declares
   `device`/`frida`/`shell`/`subagent`, which have no worker tools. They produce
   a WARN listing the unmatched namespaces plus the namespaces the manifest can
   serve. Startup fails only when the *whole* selection is empty.

Namespace assignment (manifest side):

| namespace | tools |
|---|---|
| `case` | file, strings, xxd, python_script, binwalk, seven_zip, tar, unzip |
| `evidence` | exiftool, log_analysis, zbar |
| `reverse` | objdump, rabin2, radare2, readelf, upx, ghidra, python_crypto |
| `network` | tshark, capinfos, scapy |
| `web` | curl |

Resolved profiles: `contest`/`mini` → 21 tools (everything except `curl`);
`full` → 22 tools.

## Alternatives considered

- **Rewrite the profiles to list concrete tool names.** Rejected: it duplicates
  the manifest in three files, breaks the existing control-plane vocabulary, and
  makes `full`'s capability intent (`shell`, `subagent`) inexpressible.
- **Add a namespace→tool map inside `Filter`.** Rejected: the mapping is data,
  not code. Keeping it in the manifest preserves "one fact, one writer" —
  the manifest remains the single source of truth for executable tools.
- **Hard-fail on any unmatched namespace.** Rejected: `full` legitimately declares
  control-plane-only capabilities, so this would make the full profile unusable.
  Reported-as-warning keeps the intent visible without blocking startup.
- **Leave profiles/preflight alone and only fix `Filter`.** Rejected: `check`
  would keep reporting success for a configuration that cannot start.

## Consequences

### Positive

- `cobble run` starts again under all three profiles; `m4`/`m5` are unblocked.
- A missing or misspelled namespace is now visible (WARN with the namespace name)
  instead of silently shrinking the tool set.
- `start.sh check` fails fast on profile/manifest incompatibility.
- `internal/profiles/profile_wiring_test.go` exercises the real repository
  artifacts, so a namespace typo breaks the build instead of production.

### Negative

- Every new tool must declare a `namespace`; `LoadManifest` rejects a manifest
  without one. This is intended friction.
- A tool belongs to one namespace only, so it cannot be granted by two
  capabilities at once. Revisit if a tool genuinely serves two profiles.

### Security and privacy

- No change to approval, lane, or audit behavior. Filtering remains
  allow-list-only: an unknown namespace grants nothing rather than everything.

## Migration and compatibility

- `tools/manifest.json` schema is backward incompatible for external manifests:
  `namespace` is required. Any out-of-repo manifest must add it.
- `Manifest.Filter` signature changed from `Filter([]string) *Manifest` to
  `Filter([]string) (*Manifest, []string)`. It has a single production caller.
- Profiles are unchanged, so no runtime configuration migration is needed.
- Rollback: reverting this ADR restores the previous (broken) startup behavior;
  there is no partial state to clean up.

## Verification

- `tools/bin/go vet ./...` and `tools/bin/go test -count=1 ./...`.
- `internal/tools/filter_test.go`: namespace matching, tool names never match,
  unmatched ordering/dedup, empty-selection reporting.
- `internal/profiles/profile_wiring_test.go`: repository profiles × repository
  manifest resolve to non-empty tool sets; manifest namespaces ⊆ profile
  vocabulary; `contest` exposes `strings`; `curl` only in `full`.
- `cobble profile-check` for `contest`/`mini`/`full`; `start.sh check` under bash
  and zsh; `scripts/m4_test.sh` end-to-end.

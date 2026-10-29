# CairnRE Absorption Acceptance Record

Date: 2026-10-29

## Absorption Status

- Status: Complete.
- Completion baseline: `155f231 Merge CairnRE integration into main`.
- The source inventory contains 101 backend Python files, 26 backend test files, 41 frontend source files, and 27 ADRs; every relative source path is represented in Cobble.
- Cobble retains additional backend, test, frontend, and ADR files introduced during integration.
- Remaining product capabilities are functional iterations tracked in `docs/NEXT_ITERATION_PLAN.md`; they are not migration blockers.

## Recoverability

- Checkpoint commit: `572f3c991c05727e82c3f6bc181ac5b613bd9f26`
- Git bundle verified as complete.
- Source archive and bundle SHA256 verification passed.
- Independent recovery worktree contains originally untracked Frida sessions, React UI, and ADR files.

## Implemented in This Slice

- CairnRE control plane, React workbench, ADB/Frida/JADX tools, audit/evidence/approval stores migrated.
- Cobble Case projection for local challenge bundles is idempotent and path-checked.
- Cobble native Shell, Web, and SubAgent actions registered through ToolBroker.
- ToolBroker risk gates:
  - Shell: R3, writer, process lane.
  - Web: R2.
  - SubAgent spawn: R2.
- DSH is a lazy optional dependency; the core imports and starts without it.
- Full profile serves the built React workbench; contest and mini do not load it.
- Full, contest, and mini profiles are checked by Go tests and profile packaging manifests.

## Verification

- Go: `go test ./...` passed for all packages.
- Go: `go vet ./...` passed.
- Python: full control-plane pytest suite passed: 143 tests.
- Python: Ruff and formatting checks passed.
- Python: mypy strict passed for 104 source files.
- Frontend: TypeScript strict check passed.
- Frontend: Vitest passed: 7 tests.
- Frontend: Vite production build passed.
- Clean control-plane environment installed from `uv.lock` without the DSH extra; `deepseek_harness` was absent and application import passed.
- Full UI smoke: static page and health endpoint passed.
- Shell smoke: request stopped at approval gate and returned an approval ID.

## Functional Follow-ups

- Real Android device/Frida execution was not available in this slice; fake-provider tests remain the deterministic gate.
- Persistent interactive shell sessions and full browser automation remain future native adapters.
- Deferred product capabilities remain recoverable in the checkpoint and are scheduled in `docs/NEXT_ITERATION_PLAN.md`.
- These follow-ups extend the absorbed platform and do not reopen the CairnRE absorption task.

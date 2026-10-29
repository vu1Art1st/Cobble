# CairnRE to Cobble Migration Mapping

Source checkpoint: `572f3c991c05727e82c3f6bc181ac5b613bd9f26`
Source backup: `/home/xue/migration-backups/cairnre-572f3c9/`
Original source: `/home/xue/CairnRE` on branch `checkpoint/pre-cobble-migration`

| CairnRE source | Cobble destination | Migration treatment |
| --- | --- | --- |
| `backend/src/cairn/` | `control-plane/src/cobble/` | Package renamed; domain, storage, API, evidence, approval, audit, device, Frida, and JADX code retained |
| `backend/migrations/` | `control-plane/migrations/` | Kept as versioned schema migrations |
| `backend/config/` | `control-plane/config/` | Rebranded and made cross-platform; DSH disabled by default |
| `backend/tests/` | `control-plane/tests/` | Kept; added Cobble projection, optional-DSH, and native capability tests |
| `frontend/` | `frontend/` | Kept; rebranded, extended with controlled execution view |
| `harness/` | `harness/` | Kept as optional external DSH adapter assets, not a core startup dependency |
| `docs/decisions/` | `docs/decisions/` | Kept and extended with ADR 0026 and 0027 |
| `uv.lock`, `pyproject.toml`, `mise.toml` | `migration/cairnre/` | Original lock/config retained for provenance |
| source file inventory and SHA256 | `migration/cairnre/` | Backup evidence retained |

## Deliberate Adaptations

- Full profile uses Cobble-native runtime and state as the authority.
- DSH and pi-ai are not vendored or imported by default startup.
- Session experience reads Cobble session and event semantics; DSH Session Mirror remains an optional adapter path.
- Shell, Web, and SubAgent were reimplemented as native ToolBroker actions.
- Unrelated CairnRE capabilities remain in the checkpoint and are not deleted.
- `node_modules`, virtual environments, runtime data, credentials, evidence, and caches are intentionally excluded.

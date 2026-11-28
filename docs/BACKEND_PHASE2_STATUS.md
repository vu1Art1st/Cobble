# Backend Phase 2 Status

> Date: 2026-10-31
> Branch: `codex/backend-phase2`
> Baseline: `1f9c4b1`

## Implemented

- Additive migrations `0016` through `0020` for Project/Challenge, durable Idempotency-Key records, Workbench events, configuration health/MCP ToolDefinitions, and Report attempts.
- Stable legacy Project/Challenge backfill with `source_id`, `source_hash`, `projection_version`, and the read-only `legacy_case_projection` view.
- Project/Challenge CRUD, archive, bundle import, attachments, Case scope triggers, and production/test isolation.
- Principal/method/route scoped idempotency with response replay, conflict detection, concurrent single-result execution, restart persistence, and 25-hour retention.
- Real bounded ModelProfile and MCP validate/discover probes with local fake HTTP/SSE/stdio coverage.
- Append-only Workbench event stream with `<stream_epoch>:<seq>` replay and project/case/session/task SSE endpoints.
- Queued asynchronous Reports, model-only DSH Reporter runner, immutable Markdown Artifacts/Revisions, failure preservation, explicit deterministic fallback, and restart recovery.
- The model-only DSH patch keeps the low-level filesystem and shell service providers required by the SDK JSON-RPC bootstrap while all executable tool plugins remain disabled. Harness patch paths now resolve from `control-plane/config` to the repository-level `harness/` and `var/dsh-home` (moved from `.runtime/dsh-home` by the 2026-11-28 runtime consolidation).

## Compatibility

- Existing UUID and `case_` IDs remain unchanged.
- Legacy Case creation still works and creates/reuses stable legacy Project/Challenge rows.
- Legacy `/api/v1/cases`, `/api/v1/tasks`, and other non-Workbench routes remain adapters without mandatory Idempotency-Key during the grace period.
- `docs/WORKBENCH_API_CONTRACT.md` section 12 documents the exact DTO, error, event, and frontend delta.

## Remaining Risks

1. Project/Challenge persistence is currently single-writer in the BFF. The equivalent stable Cobble-core domain interface is not yet available, so moving these resources behind Cobble core remains a required follow-up. No dual write exists today.
2. Discovered MCP tools are persisted as `pending` and cannot execute. Activation must still go through the static ToolBroker allowlist/schema path.
3. API keys, MCP headers, and environment values are write-only at the API boundary but are still stored in the control-plane SQLite secret columns. A dedicated secret backend remains required for production hardening.
4. Real provider probes are covered with local fake HTTP servers; credentialed external provider acceptance has not been run.
5. Report workers are process-local threads with database recovery. Multiple API processes need a durable job lease/claim mechanism before horizontal scaling.
6. The legacy compatibility routes still bypass mandatory Workbench idempotency until they are retired or migrated behind the same middleware.

## Next Steps

1. Add a stable Cobble-core Project/Challenge domain API and convert the BFF tables into replayable projections.
2. Move secrets to a dedicated encrypted store and add rotation/retention policy.
3. Add ToolBroker MCP execution adapters after allowlist approval.
4. Add a cross-process Report job lease and provider-level acceptance environment.
5. Retire no-key compatibility writes and require idempotency on all remaining mutation adapters.

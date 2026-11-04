# Workbench frontend integration

Branch: `codex/frontend-integration`. The branch starts at frontend `f75f330` and merges backend `main` `1f9c4b1` (merge `08548fc`). `codex/backend-phase2` had no commits beyond `1f9c4b1` when audited.

The fixed navigation remains Overview, Conversations, Tasks, Challenges, Reports, Evidence, Tools, Models, MCP, Agents and Settings. Screens use `src/lib/workbench-api.ts`; resource adapters live under `src/lib/workbench/`.

## Runtime boundary

- Default mode is remote HTTP at `/api/v1/workbench`. `VITE_WORKBENCH_API_BASE_URL` optionally supplies an origin.
- `VITE_WORKBENCH_DATA_MODE=mock` is the only way to enable the lazy-loaded test adapter. Production defaults to remote and does not bundle `workbench-test-fixtures.ts` or the localStorage adapter.
- `VITE_WORKBENCH_ENVIRONMENT=test` explicitly selects the isolated test environment. Omitting it always selects production.
- HTTP handling includes a common origin, JSON/error envelopes, `request_id`, AbortSignal, 15-second request timeouts, generated Idempotency-Key values, If-Match revisions and opaque cursor traversal.
- SSE uses a streaming fetch with `Last-Event-ID` and event deduplication. The absent global SSE endpoint produces an explicit polling notice and a 15-second refresh fallback, not a live health indicator.
- Pages do not call fetch or localStorage directly. Missing endpoints never write fallback business state.

The fixture file and legacy types are retained only for the explicit mock/test adapter. They are not a production runtime source. Remote mode has no Demo data/local Mock Adapter sidebar label.

## Resource status

| Resource | Integration status | Current field/behavior boundary |
| --- | --- | --- |
| Dashboard | Directly connected | Counts, token/cache totals and pending approvals come from the backend. Cache hit rate, tool success rate, activity and runtime worker health are not projected. |
| Case | Directly connected read list | Used to scope reports, evidence and tool runs. |
| Session | Connected read list, fields limited | `title`, challenge, model and usage are not returned. Turn/message history, create, update and submission are unavailable. |
| Task | Connected read list | Cursor traversal and status mapping are implemented. Search is local to the loaded list; progress, usage, duration, model and optional session relationship are not returned. Mutation is blocked. |
| Challenge | Connected legacy Case projection | Challenge is still a Case projection, not independent Project/Challenge facts. Project, category, score, flag format, attachments and submission outcomes are unavailable. |
| ModelProfile | Connected list/create/update/validate | If-Match revision is used. API keys are write-only; only credential hints render. Test is structural validation, not a provider handshake. Delete/default/rollback is not implemented by the backend. |
| McpServer | Connected list/create/update/discover | Structure validation only. No handshake, tool discovery, health, calls or failure-rate facts are claimed. Delete/enable routes/rollback is not implemented by the backend. |
| AgentProfile | Connected list/create/update | Revisioned writes use If-Match. Delete/rollback is not implemented by the backend. |
| Report | Connected list/create/retry/content/revisions | Deterministic persisted Markdown only, not model-authored reporting. Content and revision restore are real. |
| Evidence/Artifact | Connected through compatibility `/api/v1` routes | List and original content reads are real. ToolRun/Turn/Session relationships are not returned. |
| ToolRun/Approval | Compatibility reads only | ToolDefinition catalog and Workbench decision routes are unavailable. No local approval success is shown. |
| Settings | Explicitly unavailable | No settings endpoints exist; no local form state is persisted. |

## Backend gaps and reproduction

1. **Conversation and control endpoints are absent.** `POST /sessions`, `GET /sessions/{id}/turns`, `GET /turns/{id}/messages`, `POST /sessions/{id}/turns`, Task retry/cancel/pause and Workbench approval decisions return 404. Open Conversations: history and composer are blocked. Open Tasks: mutation is blocked. Required fields include stable message IDs, turn usage, tool/evidence links, approval `arguments_sha256` and persisted errors/request IDs.
2. **Global Workbench SSE is absent.** `curl -i http://127.0.0.1:18765/api/v1/workbench/events` returns 404. The UI shows polling fallback. Implement the contract envelope, bounded replay, keepalives and `<stream_epoch>:<seq>` resume before marking the stream live.
3. **Configuration and Report idempotency is not persisted.** The client sends `Idempotency-Key`; replay/conflict storage is not implemented by current routes. Repeating Report creation with the same key creates independent work instead of a guaranteed replay. UI handling of `409 idempotency.key_conflict` is fault-injection tested, not a claim of backend support.
4. **Report retry failures are not persisted on Report.** Reproduce by generating a valid Report, changing its Reporter to `permission_mode=executable`, then calling `POST /reports/{id}/retry`. The route returns `400 report.agent_invalid`; the Report remains `completed` with `failure=null`. Preserve the previous Artifact but also store the failure/request ID and expose it through `failure` as required by the UI contract.
5. **Project/Challenge facts and list fields are incomplete.** `GET /challenges` returns `challenge_id`, `case_id`, title, status, source, environment and timestamps only. Project/category/score/flag/attachment/submission data cannot be restored. No independent challenge import, artifact list or grounded candidate submission exists.
6. **Task/Session projections lack display and control fields.** Task lacks challenge/session links, model, progress, usage, duration and `can_retry/can_cancel`; Session lacks title/challenge/model/usage. The UI labels these `Not projected`, never zero or a fixture value.
7. **ToolDefinition and MCP runtime discovery are unavailable.** `/tool-definitions` and MCP health/discovery facts are missing. Current `/test` and `/discover` return structural validation (`valid`, `healthy`, `tools`, `errors`). Empty tools are displayed as no handshake, never healthy.
8. **Configuration deletion/default/rollback and settings are absent.** DELETE for the three configuration resources, model global default, rollback and runtime/retention/safety settings have no routes. These controls are omitted or blocked rather than written to localStorage.
9. **Report generation is deterministic.** `POST /reports` returns 202 and a completed Markdown Artifact, but the content is deterministic from the restricted projection. It must not be represented as Reporter model inference.
10. **Contract list scoping differs from implementation.** Current Dashboard/lists default to production and do not require `project_id`/`case_id`/`challenge_id`; Report and Evidence lists are aggregated per Case by the frontend. Backend Phase 2 must supply the stable scope before enforcing cross-resource pagination/filter semantics.

## Verification

Run from the remote worktree, not Windows:

```bash
cd /home/xue/Cobble-worktrees/frontend-integration/frontend
/home/xue/.local/node24/bin/node node_modules/typescript/bin/tsc -p tsconfig.json --noEmit
/home/xue/.local/node24/bin/node node_modules/vitest/vitest.mjs run
/home/xue/.local/node24/bin/node node_modules/vite/bin/vite.js build
VITE_WORKBENCH_ENVIRONMENT=test VITE_CAIRN_PROXY_TARGET=http://127.0.0.1:18765 \
  /home/xue/.local/node24/bin/node node_modules/vite/bin/vite.js --host 127.0.0.1 --port 5174 --strictPort
/home/xue/.local/node24/bin/node playwright-remote-integration.mjs
```

Results: TypeScript strict passed; 4 Vitest files / 14 tests passed; production build passed with no fixture/secret match. Real backend health smoke passed. Real Model/MCP/Agent create and revision update passed, including real `409 resource.revision_conflict`. Report create/content/retry/revisions and Evidence/Artifact reads passed.

Backend pytest for Workbench, Configuration and Reports passed (6 tests). Playwright passed at 1440x1000, 1024x768 and 390x844: no horizontal overflow or page errors. Browser flows cover Model/MCP/Agent create and refresh recovery, credential non-echo, structural validation, Report generate/regenerate/revision restore, Evidence content, 401, network failure, timeout, revision conflict and idempotency conflict display. The last two conflict envelopes are injected to validate UI behavior. Normal business responses were 200/201/202; only the unsupported global SSE route returned 404. Aborted requests are navigation/teardown cancellation or deliberate failure injection, not hidden backend failures.

Artifacts and screenshots: `/home/xue/Cobble-worktrees/frontend-integration/task/frontend-integration/playwright/`. API response artifacts: `/home/xue/Cobble-worktrees/frontend-integration/task/frontend-integration/`.

Merge recommendation: merge backend Phase 2 and resolve the gaps above before merging this branch to main. Do not treat structural validation, injected errors, deterministic Reports or the explicit mock adapter as production backend capabilities.

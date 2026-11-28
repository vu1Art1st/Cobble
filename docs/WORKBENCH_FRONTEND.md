# Workbench frontend integration

Branch: `codex/frontend-integration`. It contains the frontend realignment, the
Phase 2 backend merge, and the contract synchronization verified against a live
remote backend.

The fixed navigation remains Overview, Conversations, Tasks, Challenges,
Reports, Evidence, Tools, Models, MCP, Agents and Settings. Screens use
`src/lib/workbench-api.ts`; resource adapters live under `src/lib/workbench/`.

## Runtime boundary

- Default mode is remote HTTP at `/api/v1/workbench`. `VITE_WORKBENCH_API_BASE_URL` optionally supplies an origin.
- `VITE_WORKBENCH_DATA_MODE=mock` is the only way to enable the lazy-loaded test adapter.
- `VITE_WORKBENCH_ENVIRONMENT=test` explicitly selects the isolated test environment. Omitting it selects production.
- HTTP handling includes common error envelopes, request IDs, AbortSignal, 15-second request timeouts, generated Idempotency-Key values, If-Match revisions and opaque cursor traversal.
- SSE accepts standard `retry`, `id`, `event` and `data` frames. Event IDs must use `<stream_epoch>:<seq>`; reconnects send `Last-Event-ID` and deduplicate replay.
- The global event endpoint is an exact global scope. Pending Reports additionally subscribe to their owning Case scope so `report.started` and `report.completed|failed` refresh the UI.
- Missing endpoints never write fallback business state.

## Resource status

| Resource | Integration status | Boundary |
| --- | --- | --- |
| Dashboard | Connected | Uses Phase 2 project, challenge, solved, case, task, evidence, tool, approval and usage counters. |
| Project | Connected read adapter | Full Project DTO is mapped and used to resolve Challenge project names. No Project screen is exposed yet. |
| Challenge | Connected | Full Phase 2 DTO: project, category, score, status, flag format, submission policy, attachments, linked cases and revision. |
| Case | Connected read list | Project and Challenge IDs are projected through the Phase 2 DTO. |
| Session | Connected read list | Includes project, challenge and task IDs. Turn history is now available per task, session and turn. Turn cancel and Session title/status editing remain unavailable. |
| Task | Connected read list | Includes project and challenge IDs. Search is local to the cursor-loaded list; task control remains unavailable. |
| Report | Connected async lifecycle | Create and retry accept `202`, use durable Idempotency-Key requests, display `queued|running|completed|failed`, generation mode and attempt count, and persist versions/Artifacts. |
| Evidence/Artifact | Connected through compatibility `/api/v1` routes | List and original content reads are real. |
| ModelProfile | Connected live probe | Validation executes a real models request and one-token inference. Stable error codes are rendered instead of local-only validation claims. |
| McpServer | Connected live discovery | Discovery executes JSON-RPC initialize and tools/list; returned tools are displayed as pending and non-executable. |
| AgentProfile | Connected | Revisioned writes use If-Match and durable idempotency. |
| ToolRun/Approval | Compatibility reads | Workbench approval decisions and the ToolDefinition catalog remain unavailable. |
| Settings | Explicitly unavailable | No local form state is persisted. |

## Unsupported backend surfaces

- Conversation turn history and message submission.
- Task retry, cancel and pause controls exist (`POST /api/v1/tasks/{id}/{pause,resume,cancel,retry}` plus `can_*` flags); the UI still needs to call them.
- CandidateFlag submission and authoritative attempt outcomes.
- Workbench approval decisions need `arguments_sha256` (available).
- Settings and runtime safety controls. (Configuration delete now exists; a project
  default is set through `PATCH /projects/{id}` with `default_model_id` /
  `default_agent_id`, and rollback exists for all three configuration kinds.)
- Native Project/Challenge bundle file picker. The backend import route exists, but this branch does not expose the file workflow.

## Verification

Run from the repository checkout, not Windows:

```bash
cd frontend
pnpm run typecheck
pnpm test
pnpm run build
pnpm exec node playwright-phase2-integration.mjs
```

The Phase 2 live check starts an in-process local MCP server and the repository
mock model provider, then runs against `control-plane` on `127.0.0.1:18765` and
Vite on `127.0.0.1:5174`.

Verified outcomes:

- TypeScript strict check passed.
- 5 Vitest files / 19 tests passed.
- Production build passed.
- Durable idempotency replay returned `Idempotency-Replayed: true`; body mismatch returned `409 idempotency.key_conflict`.
- Reports returned `202` for create and retry, advanced through the real DSH model-only runner, persisted immutable versions, and survived reload.
- Case-scoped SSE updated a pending Report without polling.
- Model probe failure rendered `model.validation_*`; MCP discovery rendered the real `echo` tool as pending.
- Desktop 1440x1000, laptop 1024x768 and mobile 390x844 passed all ten routes with no horizontal overflow.

Artifacts: `var/evidence/frontend/playwright-phase2/` (gitignored runtime output).

- Turn history is available (`GET /tasks/{id}/turns`, `GET /sessions/{id}/turns`, `GET /turns/{id}`, `GET /turns/{id}/messages`), and the turn endpoint returns `turn_id`; turn **cancel** is available (`POST /turns/{id}/cancel`; it is a request — poll the turn until it settles `cancelled` and expect the task to become `interrupted`, which is resumable — and cancelling an already settled turn is a no-op); Session detail (`GET /sessions/{id}`) and renaming (`PATCH /sessions/{id}`, title only) are available, and the Challenge flag ledger is readable at `GET /challenges/{id}/candidates`. Creating, grounding or rejecting a candidate and creating a submission stay with the runtime.

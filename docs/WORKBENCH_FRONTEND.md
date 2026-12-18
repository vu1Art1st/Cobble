# Workbench frontend integration

Branch: `codex/frontend-phase4`, cut from `main` after the Phase 4 backend merge
(`e0b42df`). Phase 4 is the closure phase: the declared blockers are gone, the
new write routes are wired, and the pages present leases and tool governance as
the backend actually reports them. The Phase 3 and Phase 2 records are below.

The fixed navigation remains Overview, Conversations, Tasks, Challenges,
Reports, Evidence, Tools, Models, MCP, Agents and Settings. Screens use
`src/lib/workbench-api.ts`; resource adapters live under `src/lib/workbench/`.

## Runtime boundary

- Default mode is remote HTTP at `/api/v1/workbench`. `VITE_WORKBENCH_API_BASE_URL` optionally supplies an origin.
- `VITE_WORKBENCH_DATA_MODE=mock` is the only way to enable the lazy-loaded test adapter.
- `VITE_WORKBENCH_ENVIRONMENT=test` explicitly selects the isolated test environment. Omitting it selects production.
- HTTP handling includes common error envelopes, request IDs, AbortSignal, 15-second request timeouts, Idempotency-Key values, If-Match revisions and opaque cursor traversal.
- The Idempotency-Key belongs to the operator action, not the attempt: `mutateJson` mints it once, reuses it with the original body when a transport failure is retried, and never retries a `4xx`/`5xx` (that is the backend's answer, and its code and `request_id` are surfaced).
- SSE accepts standard `retry`, `id`, `event` and `data` frames. Event IDs must use `<stream_epoch>:<seq>`; reconnects send `Last-Event-ID` and deduplicate replay. `data` and `subject` are carried through, which is how a `report.lease_*` event names its holder.
- The global event endpoint is an exact global scope. Pending Reports additionally subscribe to their owning Case scope so `report.started`, `report.completed|failed` and `report.lease_*` refresh the UI.
- Missing endpoints never write fallback business state. The hash carries the open Session (`#conversations/<session_id>`), so a reload restores the transcript instead of picking whichever Session is first.

## Phase 4 closers

The three Phase 3 declarations are discharged. `DECLARED_BLOCKED` in
`src/lib/workbench/capabilities.ts` is now empty by design, and the Settings page
no longer renders a blocked row.

| Old declaration | Disposition |
| --- | --- |
| Create a Session (`POST /api/v1/workbench/sessions`) | **Deleted as a decision, not implemented.** A Session is still bound only by the runtime on the first turn (contract §15.5). "New conversation" creates a Task through `POST /api/v1/cases/{case_id}/tasks` and says that the Session appears with the first turn. The dialog also names the Case and the goal, because those are the facts a Task actually needs. |
| Ground/reject a CandidateFlag | **Unblocked.** `POST /api/v1/challenges/{challenge_id}/candidates`, `POST .../candidates/{candidate_id}/ground` and `POST .../candidates/{candidate_id}/reject` are wired. |
| Submit a flag | **Unblocked.** `POST /api/v1/challenges/{challenge_id}/submissions` is wired for grounded candidates. |

New write surfaces wired in Phase 4:

| Surface | Route | What the UI shows |
| --- | --- | --- |
| Record a candidate | `POST /api/v1/challenges/{id}/candidates` | Core's candidate id and persisted status; `source_fact_id` is a required positive provenance id. |
| Ground a candidate | `POST /api/v1/challenges/{id}/candidates/{cid}/ground` | Core's verdict (`grounded_direct`, `verified_replay`, `grounded_literal`); Submit stays disabled until the verdict is grounded. |
| Reject a candidate | `POST /api/v1/challenges/{id}/candidates/{cid}/reject` | The reason is stored with the candidate; later submissions are refused by core. |
| Submit a flag | `POST /api/v1/challenges/{id}/submissions` | The platform's own `status` and `score`; `submission.provider_unavailable` when the environment has no platform. |
| MCP tool decision | `POST /api/v1/workbench/mcp-tools/{id}/decision` | The page reads the definition, sends its live etag verbatim as `If-Match`, and renders the new allowlist state. A rejection requires a reason. |
| MCP tool execution | `POST /api/v1/workbench/mcp-tool-calls` | Core's `ok/status/run_id/summary`, the result size, the truncation flag, the preview and the failure. Only approved, executable definitions are selectable. |
| Global audit | `GET /api/v1/audit/global` | Core's own chain verification and the recent `mcp_tool.*` events. |
| New conversation | `POST /api/v1/cases/{case_id}/tasks` | A Task is created; the composer sends the first turn to it; the Session appears with that turn. |

Report attempts intentionally have **no** lease read route. The Reports page
therefore shows the attempt count, the holder observed from `report.lease_*`
events, and states that the expiry is not projected; the only authoritative
expiry is the one quoted in a conflicting run's `report.in_progress` hint, which
the page renders as an "already in progress" state rather than an error.

## Resource status

| Resource | Integration status | Boundary |
| --- | --- | --- |
| Dashboard | Connected | Uses Phase 2 project, challenge, solved, case, task, evidence, tool, approval and usage counters. |
| Project | Connected, selectable | The sidebar lists the core Projects and scopes challenges, tasks and sessions to the selected one, showing its environment and revision. |
| Challenge | Connected | Full Phase 2 DTO plus `external_id`; the ledger is now writable. |
| Case | Connected | Project and Challenge IDs are projected; a conversation is opened by creating a Task in a Case. |
| Session | Connected, read and write | Detail carries the title, turn count and real usage; the title is editable through `PATCH /sessions/{id}`. A Session cannot be created empty: the runtime binds it with the first turn. Continuing a conversation passes the open `session_id` to the turn route, so a second message does not open a second Session. |
| Task | Connected, controllable | Pause, resume, cancel and retry call the real controls and are gated by the `can_*` flags from the task detail record. |
| Report | Connected async lifecycle + lease honesty | Create and retry accept `202`, use durable Idempotency-Key requests, display `queued|running|completed|failed`, generation mode, attempt count, the observed lease holder and the limits of the lease projection (`report.in_progress` is a state, not a failure). |
| Evidence/Artifact | Connected through compatibility `/api/v1` routes | List and original content reads are real. |
| ModelProfile | Connected live probe | Validation executes a real models request and one-token inference. Stable error codes are rendered instead of local-only validation claims. |
| McpServer | Connected live discovery | Discovery executes JSON-RPC initialize and tools/list; returned tools are pending, non-executable, and now have a review and execution path on the Tools page. |
| AgentProfile | Connected | Revisioned writes use If-Match and durable idempotency. |
| Turn | Connected | Turns and their persisted messages are read per task and per session, so a refresh restores the transcript. A message is submitted as a turn on the session's task; a running turn offers Stop, and the UI reports a cancel as *requested* until the runtime settles it. Usage is shown per turn, or "usage not projected" when the backend has none. |
| ToolRun/Approval | Connected | Decisions carry the `arguments_sha256` the approval was listed with. Tool runs are a projection, not a replayed log; the Tools page can focus one run by id. |
| ToolDefinition | Connected | The governed tool catalog is read from the `/api/v1/tool-definitions` envelope (`catalog_version`, `catalog_sha256`, `tool_definitions`), not as a page. |
| Settings | Connected, scoped | `retentionDays` is read and written against the real resource with `expected_revision`, so a stale form gets a `409`. Every other field is shown with the interface that owns it - no fake save. |
| Capability probe | Connected | Each capability is probed with a real request; the served ones are derived from the reads the load already performed, and a refusal quotes the backend's code and `request_id`. |

## Verification

Phase 4 is verified against a **real control-plane serving the built bundle**, so
the page and the API share an origin exactly as they do in production.

```bash
cd frontend
./node_modules/.bin/tsc -p tsconfig.json --noEmit
./node_modules/.bin/vitest run
./node_modules/.bin/vite build
grep -oE "mock|fixture|demo" dist/assets/*.js   # must print nothing
# from the repository root, with the harness runtime enabled:
COBBLE_HARNESS_ENABLED=1 COBBLE_MOCK_API_KEY=mock-key \
COBBLE_PLATFORM_URL=http://127.0.0.1:18080 COBBLE_UID=cobble \
COBBLE_PASSWORD=0123456789abcdef0123456789abcdef \
  ./start.sh workbench --no-build --port 18766
C4_API=http://127.0.0.1:18766 node frontend/playwright-phase4-integration.mjs
```

`pnpm` itself cannot run in every sandbox because its store index lives outside
the workspace, so the direct binaries are the portable form of the same commands.
The script starts the mock platform (`scripts/mock_e2e.py`) and the mock provider
(`harness/scripts/mock-provider.mjs`) when they are not already running.

Phase 4 suites: 41 Vitest tests in 7 files. `tsc` clean, production build
~339 kB (gzip ~101 kB), and the bundle scan finds no `mock`/`fixture`/`demo`.

Phase 4 verified outcomes (`var/evidence/frontend/playwright-phase4/`):

- All eleven routes at desktop 1440x1000, laptop 1024x768 and mobile 390x844,
  with no horizontal overflow, no page error and no failing `/api/` response.
- Flag write end to end: a candidate was recorded (status `persisted`), grounded
  by core (`grounded_literal`), and submitted to the mock platform, which
  answered `accepted` with score `100`; the ledger read back showed one candidate
  and one submission.
- MCP: a discovered tool was rejected with a reason and a second one approved via
  its live etag; the approved tool was executed for real and returned
  `echo:phase4 e2e`, with result size and truncation reported. Core's global
  audit chain verified and showed `mcp_tool.approved`.
- New conversation: the dialog created a Task; the composer was bound to it and
  said the Session was pending; the first turn produced an assistant message
  ("Phase 4 turn answer."), usage (`23 tokens`), and a Session; a reload restored
  the same Session and transcript.
- The Reports lease panel rendered attempts and the honest expiry statement for a
  queued report created through the real route.

### Model runtime boundary

A real turn requires all of:

1. `COBBLE_HARNESS_ENABLED=1` (`harness.enabled`).
2. The `cobble-sdk` profile installed under `$DSH_HOME/profiles` (copy
   `harness/profiles/cobble-sdk` there and run `pnpm install`; updates are network
   work and are not vendored).
3. A reachable provider: the default `cobble-mock` route points at `COBBLE_MOCK_BASE_URL`
   (default `http://127.0.0.1:18082`) and resolves its credential through
   `COBBLE_MOCK_API_KEY`. Without the key the turn fails with
   `model.provider_turn_failed` naming the missing credential; that is a
   configuration failure, not a frontend guess.
4. For submissions, `COBBLE_PLATFORM_URL`/`COBBLE_UID`/`COBBLE_PASSWORD` point core
   at a platform (the mock accepts `cobble` and a 32-character password).

With the runtime off the backend answers `503 model.runtime_disabled` and still
persists the attempt as a failed turn bound to its Session; the UI renders that
persisted turn and the backend's code. It never implies the message was lost.

### Defects the Phase 4 run found and fixed

- The four `except A, B:` clauses in the Phase 4 backend code were Python 2
  syntax and made `cobble` unimportable; fixed as `except (A, B):` (351 pytest
  tests then passed).
- Three resource clients built their lifecycle URL with a Python conditional
  inside a JavaScript template string (`${... if ... else ...}`), so every
  lifecycle read was a 404. They now use the literal resource path.
- The tool catalog client called `allPages` on an envelope with no `items`;
  discovery showed nothing. It now reads `catalog.tool_definitions`.
- A second message created a second Session for the same Task because the turn
  route was called without `session_id`. The composer now passes the open
  Session id, and the transcript survives a reload.
- Opening a new conversation fell back to the first Session in the list, so the
  composer silently bound to an unrelated Task. A pending Task now suppresses
  that fallback, and the open Session lives in the hash.

## Phase 3 record

Branch: `codex/frontend-phase3`, cut from `main` after the Phase 3 backend merge
(`9c7ade8`). It moved the eleven routes from "viewable / partly configurable" to
the CTF analysis loop the backend then served.

Phase 3 verified outcomes (`var/evidence/frontend/playwright-phase3/`):

- All eleven routes at the three viewports with no horizontal overflow and no
  page error.
- Task control gated by the backend's own `can_*` flags, with cancel -> retry ->
  pause -> resume each reaching the backend's state.
- Settings read and written with `expected_revision`; the six fields the backend
  refuses were rendered as statements rather than inputs.
- Bundle import through the file picker, base64 files, and the imported Challenge
  appearing in the list.
- The persisted turn rendered and survived a reload.
- No failing `/api/` response.

The Phase 3 end-to-end run found that a missing Session threw and unmounted the
whole application, and that capability detection issued synthetic requests with
fabricated ids (404s in the console). Both were fixed there.

## Phase 2 record

Run from the repository checkout, not Windows:

```bash
cd frontend
pnpm run typecheck
pnpm test
pnpm run build
pnpm exec node playwright-phase2-integration.mjs
```

Verified outcomes:

- TypeScript strict check passed; 5 Vitest files / 19 tests passed; build passed.
- Durable idempotency replay returned `Idempotency-Replayed: true`; body mismatch
  returned `409 idempotency.key_conflict`.
- Reports returned `202`, advanced through the real DSH model-only runner,
  persisted immutable versions, and survived reload.
- Case-scoped SSE updated a pending Report without polling.
- Model probe failure rendered `model.validation_*`; MCP discovery rendered the
  real `echo` tool as pending.
- The three viewports passed all ten routes with no horizontal overflow.

Artifacts: `var/evidence/frontend/playwright-phase2/` (gitignored runtime output).

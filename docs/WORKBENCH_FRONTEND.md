# Workbench frontend integration

Branch: `codex/frontend-phase3`, cut from `main` after the Phase 3 backend merge
(`9c7ade8`). It moves the eleven routes from "viewable / partly configurable" to
the CTF analysis loop the backend now serves, and states plainly which surfaces
the backend still does not serve. The Phase 2 record is below the Phase 3 table.

The fixed navigation remains Overview, Conversations, Tasks, Challenges,
Reports, Evidence, Tools, Models, MCP, Agents and Settings. Screens use
`src/lib/workbench-api.ts`; resource adapters live under `src/lib/workbench/`.

## Runtime boundary

- Default mode is remote HTTP at `/api/v1/workbench`. `VITE_WORKBENCH_API_BASE_URL` optionally supplies an origin.
- `VITE_WORKBENCH_DATA_MODE=mock` is the only way to enable the lazy-loaded test adapter.
- `VITE_WORKBENCH_ENVIRONMENT=test` explicitly selects the isolated test environment. Omitting it selects production.
- HTTP handling includes common error envelopes, request IDs, AbortSignal, 15-second request timeouts, Idempotency-Key values, If-Match revisions and opaque cursor traversal.
- The Idempotency-Key belongs to the operator action, not the attempt: `mutateJson` mints it once, reuses it with the original body when a transport failure is retried, and never retries a `4xx`/`5xx` (that is the backend's answer, and its code and `request_id` are surfaced).
- SSE accepts standard `retry`, `id`, `event` and `data` frames. Event IDs must use `<stream_epoch>:<seq>`; reconnects send `Last-Event-ID` and deduplicate replay.
- The global event endpoint is an exact global scope. Pending Reports additionally subscribe to their owning Case scope so `report.started` and `report.completed|failed` refresh the UI.
- Missing endpoints never write fallback business state.

## Resource status

| Resource | Integration status | Boundary |
| --- | --- | --- |
| Dashboard | Connected | Uses Phase 2 project, challenge, solved, case, task, evidence, tool, approval and usage counters. |
| Project | Connected, selectable | The sidebar lists the core Projects and scopes challenges, tasks and sessions to the selected one, showing its environment and revision. |
| Challenge | Connected | Full Phase 2 DTO: project, category, score, status, flag format, submission policy, attachments, linked cases and revision. |
| Case | Connected read list | Project and Challenge IDs are projected through the Phase 2 DTO. |
| Session | Connected, read and write | Detail carries the title, turn count and real usage; the title is editable through `PATCH /sessions/{id}`. Creating a Session is **blocked** (see below). |
| Task | Connected, controllable | Pause, resume, cancel and retry call the real controls and are gated by the `can_*` flags from the task detail record. Model, tokens, turn count, last turn status and elapsed time replace the former placeholders. |
| Report | Connected async lifecycle | Create and retry accept `202`, use durable Idempotency-Key requests, display `queued|running|completed|failed`, generation mode and attempt count, and persist versions/Artifacts. |
| Evidence/Artifact | Connected through compatibility `/api/v1` routes | List and original content reads are real. |
| ModelProfile | Connected live probe | Validation executes a real models request and one-token inference. Stable error codes are rendered instead of local-only validation claims. |
| McpServer | Connected live discovery | Discovery executes JSON-RPC initialize and tools/list; returned tools are displayed as pending and non-executable. |
| AgentProfile | Connected | Revisioned writes use If-Match and durable idempotency. |
| Turn | Connected | Turns and their persisted messages are read per task and per session, so a refresh restores the transcript. A message is submitted as a turn on the session's task; a running turn offers Stop, and the UI reports a cancel as *requested* until the runtime settles it. |
| ToolRun/Approval | Connected | Decisions carry the `arguments_sha256` the approval was listed with, so a decision can never be applied to an id whose arguments changed. |
| ToolDefinition | Connected | The governed tool catalog is read from `/api/v1/tool-definitions` (risk, approval requirement, allowlist). |
| Settings | Connected, scoped | `retentionDays` is read and written against the real resource with `expected_revision`, so a stale form gets a `409`. Every other field is shown with the interface that owns it, because the backend refuses a write to it instead of accepting a value it does not enforce - no fake save. |
| Capability probe | Connected | Each capability is probed with a real request; a blocked one quotes the backend's error code and `request_id`. |

## Unsupported backend surfaces (Phase 3)

These are blocked by the backend, not by this branch. Each is declared in
`src/lib/workbench/capabilities.ts` with its endpoint and the reason, and the UI
shows that text instead of a transient-looking error. The declaration must be
deleted the moment the backend serves the route.

| Surface | Endpoint that would serve it | Why it is blocked |
| --- | --- | --- |
| Create a Session | `POST /api/v1/workbench/sessions` | The runtime binds a Session only when it has a Context Plan and a Turn, so an operator-created empty Session would be a fact with no execution behind it. |
| Confirm, ground or reject a CandidateFlag | `POST /api/v1/challenges/{challenge_id}/candidates` | Grounding requires core's replay provider and the orchestrator verification path; a BFF write would fake a verdict. |
| Submit a flag | `POST /api/v1/challenges/{challenge_id}/submissions` | Verification stays with the runtime until a core-side verb reports the real outcome. |

Challenge bundle import through the native file picker is **not** blocked: the
backend route exists (`POST /workbench/challenges/import-bundle`). It is tracked
as remaining UI work in this phase rather than as a backend gap.

Two things that look like gaps but are not: task "progress" has no backend
percentage, so the page shows the real turn count and last turn status instead of
inventing one; and candidate/submission outcomes have no projection, so the flag
ledger is read-only and says so.`

## Verification

Phase 3 is verified against a **real control-plane serving the built bundle**, so
the page and the API share an origin exactly as they do in production.

```bash
cd frontend
./node_modules/.bin/tsc -p tsconfig.json --noEmit
./node_modules/.bin/vitest run
./node_modules/.bin/vite build
# from the repository root: ./start.sh workbench --no-build   (or a control-plane
# on any free port), then:
node playwright-phase3-integration.mjs           # C3_API / C3_WEB override the target
```

`pnpm` itself cannot run in every sandbox because its store index lives outside
the workspace, so the direct binaries are the portable form of the same commands.
When a workbench is already listening on the default port, pass `C3_API` and
`C3_WEB` to point the script at a different one.

Phase 3 verified outcomes (`var/evidence/frontend/playwright-phase3/`):

- All eleven routes at desktop 1440x1000, laptop 1024x768 and mobile 390x844,
  with no horizontal overflow and no page error.
- Task control gated by the backend's own `can_*` flags: `Pause` is disabled on a
  task the backend does not report as pausable, `Cancel` and `Retry` are offered
  where it does, and cancel -> retry -> pause -> resume each reach the state the
  backend reports.
- Settings read and written with `expected_revision`; the six fields the backend
  refuses are rendered as statements rather than inputs, and the three declared
  blocked capabilities are listed with their endpoints.
- The flag ledger of the seeded Challenge is read from core.
- A bundle is imported through the file picker, its files read in the browser and
  posted as base64, and the imported Challenge appears in the list.
- The persisted turn renders in the transcript and survives a reload.
- No failing `/api/` response was observed during the run.

### Model runtime boundary

Running a turn in this environment returns
`503 model.runtime_disabled` with `retryable: false`: the DSH model runtime is
disabled, so the model call cannot happen. The backend still persists the attempt
- the turn exists with `status: failed` and the session it was bound to - and the
UI renders that persisted turn, its status and its failure. The gap is therefore
environment configuration (enable the harness runtime and point a ModelProfile at
a reachable provider), not frontend work, and the page reports the backend's own
code instead of implying the message was lost.

### Defects the end-to-end run found

- Without a Session, the Conversations page threw and unmounted the whole
  application; every later route rendered blank. The guard compared a missing
  field to null instead of guarding the value.
- Capability detection issued synthetic requests with fabricated ids. That put
  404s in the console and could not distinguish "no such resource" from "no such
  route". Capabilities are now derived from the reads the load already performed.

### Phase 2 record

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

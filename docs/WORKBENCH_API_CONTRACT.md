# Cobble Workbench API Contract

> Status: authoritative for the workbench backend
> Date: 2026-12-01 (Phase 4 delta appended in §15; Phase 1/2/3 sections unchanged
> except where §4.4 corrected a route that never existed)
> Scope: Cobble core domain services and the migration-period Workbench BFF
> Related: `ARCHITECTURE_REALIGNMENT.md`, ADR-0029, `PLATFORM_CONTRACT.md`
>
> **Tier 1 收口补强（2026-12-20，ADR-0039）**：以下历史章节中关于旧 BFF 写接口/旧会话诊断 API 的记录已过时——`ModelProfile` 写 API 现为 410 `legacy.api_removed`；`/api/v1/sessions/{id}`（GET/PATCH）、`/api/v1/tasks/{id}/turns`、`/api/v1/turns/*`、`/api/v1/harness/*`、`/api/v1/models/*` 别名、checkpoint/wrap-up 等旧 DSH/session/turn HTTP 已移除（404/410）；旧任务/报告/证据/Contest Auto 所需内部读取、旧 ModelProfile/AgentProfile/MCP GET 只读与 `/orchestrate`/reports runner 保留。当前 API 口径以 `docs/prtseek-replication/status/phase-5-final-review.md` §8、ADR-0039 与 `deploy/README.md` 为准；历史章节保留作迁移记录。

## 1. Purpose and authority

The Workbench API is the single application boundary used by the React workbench,
the CLI, and REST/SSE clients. All three call the same Cobble domain services.

The Go Cobble core remains the owner of execution and business facts. The Python
`control-plane` may serve this API as a migration-period BFF, but it must only
call Cobble domain services or read replayable projections. It must not create a
second Task, Turn, ToolRun, Artifact, Evidence, CandidateFlag, Submission,
Usage, or Report authority.

This contract describes stable API semantics. It does not require every resource
to move to the Go HTTP server in one release. Moving a route between the BFF and
the Go server must not change its path, ID, state, error, permission, or event
semantics.

## 2. Common HTTP rules

### 2.1 Base path and media types

- Base path: `/api/v1/workbench`.
- JSON requests and responses: `application/json; charset=utf-8`.
- Artifact download: the stored MIME type; Markdown reports are `text/markdown`.
- SSE: `text/event-stream; charset=utf-8`.
- Times are UTC RFC 3339 strings. Duration and token fields are non-negative
  integers. Money is not part of this contract.

### 2.2 Success envelope

Collections use an explicit item key and cursor fields:

```json
{
  "items": [],
  "next_cursor": null,
  "has_more": false
}
```

Single resources return the resource object directly. Mutations that create a
resource return `201`; replay of an idempotent mutation returns the original
status and representation. Async work returns `202` with a resource ID and
`Location`.

### 2.3 Error envelope

Errors use the existing stable envelope:

```json
{
  "ok": false,
  "error": {
    "code": "model.runtime_turn_failed",
    "category": "model",
    "message": "Model turn failed",
    "hint": "Inspect the provider and runtime diagnostics",
    "retryable": false,
    "failoverable": false,
    "request_id": "req_..."
  }
}
```

Stable categories are `invalid_request`, `not_found`, `conflict`,
`configuration`, `storage`, `model`, `tool`, `budget`, `approval`, `audit`, and
`internal`. `request_id` is also returned in `X-Request-ID`.

Required status mapping:

| HTTP | Meaning |
| --- | --- |
| 400 | Semantically invalid or unsafe request |
| 401 | Missing authentication |
| 403 | Authenticated principal lacks capability |
| 404 | Resource does not exist in the caller's scope |
| 409 | State conflict or idempotency key reused with a different request |
| 413 | Upload or output limit exceeded |
| 422 | Request schema validation failed |
| 429 | Rate limit or concurrency limit exceeded |
| 502 | Provider, runtime, MCP, or tool execution failed after dispatch |
| 503 | A required dependency is unavailable or a configuration is not active |

Provider/runtime failures must never be represented by a successful HTTP
response containing `completed`, `done`, or an empty output.

### 2.4 Pagination, filtering, and ordering

- Query: `limit` (default 50, maximum 200), `cursor`, `order=asc|desc`.
- `cursor` is opaque and includes the sort key and stable ID tie-breaker.
- Responses return `next_cursor` and `has_more`; clients must not construct a
  cursor.
- Lists are scoped by at least one of `project_id`, `case_id`, or
  `challenge_id`. Cross-scope enumeration is forbidden.
- Text search uses `q`; state and source filters use repeatable explicit query
  parameters such as `status=running&status=failed`.
- Default ordering is newest first with ID as the final tie-breaker.

### 2.5 Idempotency and optimistic concurrency

- Every state-changing request except approval decisions requires
  `Idempotency-Key`. The key is scoped to principal, method, and route.
- The request body hash is stored with the key. Reuse with an identical body
  replays the original response; reuse with a different body returns
  `409 idempotency.key_conflict`.
- Keys are retained for at least 24 hours and through restart.
- Mutable configuration resources include `revision`. Updates require
  `If-Match: "<revision>"`; a mismatch returns `409 resource.revision_conflict`.
- Approval decisions additionally require the approval's `arguments_sha256` in
  the request body so approval cannot be moved to changed arguments.

### 2.6 Test and production isolation


Every persisted domain row has `environment` with `production` or `test`.
Workbench API scope carries `environment`; production routes reject `test` by
default. Smoke and fixture creation must set `test` explicitly and must not use
the production storage database. Dashboard and normal lists exclude `test`
unless `environment=test` is explicitly requested by an authorized test
principal.

## 3. Stable identifiers and relationships

IDs are opaque strings, immutable after creation, and stable across projection
rebuilds. Recommended prefixes are shown below. Existing UUID-based IDs remain
compatible and must not be re-keyed during migration.

| Entity | Prefix | Primary owner and required relationships |
| --- | --- | --- |
| Project | `prj_` | Root organizational scope |
| Challenge | `chal_` | `project_id` |
| Case | `case_` | `project_id`, `challenge_id` |
| Session | `sess_` | `project_id`, `challenge_id`, `case_id`; optional primary task |
| Task | `task_` | `case_id`; optional `session_id`, `challenge_id` |
| Turn | `turn_` | `session_id`; optional `task_id` |
| ToolRun | `tool_` | `case_id`; optional `task_id`, `turn_id` |
| Artifact | `art_` | `case_id` or `project_id`; immutable content address |
| Evidence | `evd_` | `case_id`, `artifact_id`; optional ToolRun/Turn/Task |
| CandidateFlag | `flag_` | `case_id`, `challenge_id`, `task_id`, Evidence IDs |
| Submission | `sub_` | `case_id`, `challenge_id`, `candidate_flag_id` |
| Report | `rpt_` | `case_id`, `challenge_id`, Artifact ID; optional task/session |
| ModelProfile | `mdp_` | global or `project_id` |
| McpServer | `mcp_` | global or `project_id` |
| AgentProfile | `agt_` | global or `project_id`, `model_profile_id` |

Relationship rules:

```text
Project 1--N Challenge 1--N Case 1--N Session 1--N Turn
                                  |             |
                                  +--N Task -----+--N ToolRun
                                  |                  |
                                  +--N Artifact -----+--N Evidence
                                  +--N CandidateFlag --1 Submission
                                  +--N Report -------1 Artifact
AgentProfile 1--N Session
ModelProfile 1--N AgentProfile
McpServer 1--N ToolDefinition
```

- `Case` is an analysis boundary, not a challenge. `Challenge` is the problem.
- `Task` is a recoverable execution unit. It is never a conversation.
- `Turn` is one user/model interaction and belongs to a Session. A Turn may
  trigger zero or more ToolRuns.
- A ToolRun has exactly one persisted intent and at most one approval record.
- Artifacts are immutable and content-addressed. Report revisions reference new
  Artifacts rather than mutating an existing report Artifact.
- Evidence references an Artifact/chunk and may cite the producing ToolRun and
  Turn. Deletion of source evidence is prohibited; supersession is additive.
- `Submission` stores the authoritative platform/manual result. An accepted
  CandidateFlag is never re-submitted after restart.
- A Report failure is recorded on the Report resource; it never replaces the
  last successful Report Artifact with empty content.

## 4. Resource contracts and routes

All generated resources include `id`, `schema_version`, `environment`,
`created_at`, `updated_at`, and `revision` unless explicitly stated otherwise.
List routes accept the common pagination and filtering rules.

### 4.1 Project

Fields: `name`, `description`, `status` (`active|archived`), `default_model_id`,
`default_agent_id`, `default_case_id`.

- `GET /projects`
- `POST /projects`
- `GET /projects/{project_id}`
- `PATCH /projects/{project_id}`
- `POST /projects/{project_id}/archive`

### 4.2 Challenge

Fields: `project_id`, `source` (`platform|local|import`), `external_id`,
`title`, `category`, `description`, `score`, `status`
(`unseen|active|solved|failed|archived`), `flag_format`, `attachment_ids`, and
`submission_policy`.

- `GET /challenges`
- `POST /challenges`
- `GET /challenges/{challenge_id}`
- `PATCH /challenges/{challenge_id}`
- `POST /challenges/import-bundle` (`202`, idempotent)
- `GET /challenges/{challenge_id}/attachments`

Platform responses are normalized by Cobble. The workbench never consumes raw
platform challenge fields.

### 4.3 Case

Fields: `project_id`, `challenge_id`, `name`, `scope`, `status`
(`active|archived`), `session_count`, `task_count`, `last_activity_at`.

- `GET /cases`
- `POST /cases`
- `GET /cases/{case_id}`
- `PATCH /cases/{case_id}`
- `POST /cases/{case_id}/archive`
- `POST /cases/{case_id}/replay` (`202`, rebuilds projections only)

### 4.4 Session and Conversation

Fields: `case_id`, `task_id`, `title`, `status`
(`running|completed|failed|interrupted`, plus `active|waiting_approval|cancelled`
for rows written before the Phase 3 turn model), `agent_profile_id`,
`model_profile_id`, `turn_count`, `last_turn_id`, `error`, `usage_summary`.

Served routes (Phase 4):

- `GET /api/v1/workbench/sessions` — list
- `GET /api/v1/sessions/{session_id}`
- `PATCH /api/v1/sessions/{session_id}` — `title` only
- `GET /api/v1/sessions/{session_id}/turns`
- `GET /api/v1/workbench/sessions/{session_id}/events` (SSE)
- `GET /api/v1/turns/{turn_id}`
- `GET /api/v1/turns/{turn_id}/messages`
- `POST /api/v1/turns/{turn_id}/cancel`
- `POST /api/v1/tasks/{task_id}/turns` — run a turn (see 4.6)

**Session creation is permanently absent.** There is no
`POST /api/v1/workbench/sessions` and none will be added; see §15.5 for the
decision, the structural reasons and the regression test that pins it. In the
product, "new conversation" means **new Task** (`POST /api/v1/cases/{case_id}/tasks`
or the workbench equivalent), and the Session appears with the first turn when the
runtime binds it. The only operator-editable Session field is `title`
(1..200 characters, migration `0024`).

Session completion requires a terminal successful Turn. A failed Turn makes the
affected Session and Task terminal state failed unless a later explicit retry or
recovery transitions them forward.

### 4.5 Task

Fields: `case_id`, `session_id`, `challenge_id`, `goal`, `status`
(`created|planning|dispatching|executing|checkpointing|reporting|waiting_approval|done|paused|failed|cancelled|interrupted`),
`progress`, `current_turn_id`, `budget`, `usage_summary`, `last_error`,
`can_retry`, `can_cancel`.

- `GET /tasks` (cursor-paginated table)
- `POST /tasks`
- `GET /tasks/{task_id}`
- `PATCH /tasks/{task_id}`
- `POST /tasks/{task_id}/retry`
- `POST /tasks/{task_id}/cancel`
- `GET /tasks/{task_id}/events` (SSE)
- `GET /tasks/{task_id}/timeline`

`done` is allowed only after the required report/commit policy succeeds. Model,
runtime, provider, tool, approval-timeout, and cancellation failures are
terminal failures for that attempt and must carry `last_error`.

### 4.6 Turn

Fields: `session_id`, `task_id`, `role`, `input_summary`, `status`
(`queued|running|waiting_approval|completed|failed|cancelled|interrupted`),
`finish_reason`, `usage`, `llm_call_id`, `tool_run_ids`, `error`.

Turn usage aggregates every provider attempt and model step in the Turn,
including failed attempts that consumed tokens. A later zero-usage error
attempt must not overwrite earlier nonzero usage.

### 4.7 ToolRun, Approval, and ToolDefinition

ToolRun fields: `tool`, `action`, `risk` (`r0|r1|r2|r3`), `status`
(`awaiting_approval|running|completed|failed|cancelled|interrupted`),
`requester`, `arguments_sha256`, `request_summary`, `result_summary`,
`artifact_ids`, `evidence_ids`, `error`, timings.

- `GET /tool-runs`
- `GET /tool-runs/{tool_run_id}`
- `POST /tool-runs` (Cobble ToolBroker only; idempotent intent)
- `POST /tool-runs/{tool_run_id}/cancel`
- `GET /approvals`
- `POST /approvals/{approval_id}/approve`
- `POST /approvals/{approval_id}/reject`
- `GET /tool-definitions`

Execution order is intent -> policy/allowlist -> ToolRun -> optional Approval ->
lease/limits -> handler/MCP -> Artifact -> Evidence -> Audit -> terminal event.
Raw arguments and outputs are available only through bounded, scoped previews.

### 4.8 Artifact and Evidence

Artifact fields: `sha256`, `mime_type`, `size_bytes`, `source_kind`, `created_by`,
`retention`, `preview_available`.
Evidence fields: `artifact_id`, `chunk_id`, `locator`, `confidence`
(`observed|inferred|assumed`), `note`, `tool_run_id`, `turn_id`, `task_id`.

- `GET /artifacts/{artifact_id}`
- `GET /artifacts/{artifact_id}/content`
- `GET /evidence`
- `GET /evidence/search`
- `GET /evidence/{evidence_id}`

### 4.9 CandidateFlag and Submission

CandidateFlag fields: `challenge_id`, `task_id`, `value` (masked by default),
`grounding_status` (`ungrounded|grounded|rejected`), `evidence_ids`,
`verification`, `created_by`.
Submission fields: `candidate_flag_id`, `transport` (`platform|manual`),
`status` (`pending|accepted|rejected|already_solved|not_found|error`),
`authoritative_result`, `score`, `submitted_at`.

- `GET /candidate-flags`
- `POST /candidate-flags`
- `POST /candidate-flags/{flag_id}/ground`
- `POST /candidate-flags/{flag_id}/submit`
- `GET /submissions`
- `GET /submissions/{submission_id}`

Submission requires a grounded CandidateFlag and explicit human confirmation.

### 4.10 Report

Report fields: `challenge_id`, `task_id`, `session_id`, `agent_profile_id`,
`status` (`queued|running|completed|failed`), `version`, `title`,
`artifact_id`, `input_evidence_ids`, `failure`, `generated_at`.

- `GET /reports`
- `POST /reports` (`202`)
- `GET /reports/{report_id}`
- `GET /reports/{report_id}/revisions`
- `POST /reports/{report_id}/retry`
- `GET /reports/{report_id}/content`

The Report service invokes a dedicated read-only Reporter AgentProfile. Its
input allowlist is Challenge summary, Task summary, Evidence IDs, ToolRun
summaries, and CandidateFlags. It has no shell, filesystem, network, or MCP
execution permission. Only a non-empty, validated Markdown Artifact can become
`completed`.

### 4.11 ModelProfile

Fields: `name`, `provider`, `base_url`, `model`, `context_window`,
`max_output_tokens`, `reasoning_effort`, `request_timeout_seconds`,
`idle_timeout_seconds`, `max_retries`, `rate_limit`, `proxy`, `enabled`,
`credential_configured`, `credential_hint`, `revision`, `scope`.

- `GET /model-profiles`
- `POST /model-profiles`
- `GET /model-profiles/{profile_id}`
- `PATCH /model-profiles/{profile_id}`
- `DELETE /model-profiles/{profile_id}` (reject if referenced)
- `POST /model-profiles/{profile_id}/test`
- `GET /model-profiles/{profile_id}/models`
- `GET /model-profiles/{profile_id}/versions`
- `POST /model-profiles/{profile_id}/rollback`

API keys are write-only. Responses expose only `credential_configured` and a
bounded `credential_hint`; no route or audit payload contains the secret.

### 4.12 McpServer

Fields: `name`, `transport` (`stdio|http|sse`), `endpoint_summary`,
`environment_key_names`, `header_names`, `enabled`, `timeout_seconds`,
`max_concurrency`, `failure_threshold`, `cooldown_seconds`, `health`, `revision`.

- `GET /mcp-servers`
- `POST /mcp-servers`
- `GET /mcp-servers/{server_id}`
- `PATCH /mcp-servers/{server_id}`
- `DELETE /mcp-servers/{server_id}` (reject if referenced)
- `POST /mcp-servers/{server_id}/test`
- `POST /mcp-servers/{server_id}/discover`
- `POST /mcp-servers/{server_id}/enable`
- `POST /mcp-servers/{server_id}/disable`
- `GET /mcp-servers/{server_id}/health`
- `GET /mcp-servers/{server_id}/versions`

Discovered MCP tools enter ToolDefinition and are executed only through
ToolBroker. UI-supplied headers and environment values are write-only.

### 4.13 AgentProfile

Fields: `name`, `role`, `system_prompt`, `model_profile_id`, `tool_allowlist`,
`budget`, `timeout_seconds`, `max_concurrency`, `max_children`,
`permission_mode` (`read_only|executable`), `output_schema`, `enabled`,
`revision`, `scope`.

- `GET /agent-profiles`
- `POST /agent-profiles`
- `GET /agent-profiles/{profile_id}`
- `PATCH /agent-profiles/{profile_id}`
- `DELETE /agent-profiles/{profile_id}` (reject if referenced)
- `POST /agent-profiles/{profile_id}/validate`
- `GET /agent-profiles/{profile_id}/versions`
- `POST /agent-profiles/{profile_id}/rollback`

Every configuration mutation records actor, revision, before/after hashes,
validation result, effective scope, and activation status in Audit.

### 4.14 Dashboard and Usage

- `GET /dashboard?project_id=...&case_id=...`
- `GET /usage/summary`
- `GET /usage/calls`
- `GET /usage/calls/{call_id}`
- `GET /usage/calls/{call_id}/attempts`

Dashboard fields are projected from Cobble facts: active tasks, solved
challenges, token/cache totals, tool success rate, pending approvals, recent
activity, failed runs, and report status. Fixture/smoke rows are never included
unless the caller explicitly requests the test environment.

## 5. SSE contract

### 5.1 Endpoints

- `/api/v1/workbench/events?scope=project|case|session|task`
- `/api/v1/workbench/sessions/{session_id}/events`
- `/api/v1/workbench/tasks/{task_id}/events`

`Last-Event-ID` is required for reliable reconnect and has the form
`<stream_epoch>:<seq>`. Replay is bounded and ordered. Keepalive comments are
sent at the configured interval. The browser must tolerate reconnect and
duplicate delivery; clients deduplicate by `event_id`.

### 5.2 Event envelope

```json
{
  "event_id": "evt_...",
  "stream_epoch": "epoch_...",
  "seq": 42,
  "type": "task.failed",
  "occurred_at": "2026-10-31T00:00:00Z",
  "scope": {"project_id": "prj_...", "case_id": "case_..."},
  "subject": {"type": "task", "id": "task_..."},
  "correlation_id": "req_...",
  "data": {}
}
```

Required event families:

- `project.updated`, `challenge.updated`, `case.updated`
- `session.created|updated|completed|failed`
- `turn.queued|started|usage|completed|failed|cancelled`
- `task.created|updated|waiting_approval|completed|failed|cancelled`
- `tool.intent.accepted|denied`, `tool.run.started|completed|failed`
- `approval.requested|approved|rejected|expired`
- `artifact.created`, `evidence.created`
- `candidate_flag.created|grounded|rejected`
- `submission.updated`
- `report.started|completed|failed`
- `usage.updated`, `audit.appended`

Transient token deltas may use `turn.delta` and are not authoritative. Clients
must recover final text from persisted Turn messages after reconnect.

## 6. DSH tool intent boundary

DSH may perform provider adaptation, streaming inference, Agent turns, and
structured tool-intent generation only. It may not execute shell, filesystem,
network, MCP, or host tools in product mode.

The DSH runtime is launched with built-in execution tools disabled. A product
runtime configuration that enables `bash`, shell, filesystem write, network, or
ungoverned MCP is rejected before start.

A model tool request uses a normalized intent:

```json
{
  "schema_version": "1.0",
  "intent_id": "intent_...",
  "turn_id": "turn_...",
  "tool": "case|device|frida|reverse|network|evidence|mcp",
  "action": "bounded_action_name",
  "arguments": {},
  "arguments_sha256": "...",
  "requested_by": "model_agent"
}
```

Processing path:

1. DSH emits an intent; it does not execute the tool.
2. Cobble validates Session/Turn binding, AgentProfile allowlist, tool schema,
   project policy, and idempotency.
3. Cobble creates or returns the idempotent ToolRun.
4. R2/R3 intent enters Approval; the requesting model cannot approve itself.
5. ToolBroker acquires leases, applies timeout/output/resource limits, and runs
   the native or MCP handler.
6. ToolBroker persists Artifact and Evidence links, audits the decision and
   result, then emits the terminal event.
7. The model receives only a bounded result projection and Evidence IDs.

Disallowed or malformed intent is persisted as an audit/event with
`tool.intent.denied` and returns a structured policy error. A direct DSH tool
execution counter must remain zero in product-mode acceptance tests.

## 7. Permissions and scopes

The API is local-first but must use a principal object with stable capability
checks. A principal has `id`, `kind` (`human|agent|service`), roles, project
scopes, and environment scopes.

| Capability | Operator | Reviewer | Admin | Agent |
| --- | --- | --- | --- | --- |
| Read project/case/task/evidence | yes | yes | yes | scoped |
| Create Session/Task/Turn | yes | no | yes | scoped |
| Create ToolRun intent | yes | no | yes | allowlisted |
| Approve own ToolRun | yes | no | yes | never |
| Decide another ToolRun approval | no | yes | yes | never |
| Submit CandidateFlag | yes | no | yes | never |
| Manage ModelProfile/McpServer/AgentProfile | no | no | yes | never |
| Read masked credentials | no | no | hint only | never |
| Read production audit | no | yes | yes | scoped denial records |

Default local development may map unauthenticated loopback calls to an operator
principal, but the route-level capability checks remain active. Missing or
invalid credentials never fall back to admin.

## 8. Sensitive fields and data minimization

Write-only fields:

- ModelProfile API keys and proxy credentials.
- McpServer headers, environment values, stdio secret arguments.
- Provider/MCP tokens and cookies.

Rules:

- Never return a write-only value in JSON, errors, logs, audit payloads, SSE,
  trace spans, or test snapshots.
- Responses may return `configured=true`, key names, and a hint no longer than
  the last four characters. Hints never apply to short secrets.
- Redact URL userinfo, query tokens, `Authorization`, `Cookie`, `Set-Cookie`,
  API-key headers, and common secret query parameters before persistence.
- Tool arguments are stored only under the ToolRun retention scope; list APIs
  expose a summary and SHA-256, not raw secrets.
- Artifact content requires case-scoped authorization and bounded range reads.
- CandidateFlag values are masked in list responses by default. Reveal requires
  `evidence.read_sensitive` and is audited.
- Reporter input excludes raw secrets, full prompts, credentials, and unbounded
  tool output. It receives summaries and Evidence IDs.

## 9. Configuration lifecycle

ModelProfile, McpServer, and AgentProfile use immutable versions plus one active
pointer:

1. Draft mutation validates schema and secret references.
2. Validation checks connectivity/tool schema/prompt/tool permissions as
   applicable.
3. Activation records actor, scope, version, and effective time in Audit.
4. Running Sessions retain their pinned versions until an explicit new Turn
   picks up an active version.
5. Rollback creates a new active version pointing at an earlier validated
   snapshot; history is not mutated.

Users configure these resources through the API. YAML, patches, and environment
variables remain deployment defaults or emergency bootstrap inputs only, not the
normal product workflow.

## 10. Compatibility and migration

- Existing `/api/v1/cases`, `/api/v1/tasks`, `/api/v1/evidence`,
  `/api/v1/usage`, and tool routes remain compatibility adapters.
- Compatibility adapters delegate to the same domain services as Workbench
  routes and cannot create alternate facts.
- Existing UUID IDs remain valid. New IDs may use prefixes.
- New columns/tables use additive migrations with safe defaults.
- Projection tables carry source ID, source sequence, source hash, environment,
  and projection version, and can be rebuilt from Cobble events.
- Control-plane Task/Evidence/Usage/Report writes that are not projections are
  frozen and removed only after replay parity is verified.

## 11. Contract acceptance tests

The contract is not implemented unless automated tests cover:

- ID relationship and case/challenge scope validation.
- Cursor pagination stability and invalid cursor errors.
- Idempotent replay and conflicting-key rejection.
- Error propagation from provider/runtime to Call, Attempt, Turn, Session, Task.
- Aggregated usage across multiple steps and failed retry attempts.
- Cancellation and process-restart recovery without false completion.
- DSH shell/fs/network bypass rejection and ToolBroker intent accounting.
- ToolRun -> Approval -> Artifact -> Evidence -> Audit ordering.
- Credential write-only responses and audit/log redaction.
- Production/test list isolation.
- Session -> Task -> ToolBroker -> Evidence -> Report mock flow with zero direct
  DSH tool calls.

## 12. Phase 2 backend implementation delta

> Implementation date: 2026-10-31. This section records the exact behavior shipped by the backend-first phase-2 work. It does not change the authority model above.

### 12.1 Project and Challenge persistence

- `projects`, `challenges`, and `challenge_attachments` are additive control-plane tables in migrations `0016`.
- `cases.project_id` and `cases.challenge_id` are required for new Cases. Database triggers reject a Case when the Challenge project or environment does not match.
- Existing Cases are backfilled into one stable legacy Project per environment and one stable legacy Challenge per Case. IDs are deterministic, and source identity is recorded with `source_id`, `source_hash`, and `projection_version=legacy-case-v1`.
- `legacy_case_projection` remains a read-only compatibility view. `/api/v1/workbench/challenges` reads persisted `challenges`, never the view.
- New legacy Case creation still works through `/api/v1/cases`; it creates or reuses the stable legacy Project/Challenge pair.
- Production and test Projects, Challenges, Cases, profiles, Reports, and event streams remain environment-isolated.

Project DTO fields are `id`, `schema_version`, `name`, `description`, `status`, `environment`, default resource IDs, source metadata, `revision`, and timestamps.

Challenge DTO fields are `id`/`challenge_id`, `schema_version`, `project_id`, `environment`, source metadata, `title`, `category`, `description`, `score`, `status`, `flag_format`, `submission_policy`, `attachment_ids`, `case_ids`, `revision`, and timestamps.

`POST /api/v1/workbench/challenges/import-bundle` accepts bounded inline base64 files:

```json
{
  "project_id": "prj_...",
  "case_name": "Imported analysis",
  "source_id": "bundle-1",
  "title": "PCAP",
  "category": "forensics",
  "description": "Imported bundle",
  "files": [
    {
      "filename": "capture.pcap",
      "mime_type": "application/vnd.tcpdump.pcap",
      "content_base64": "..."
    }
  ]
}
```

The route returns `202` and creates an analysis Case plus `challenge_attachments` rows that reference immutable Artifacts. Filenames are plain basenames; traversal, duplicate names, and total-limit violations are rejected.

**Transitional authority note:** during this phase the BFF is the single writer for the new Project/Challenge tables while the equivalent stable Cobble-core domain interface is still pending. There is no dual write. Moving these resources behind Cobble core is an explicit remaining migration item and must preserve these IDs, DTOs, and event semantics.

### 12.2 Durable Idempotency-Key behavior

Migration `0017` adds `idempotency_records`. Every request under `/api/v1/workbench/**` using `POST`, `PUT`, `PATCH`, or `DELETE` requires `Idempotency-Key`.

- Scope is `principal + method + route`; the default local principal is `local_operator`, overridable by `X-Principal`.
- The canonical raw request body SHA-256 is persisted.
- Identical completed requests replay the original HTTP status, response body, `Location`/`Content-Type`/`ETag`, and add `Idempotency-Replayed: true`.
- A reused key with a different body returns `409 idempotency.key_conflict`.
- Records are retained for 25 hours, survive restart, and are purged only after expiry.
- Concurrent identical requests reserve one processing row; followers wait for the completed snapshot instead of running the mutation.
- Missing keys return `400 idempotency.key_required`.

The legacy `/api/v1/cases`, `/api/v1/tasks`, and other non-Workbench compatibility routes retain a temporary no-key grace period. This is a migration exception only; clients must not treat it as the target contract. These adapters still share the same Case/Task stores and cannot create alternate facts.

### 12.3 Real configuration validation

`POST /model-profiles/{id}/test`, `/models`, `POST /mcp-servers/{id}/test`, and `/discover` no longer infer health from local schema alone.

Model probes perform a bounded real models request and a one-token inference request. Supported real provider paths are OpenAI-compatible (`openai`, `openai-compatible`, `deepseek`) and Anthropic. Stable failure codes include:

- `model.validation_unauthorized`, `model.validation_forbidden`
- `model.validation_rate_limited`, `model.validation_upstream_failed`
- `model.validation_timeout`, `model.validation_tls_failed`, `model.validation_dns_failed`
- `model.validation_model_not_found`, `model.validation_response_invalid`
- `model.validation_provider_unsupported`

Responses are capped at 2 MiB and provider failures never return `valid=true`.

MCP probes execute real JSON-RPC `initialize`, `notifications/initialized`, and `tools/list` over HTTP, SSE, or stdio. Tool definitions are normalized and persisted in `mcp_tool_definitions` with `allowlist_status=pending` and `execution_allowed=0`. Discovery never grants execution authority; execution still requires the static Cobble ToolBroker allowlist/schema path. Stable failures include timeout, auth, transport, JSON-RPC/protocol version, duplicate tool name, and invalid tool schema codes.

Headers, environment values, API keys, and stdio secrets remain write-only and are excluded from DTOs, audit payloads, event data, and tests that inspect serialized responses.

### 12.4 Asynchronous Report lifecycle

`POST /api/v1/workbench/reports` and `/reports/{id}/retry` return `202` with the queued Report DTO. The background worker advances:

```text
queued -> running -> completed | failed
```

Report DTOs now include `challenge_id`, `session_id`, `generation_mode`, and `attempt_count` in addition to the existing fields.

- Reporter execution uses the AgentProfile's referenced ModelProfile and a read-only Reporter profile with an empty tool allowlist.
- DSH executes one model-only turn; report input is restricted to Challenge/Task summaries, Evidence IDs, bounded ToolRun summaries, and CandidateFlags.
- Valid non-empty Markdown becomes a new immutable Artifact and Report Revision.
- Failure preserves the prior successful Artifact/version and stores `failure_json`.
- Retry always creates the next Revision; it never overwrites an older Artifact.
- `generation_mode=deterministic_fallback` is allowed only for the test environment with explicit `allow_deterministic_fallback=true`.
- Startup converts interrupted `running` attempts to `interrupted`, requeues the Report, and resumes it.

### 12.5 Workbench event log and SSE

Migration `0018` adds an append-only `workbench_events` stream plus one durable stream epoch.

- Event IDs use `<stream_epoch>:<seq>`, and `seq` is monotonic across the replayable stream.
- Reconnect uses `Last-Event-ID`; the current epoch replays strictly after the supplied sequence. A different epoch restarts from zero.
- Scope filters are exact and include `global`, `project`, `case`, `session`, and `task`.
- The shipped routes are:
  - `GET /api/v1/workbench/events`
  - `GET /api/v1/workbench/sessions/{session_id}/events`
  - `GET /api/v1/workbench/tasks/{task_id}/events`
- SSE payloads contain IDs, state, and bounded summaries only. API keys, headers, environment values, and raw tool output are forbidden.

Implemented event families include `project.created|updated|archived`, `challenge.created|updated|archived|imported`, `case.created`, `config.validation_started|succeeded|failed`, `config.activated|rolled_back`, and `report.started|completed|failed`.

### 12.6 Frontend synchronization required

The frontend must synchronize these DTO changes before using the new backend:

- Case, Task, and Session DTOs now include `project_id` and `challenge_id`.
- Dashboard adds `project_count`, `challenge_count`, and `solved_challenge_count`.
- `/challenges` items now use the full Challenge DTO from section 12.1; `source=legacy_case_projection` is no longer synthesized from Cases.
- All Workbench mutations must send `Idempotency-Key`; retries must reuse the key and byte-identical JSON body.
- Report list/detail/detail consumers must handle `queued|running|completed|failed`, `202`, `generation_mode`, and `attempt_count`.
- Event consumers must parse `<stream_epoch>:<seq>` IDs and tolerate reconnect/replay.
- Configuration validation consumers must render stable error codes and must not expect a local-only valid response.

## 13. Phase 3 backend implementation delta

Sections 1–12 remain authoritative and unchanged. This section records the
Phase 3 additions. It is additive: no existing DTO, field, error code, or route
semantics were altered.

### 13.1 Project and Challenge move to Cobble core (Phase 3A)

Phase 2 left Project/Challenge persistence single-writer in the Python BFF
(Phase 2 `Remaining Risk 1`; the old Phase 2 status is archived per
`docs/migration/2026-12-docs-cleanup/README.md`). Phase 3A moves the domain
into Cobble core and demotes the BFF tables to a replayable projection.

**Fact source.** Cobble core owns the durable records in `var/data/cobble.db`.
The BFF must call core (or read a projection rebuilt from a core export) and must
not author these records itself.

**Core schema.** `internal/blackboard` migration v14 adds, additively and
idempotently, these tables (core already had an unrelated runtime `challenges`
table keyed by platform `pid`, so the domain table is explicitly namespaced):

| Table | Meaning |
| --- | --- |
| `projects` | Workbench project, `prj_` ids, `UNIQUE (environment, source, source_id)` |
| `workbench_challenges` | Workbench challenge, `chal_` ids, `UNIQUE (environment, source, project_id, source_id)` |
| `workbench_challenge_attachments` | challenge → artifact attachments with `ordinal` |
| `workbench_case_scopes` | `case_id` → `(challenge_id, project_id, environment)` mapping |
| `workbench_domain_events` | append-only core-emitted domain event stream |

Preserved Phase 2 semantics: `prj_`/`chal_` ids, `environment`, `source`
(`platform|local|import|legacy_case_projection`), `external_id`, `source_id`,
`source_hash` (64 lowercase hex), `projection_version`, and monotonic `revision`
(>= 1).

**Core command surface.** The BFF consumes these verbs; each prints exactly one
JSON object on stdout, and failures print one JSON envelope on stderr with a
non-zero exit code.

| Command | Output |
| --- | --- |
| `cobble wb-status --environment <env>` | `{"environment":…,"counts":{projects,challenges,attachments,case_scopes}}` |
| `cobble wb-export --environment <env>` | full replayable export (`projects`, `challenges`, `attachments`, `case_scopes`) |
| `cobble wb-import --environment <env> --file <json>` | `RebuildReport`; accepts a full export or a single `{project, challenge}` bundle |
| `cobble wb-rebuild --environment <env> --file <json>` | `RebuildReport` with `before`/`after` counts; accepts a full export only |
| `cobble wb-events --environment <env> --since <seq> [--limit N]` | core domain events after a cursor plus the next cursor |
| `cobble wb-apply --environment <env> --file <json>` | `{"environment":…,"results":[…]}` for the ordered write protocol below |

**Error codes.** Core refuses to overwrite on identity/hash conflicts:

| Code | Meaning |
| --- | --- |
| `source_hash_conflict` | same source identity re-imported with a different `source_hash`; the stored row is left untouched |
| `identity_conflict` | a source identity or a stable id is already bound to a different record |
| `unknown_project` | challenge import references a project that core does not have |
| `unknown_challenge` | a challenge id is not present in core |
| `revision_conflict` | an update/archive passed an `expected_revision` that no longer matches; the stored row is unchanged |
| `invalid_input` | id prefix, environment, source, revision, `source_hash` shape, or `submission_policy_json` is invalid |

**Core write protocol.** `wb-apply` takes `{"operations":[…]}` and executes the
operations in order, failing fast. Each operation is individually durable, so a
refusal reports the failing index (`operation 0 (project.update): …`) while every
earlier operation stays committed. Supported operations:

| `op` | Required fields | Result |
| --- | --- | --- |
| `project.create` | `project` | mints `prj_<hex>` when `id` is absent |
| `project.update` | `id`, `project_patch`, `expected_revision` | revision bumped, `source_hash` preserved |
| `project.archive` | `id`, `expected_revision` | `status=archived` |
| `challenge.create` | `challenge` (with `project_id`) | mints `chal_<hex>` when `id` is absent |
| `challenge.update` | `id`, `challenge_patch`, `expected_revision` | revision bumped |
| `challenge.archive` | `id`, `expected_revision` | `status=archived` |
| `bundle.import` | `bundle` | one-shot project + challenge import |

Identity rules: core mints `prj_`/`chal_` ids for creates, and derives
`source_id` from `external_id` when present, otherwise from the minted id.
`source` defaults to `local` for creates. Operation environments must match the
command environment; a mismatch is refused rather than silently retargeted.
`source_hash` tracks the imported upstream content, so local edits bump
`revision` without rewriting it, matching the Phase 2 BFF rules.

**Who writes (Phase 3A, step 2).** Project and Challenge writes now originate in
Cobble core. The control plane calls `wb-apply` and copies core's authoritative
record verbatim into its own tables, which are therefore a *disposable read
projection*: `ProjectChallengeService.rebuild_projection(environment)` deletes
the environment's rows and replays them from `wb-export`, so a damaged or empty
projection is recoverable without touching core. Challenge attachment rows are
artifact links owned by the control plane and are carried across a rebuild.

Wire compatibility is preserved: core's `revision_conflict` is translated back to
the published `resource.revision_conflict`, and core's
`identity_conflict`/`source_hash_conflict` to `project.source_conflict` /
`challenge.source_conflict`. Operation results echo the full authoritative
Project/Challenge so no extra round trip is needed. Bounds the projection's CHECK
constraints enforce (name ≤160, description ≤8000, title ≤200, category ≤128,
challenge description ≤64000, `flag_format` ≤1000) are now also enforced by core
as `invalid_input`, so core can never accept a record the projection cannot hold.

**Event origin (Phase 3A, step 3).** The events served by
`/api/v1/workbench/events` for Project/Challenge facts are Cobble core's: the BFF
projects core's domain event stream into its append-only event log and keeps
core's `event_id`, payload and timestamp, assigning only its own stream sequence
and scope columns. Projection is idempotent (keyed by core's `event_id`, so a
replay neither duplicates an event nor consumes a sequence) and cursor-driven per
environment, so an interrupted projection resumes where it stopped. Event
families and the SSE envelope are unchanged; `data` carries core's fields, which
include `environment`, `status` and `revision`. Core also records audit events
that the BFF does not surface yet (projection rebuilds, attachment replacement,
case-scope linking); those are skipped by the projector, not deleted from core.
Case-, session-, task-, config- and report-scoped events remain BFF-authored
because the BFF still owns those resources.

**Idempotent migration.** Re-running `wb-import` with a byte-identical payload
creates nothing, re-emits no event, and reports `created=0, replayed=N`. A
`source_hash` mismatch is refused rather than overwritten, which is the required
"hash conflict must not clobber" rule.

**Disposable projection.** `wb-rebuild` deletes the environment's projection and
replays an export. `before` and `after` counts must match; replaying the same
export twice must not duplicate rows. Domain events are append-only and survive a
projection delete.

**Core-emitted events.** Project/Challenge lifecycle transitions emit
`project.created|updated|archived`, `challenge.created|updated|archived`,
`case.scope.linked`, `challenge.attachments.replaced`, `projection.deleted`, and
`projection.rebuilt` from core into `workbench_domain_events`, served by
`wb-events`. The fact families (`project.*`, `challenge.*`) are projected verbatim
into the BFF event log, which remains the SSE transport; core's audit-only events
are not surfaced yet.

**3A is complete.** Every BFF read and write for Project/Challenge goes through
these verbs, the BFF no longer authors those facts, and the events the UI sees are
core's own (see "Event origin" above). Artifact content, `challenge_attachments`
links and Case records remain control-plane resources.

### 13.2 Secret store verbs (Phase 3B)

Cobble core owns credentials. The BFF stores a secret *reference* (name, hint,
scope) and a health status, and it can only obtain a value by asking core; it
never holds one in its own database, logs or API responses.

| Command | Output |
| --- | --- |
| `cobble secret-set --name N --value-file F [--hint H] [--scope S]` | metadata + `current_version` |
| `cobble secret-rotate --name N --value-file F [--hint H]` | metadata for the new version |
| `cobble secret-get --name N` | metadata plus `value` (the only verb that prints a value) |
| `cobble secret-list` | `key_fingerprint` and per-secret metadata with health |
| `cobble secret-check` | `key_fingerprint` and a name→`ok\|unreadable` health map |
| `cobble secret-rollback --name N --version K` | metadata pointing at version K |
| `cobble secret-delete --name N [--force]` | `deleted`; refused while referenced |
| `cobble secret-reference --action list\|add\|remove --name N --owner-kind K --owner-id I` | the owners that depend on a secret |

Storage is AES-256-GCM from the Go standard library: one random nonce per version,
with the secret name and version as associated data, so a ciphertext moved to
another name or version fails authentication instead of decrypting. Tables
(`secrets`, `secret_versions`, `secret_references`) hold metadata, nonces and
ciphertext only; `hint` is deliberately human-readable and must never contain the
value. Versions are append-only, so `rotate` then `rollback` is reversible.

The 32-byte master key is separate from the database: `COBBLE_MASTER_KEY` (hex or
base64) or a key file whose permissions must be `0600`
(`COBBLE_MASTER_KEY_FILE`, default `var/data/master.key`, created on first use and
refused if group- or world-readable). `key_fingerprint` is a non-reversible
8-byte digest of the key, so an operator can tell a key change from a value
change without ever seeing the key.

Error codes: `unknown_secret`, `secret_referenced` (the message names every
owner), `master_key_invalid`, `secret_unreadable` (wrong key, truncated or
corrupted ciphertext), `invalid_input`. None of them echo a value, and neither do
successful metadata responses.

**Control-plane side (Phase 3B, step 2).** The configuration API still accepts
`api_key`, `headers` and `env` exactly as before, but the BFF now hands each leaf
to core and keeps only a reference:

```json
{"api_key": {"name": "configuration.mdp_<id>.api_key", "hint": "-key", "version": 1},
 "headers": {"Authorization": {"name": "configuration.mcp_<id>.headers.Authorization",
                               "hint": "alue", "version": 1}}}
```

`secret_refs_json` holds that object on the resource row and on each version row;
`secret_json` is written as `{}` and never read on a serving path. Responses are
unchanged — `credential_configured`, `credential_hint`, `header_names` and
`environment_key_names` now come from the references, so no value is decrypted to
answer a read. A probe that genuinely needs a credential asks core for it inside
`with_resolved_secrets`, which returns a copy for that one call.

Each reference registers its owner (`configuration:<resource_id>`), so core
refuses to delete a secret that a configuration still uses and names it. A
configuration rollback restores the earlier revision's references *and* rolls the
core secret back to the recorded version, so the credential itself returns.

`migrate_plaintext_secrets()` runs at startup, moves any legacy `secret_json`
plaintext into core (version rows included, with the immutability trigger
recreated around the rewrite) and empties the columns; it is idempotent and
records its state in `secret_plaintext_migrations`. `restore_plaintext_secrets()`
is the down path: it writes the values back into `secret_json` from core for a
build that predates the store. `plaintext_secret_state()` reports whether
anything is still stored in the clear, and the column itself is dropped in a later
migration once no database in the field needs the rollback target.

**Fixed while wiring this up.** `PATCH /model-profiles/{id}` with `api_key` used
to store the literal mask `**********`: `model_dump(mode="json")` renders a
pydantic `SecretStr` as the mask, so the value never reached the database and a
working credential was silently replaced. The route now reads
`request.api_key.get_secret_value()` and excludes the field from the dump.

### 13.3 Approval decisions and the ToolDefinition catalog (Phase 3C)

**Deciding an approval binds to the reviewed arguments.** `POST
/api/v1/approvals/{approval_id}/decision` requires the caller to echo the
`arguments_sha256` of the approval it is deciding:

```json
{"decision": "approved", "actor": "local-operator", "reason": "Authorized install",
 "arguments_sha256": "9f2c…<64 hex>"}
```

The digest is compared inside the same transaction that flips the status, so a
decision can never be applied to a request whose arguments moved after they were
shown. Failures are explicit: a body without `arguments_sha256` is `422`, and a
digest that does not match the stored one is `409 approval.arguments_mismatch`
with the approval left pending. The decision is audited with the digest it was
bound to.

**`GET /api/v1/tool-definitions`** lists everything the workbench can see, from
both sources, in one collection:

| Field | Native | Discovered MCP |
| --- | --- | --- |
| `source` | `native` | `mcp` |
| `id` | `native.<namespace>.<action>` | `mcp_tool_definitions.id` |
| `namespace` / `category` | capability namespace | `server_id` / `mcp` |
| `risk`, `lane`, `writer`, `idempotent`, `arguments_model`, `timeout_ms` | from the locked catalog | absent (`null`); `risk` is `r0` |
| `description`, `schema_sha256`, `revision` | absent / `null` | from discovery |
| `allowlist_status` | `approved` | `pending`/`approved`/`rejected` |
| `execution_allowed` | `true` | always `false` |

The response also carries `catalog_version` and `catalog_sha256` so a client can
tell which catalog it is reading. Filters: `source=native|mcp`, `server_id`, and
`allowlist_status`. Because native actions are always allowlisted and have no
server, `server_id` or an `allowlist_status` other than `approved` narrows the
result to discovered MCP tools. Listing is metadata only — no credential value
from a server configuration appears in the response.

**Configuration delete and default.**

- `DELETE /model-profiles/{id}`, `DELETE /mcp-servers/{id}`,
  `DELETE /agent-profiles/{id}` → `204`. `If-Match` and `Idempotency-Key` are both
  required, like every other configuration write. The delete releases the
  resource's core secret references (the owner is unregistered, so the secret
  becomes deletable) and emits `config.deleted`.
- Deleting is refused with `409 configuration.in_use` while a project uses the
  resource as its default, and the message names the project. Clear the project's
  `default_model_id` / `default_agent_id` first.
- Version rows and per-resource audit rows cascade with the resource, as declared
  by migration 0014. The deletion itself stays visible in the workbench event
  stream (`config.deleted`, with kind, name, revision and environment but no
  credential).
- **Setting a default needs no new endpoint**: `PATCH /projects/{id}` already
  accepts `default_model_id` and `default_agent_id`, and the project response
  returns them.

### 13.4 Task controls (Phase 3C)

A task carries four capability flags so a client renders only the controls that
can actually work: `can_pause`, `can_resume`, `can_cancel`, `can_retry`. They
describe the state, not the caller.

| Endpoint | Legal from | Repeat behaviour |
| --- | --- | --- |
| `POST /api/v1/tasks/{id}/pause` | `planning`, `executing` | already `paused` → `200`, no new event |
| `POST /api/v1/tasks/{id}/resume` | `paused` | not paused → `400 task.not_paused` |
| `POST /api/v1/tasks/{id}/cancel` | every non-terminal state | already `cancelled` → `200`, no new event |
| `POST /api/v1/tasks/{id}/retry` | `failed`, `cancelled`, `interrupted` | otherwise → `400 task.not_retryable` |

Each returns the updated task (same shape as `GET /tasks/{id}`), so the caller
never has to re-read. Refusals are explicit and typed: `task.not_pausable`,
`task.not_paused`, `task.not_cancellable`, `task.not_retryable`, plus the
existing `task.state_conflict` when the underlying transition table rejects the
move. `resume` and `retry` both re-enter `planning`, because that is the only
state an Agent turn may start from.

`pause` and `cancel` are idempotent on purpose — repeating them does not fail and
does not append a second state change — so a retried control request cannot
double-apply. Every applied action writes one `task.*` event to the task timeline
(`task.paused`, `task.resumed`, `task.cancelled`, `task.retry_requested`) on top
of the generic `task.state_changed`, and one audit row with the same payload.

State machine additions this required: `cancelled` is now reachable from every
non-terminal state and is terminal, and `failed` / `cancelled` can return to
`planning` through an explicit retry or recovery. Nothing else changed; the
existing legal transitions are untouched.

### 13.5 Turn history (Phase 3C)

The workbench executes Agent turns in the control plane, so it now records one
**Turn** per invocation instead of leaving history implicit:

| Endpoint | Returns |
| --- | --- |
| `GET /api/v1/tasks/{task_id}/turns` | a task's turns, newest first (`limit` ≤ 200) |
| `GET /api/v1/sessions/{session_id}/turns` | one Session's turns in `turn_no` order |
| `GET /api/v1/turns/{turn_id}` | one turn |
| `GET /api/v1/turns/{turn_id}/messages` | the turn's bounded message excerpts in order |
| `POST /api/v1/turns/{turn_id}/cancel` | request cancellation of a running turn |

A turn carries `turn_no` (monotonic inside its session), `role`, `input_summary`,
`status`, `finish_reason`, `usage`, `llm_call_id`, `tool_run_ids`, `error`,
`created_at` / `updated_at` / `finished_at`. Status is one of `queued`,
`running`, `waiting_approval`, `completed`, `failed`, `cancelled`,
`interrupted` — the runtime uses `running` then `completed` or `failed` today,
and the remaining values are reserved for the approval and cancel paths.

`POST /api/v1/tasks/{task_id}/turns` now returns `turn_id` and `turn_status`
alongside the Session and Checkpoint identity, so a client can fetch the turn's
history without a second lookup. The `messages` list holds role-tagged excerpts
(`system` / `user` / `assistant` / `tool`) truncated to 8000 characters with a
`truncated` flag set when content was cut; **the DSH session log remains the
authoritative content source**, this is a bounded projection.

A turn is settled exactly once: a terminal turn is never rewritten, so a late or
duplicated settle keeps the first terminal status, reason and error. This is what
makes the cancel path safe to build on top — a cancel that races the running
thread cannot be silently overwritten by it.


#### Cancellation is a request, not a verdict

`POST /turns/{turn_id}/cancel` marks the turn, and the coordinator that owns the
turn writes its terminal state. Two writers never disagree about one outcome.

DSH exposes no mid-turn wire cancel: the adapter cancels by closing the runtime,
which stops an in-flight turn by tearing the client down. So the request is
recorded immediately — the response returns the turn with `cancel_requested_at`
set and its status still `running` — and whichever way the run comes back, the
coordinator sees the request:

| The run came back as | The turn settles as | The task settles as |
| --- | --- | --- |
| a teardown error | `cancelled`, `finish_reason: cancelled` | `interrupted` |
| a completed answer | `cancelled` (the late answer is not the operator's outcome) | `interrupted` |

The task becomes `interrupted`, never `failed`: an operator decision must not be
reported as a defect, and `interrupted` is resumable, so the work is recoverable
rather than lost. The unfinished LLM call is likewise recorded as `interrupted`
with `error_category: cancelled` instead of `failed`, so the usage ledger does not
blame the provider. One `task.cancelled` timeline event is written, and the caller
that was waiting on the cancelled turn receives `409 turn.cancelled`.

A turn that already has an outcome is returned unchanged: there is nothing left to
stop, so the endpoint is an idempotent no-op rather than an error. Cancelling only
ever targets the caller's own turn — if a *different* Session is running, the
request fails with `409 turn.cancel_target_mismatch` instead of interrupting
somebody else's work.

### 13.6 Session detail and title (Phase 3C)

| Endpoint | Purpose |
| --- | --- |
| `GET /api/v1/sessions/{session_id}` | one Session with its turn and usage aggregates |
| `PATCH /api/v1/sessions/{session_id}` | set `title` (the only operator-editable field) |

The detail response composes facts the runtime already owns rather than adding
new ones: identity and status from the Session binding, `project_id` /
`challenge_id` from its Case, `turn_count` / `last_turn_id` /
`last_turn_status` / `last_finish_reason` / `error` from its Turns, and
`usage.{call_count,input_tokens,output_tokens,total_tokens,provider,model,model_profile_id}`
from its LLM calls. A Session with no turns reports zeroes and nulls, never
missing keys.

`PATCH` accepts **only** `title` (`extra="forbid"`, 1..200 characters, trimmed),
so a client cannot declare a Session `completed` — status belongs to the runtime,
and the schema refuses the field rather than ignoring it. The title is bounded by
a database trigger as well, so a writer that bypasses the API still cannot store
an out-of-range title. A rename publishes `session.renamed` on the workbench
event stream and appends a `session.renamed` row to the case audit chain, and it
never changes status or turn state.

Not projected, because this build has no source for it: `agent_profile_id`
(there is no AgentProfile entity yet) and a stored `error` beyond the latest
turn's failure.

The Session **list** remains `GET /api/v1/workbench/sessions` (environment-scoped
product view). Detail and rename sit on the contract path `/sessions/{id}`;
unifying the list path is a 3D cleanup item.

### 13.7 Flag ledger: CandidateFlag and Submission (Phase 3C)

Cobble core already owns candidate flags, their grounding derivations and the
submission ledger; the workbench only reads them:

| Endpoint | Returns |
| --- | --- |
| `GET /api/v1/challenges/{challenge_id}/candidates` | candidates + derivations + submissions (`limit` ≤ 500) |

Core grew one read verb for this, `cobble wb-candidates --challenge <id>
[--limit N]`, returning `{challenge_id, candidates[], submissions[]}` where each
candidate carries its `derivations[]`. The BFF calls it through the same typed
core client as Project/Challenge and **persists nothing** — there is exactly one
writer for these facts.

The Challenge is resolved in the BFF projection first, so an unknown or
unimported Challenge is a `404`, not a silently empty ledger. A Challenge core
knows but that has no candidates yet returns empty lists, never nulls.

Identifiers stay core's integer `id` values rather than `flag_`-prefixed strings:
core keys these rows by `INTEGER PRIMARY KEY AUTOINCREMENT`, and minting a
parallel string id in the BFF would create a second identity for the same row.
The contract's prefix vocabulary applies to entities core keys by string.

Flag literals are returned verbatim. This is the operator-facing workbench read
and a candidate the operator cannot read is one they cannot submit; the core
**event** stream still carries only the flag hash.

Not implemented in 3C: creating, grounding or rejecting a candidate from the
workbench. Grounding requires core's replay provider and the orchestrator's
verification path, so a BFF write endpoint would either duplicate that logic or
fake a verdict. Those writes stay with the runtime until a core-side verb exists
that performs verification and reports the real outcome.

### 13.8 Workspace settings (Phase 3C)

| Endpoint | Returns |
| --- | --- |
| `GET /api/v1/workbench/settings?environment=` | the enforced values, the read-only ones, and the unsupported ones |
| `PUT /api/v1/workbench/settings?environment=` | one new revision, guarded by `expected_revision` |
| `GET /api/v1/workbench/settings/versions?environment=` | the revision history, newest first |

The Settings screen came from a local mock whose shape has seven fields, but only
one of them has anything in the backend that consumes it. A settings row nothing
reads is a save that changes nothing, so this surface does not pretend:

| Field | Reported as | Why |
| --- | --- | --- |
| `retentionDays` | writable | it decides `expires_at` on every new Idempotency-Key reservation |
| `logLevel` | read-only, with a reason | it is process configuration read at startup; a runtime write cannot change the running logger |
| `environment` | unsupported, with owner | every Project and Challenge carries its own environment as a request field |
| `concurrency` | unsupported, with owner | concurrency is per configuration resource |
| `requireFlagConfirmation` | unsupported, with owner | flag confirmation is a per-Challenge submission policy |
| `autoApproveReadonly` | unsupported, with owner | approvals are operator decisions; no autonomous approval path exists |
| `redactSecrets` | unsupported, with owner | Session events are always redacted and must not become switchable off |

Writing a field the backend does not enforce is refused with
`400 settings.field_not_writable`, naming the field and why, and nothing is
persisted - a refusal is honest, an accepted no-op is not. `values_empty` is
refused for the same reason: a revision that changes nothing is noise.

`expected_revision` makes the write optimistic: a stale writer gets
`409 settings.revision_conflict` instead of silently overwriting a newer
revision. Unset `retentionDays` keeps the built-in 25-hour grace, so the default
behaviour is unchanged until an operator states a value.

Each write appends a row to the version history and publishes one
`settings.updated` event at `global` scope carrying the revision transition. The
case audit chain could not be used here: `audit_events.case_id` is `NOT NULL`,
and workspace settings are not case-scoped facts.

Settings are per environment, stored as `wset_production` / `wset_test`.

## 14. Phase 3 delta

Phase 3 added the sections above without changing any Phase 1/2 DTO, field, or
error code. This chapter states what the delta contains and what the compatibility
routes promise.

### 14.1 What the delta added

| Section | Addition |
| --- | --- |
| 13.1 | Project/Challenge moved into Cobble core, projected read-only into the BFF |
| 13.2 | Secret store: values live in core, the BFF stores only references |
| 13.3 | Approvals bind to `arguments_sha256`; `/tool-definitions` catalog |
| 13.4 | Task controls: pause, resume, cancel, retry, with capability flags |
| 13.5 | Turn history, and cancellation as a request rather than a verdict |
| 13.6 | Session detail and the operator-editable title |
| 13.7 | The flag ledger (candidates, grounding derivations, submissions) is readable |
| 13.8 | Workspace settings, scoped to the value the backend enforces |

Everything else the workbench screens needed was listed as still unavailable in
the Phase 3 backend status (archived per `docs/migration/2026-12-docs-cleanup/README.md`),
with the reason and the owning interface.

### 14.2 Compatibility route removal plan

Phase 2's pre-workbench mutation routes stay served, but they are deprecated and
their removal is scheduled rather than open-ended:

- **Sunset date: 30 June 2027.**
- **Removal release: post-Phase-4.**

Every response from a deprecated route carries `Deprecation: true` and
`Sunset: Wed, 30 Jun 2027 00:00:00 GMT`, including refusals, so a client cannot
miss the deadline by only reading success paths. When the successor is a concrete
path it is also advertised as
`Link: </api/v1/workbench/...>; rel="successor-version"`.

Routes that create a fact require an `Idempotency-Key`; the deprecated controls
that are idempotent by construction do not, because repeating one converges on the
same state instead of creating a second fact. That classification lives in
`control-plane/src/cobble/api/compat.py`, and a test asserts that every classified
route is a route the application actually serves, so the policy cannot drift away
from the routing table.

The requirement is a deployment policy, not a hard-coded one
(`server.require_idempotency_key`, default true, override with
`COBBLE_SERVER_REQUIRE_IDEMPOTENCY_KEY`). Production keeps the default; a local
development configuration may relax it. Relaxing it removes only the requirement -
a caller who volunteers a key still gets replay protection, and the deprecation
headers are unaffected.

Field-by-field successors:

| Deprecated route | Successor |
| --- | --- |
| `POST /api/v1/cases` | `POST /api/v1/workbench/projects` |
| `POST /api/v1/cases/{case_id}/tasks` | `POST /api/v1/workbench/tasks` |
| `POST /api/v1/cases/{case_id}/artifacts/apk` | `POST /api/v1/workbench/artifacts` |
| `POST /api/v1/approvals/{approval_id}/decision` | `POST /api/v1/tool-calls/{tool_call_id}/review` |
| `POST /api/v1/tasks/{task_id}/wrap-up` | `POST /api/v1/workbench/reports` |
| `POST /api/v1/audit/cases/{case_id}/exports` | `POST /api/v1/workbench/audit-exports` |
| `POST /api/v1/harness/turns` | `POST /api/v1/tasks/{task_id}/turns` |
| `POST /api/v1/harness/sessions/{session_id}/mirror` | `GET /api/v1/sessions/{session_id}` |
| `PUT /api/v1/settings/context-policy` | `PUT /api/v1/workbench/settings/context-policy` |

The remaining deprecated routes (`tasks/{id}/turns`, `checkpoints`,
`context/plan`, `context/compact`, `orchestrate`, `intents/{id}/resume`,
`flag-evidence`, `tool-calls`, `PATCH /sessions/{id}`) keep their paths under the
workbench contract; they are deprecated as a surface, not moved.

### 14.3 Event coverage

The Phase 3 delta added these event types to the workbench stream. Each one is
published after its domain write commits, so a client that receives it can read
the new state and find it true.

| Family | Event types |
| --- | --- |
| Project / Challenge | `project.created`, `project.updated`, `project.archived`, `challenge.created`, `challenge.updated`, `challenge.archived`, `challenge.imported` |
| Case | `case.created` (emitted by Challenge import, which is what creates a case here) |
| Session | `session.renamed` |
| Turn | `turn.cancel_requested` |
| Task | `task.paused`, `task.resumed`, `task.cancelled`, `task.retry_requested` |
| Approval | `approval.decided` |
| Settings | `settings.updated` |
| Configuration | `config.validation_started`, `config.validation_succeeded`, `config.validation_failed`, `config.activated`, `config.rolled_back`, `config.deleted` |
| Secret Reference | `config.secret_ref_set`, `config.secret_ref_removed` |
| Report | `report.started`, `report.completed`, `report.failed` |

Two payload rules hold across the delta. An idempotent-control event carries the
transition (`from_state`, `to_state`, `reason`, `actor`) rather than a verdict, so
a stream reader cannot mistake a request for an outcome. And a secret reference
event carries the field `paths` and the binding hash, never a value: a stream that
carried a secret would make every future log, screenshot and export a leak.

**CandidateFlag and Submission had no event type in Phase 3, deliberately.** The
BFF had no write path for either - grounding a candidate needs core's replay
provider and a submission needs the orchestrator's verification path - so an event
type would have advertised a stream that could never fire. Phase 4A closed that
gap with core-side verbs (`wb-candidate-*`, `wb-submission-create`) that perform
the verification and report its real outcome; §15.1 lists the four event types
that now fire and the tests that prove they do.

## 15. Phase 4 backend implementation delta

Phase 4 turned four "read-only by construction" surfaces into real write and
execution paths, and pinned one decision as permanent. No Phase 1–3 DTO, field or
error code changed.

| Section | What becomes real |
| --- | --- |
| 15.1 | CandidateFlag write path and grounding move into Cobble core |
| 15.2 | MCP tools go `pending → approved` and execute for real |
| 15.3 | One report attempt has one owner across processes |
| 15.4 | Model runtime enable path and the degradation contract |
| 15.5 | Session creation is permanently absent |
| 15.6 | Acceptance-test index: route and error code → test name |

### 15.1 CandidateFlag write path lands in core (Phase 4A)

The BFF now writes flags, but it still does not **author** them: every mutation is
one `cobble wb-*` invocation, and core's own `internal/state/flag_verification.go`
decides whether a candidate is grounded. There is no second grounding
implementation in Python.

Routes (all mutations require `Idempotency-Key`):

| Route | Effect |
| --- | --- |
| `GET /api/v1/challenges/{challenge_id}/candidates` | Read the ledger (candidates, derivations, submissions) |
| `POST /api/v1/challenges/{challenge_id}/candidates` | Record an operator-proposed candidate → `201` |
| `POST /api/v1/challenges/{challenge_id}/candidates/{candidate_id}/ground` | Ask core to ground it |
| `POST /api/v1/challenges/{challenge_id}/candidates/{candidate_id}/reject` | Reject with a reason |
| `POST /api/v1/challenges/{challenge_id}/submissions` | Submit a grounded candidate → `201` |

A candidate requires `source_fact_id > 0`: the evidence fact is the provenance
gate, and it is the same fact id the round machine's verification path takes, which
is why grounding here is reuse rather than a parallel implementation. Grounding
modes are `off`, `fallback` (default) and `strict`
(`COBBLE_FLAG_REPLAY_MODE`, `COBBLE_FLAG_REPLAY_TIMEOUT`).

Error codes:

| Code | HTTP | Meaning |
| --- | --- | --- |
| `workbench.core.unknown_candidate` | 404 | No candidate with that id on this challenge |
| `candidate.source_required` | 400 | `source_fact_id` missing or zero |
| `candidate.not_grounded` | 409 | Submission of a candidate that is not grounded |
| `candidate.rejected` | 409 | Submission of a rejected candidate |
| `candidate.already_decided` | 409 | Second decision on a settled candidate |
| `submission.duplicate` | 409 | The same flag was already submitted for this challenge |
| `submission.provider_unavailable` | 503 | The competition platform refused or was unreachable |

Grounding verdicts: `grounded_direct`, `verified_replay`, `grounded_literal`,
`rejected`, and `accepted` once the platform accepts the submission. A submission
is only possible for a grounded verdict, and the outcome is the platform's own
(`accepted` / `rejected` / error) — never the BFF's opinion.

Events: `candidate.created`, `candidate.grounded`, `candidate.rejected`,
`submission.recorded`. Their payloads carry `flag_sha256`, never the flag literal,
so a stream subscriber cannot turn a flag into a log line.

### 15.2 MCP tools: approval is a decision, execution is real (Phase 4B)

Discovery previously wrote every tool with `allowlist_status = 'pending'` and
`execution_allowed = 0` hard-coded, and nothing could ever approve one. Migration
`0028` removes that constraint, adds `approved_by` / `approved_at` /
`rejection_reason`, and enforces the coherence rule in the schema:
`allowlist_status = 'approved'` implies `execution_allowed = 1` **and** an
approver with a timestamp; any other status implies `execution_allowed = 0`.

State machine (`pending` is the only entry state):

```
pending ──approve──▶ approved ──rediscovery with a new schema_sha256──▶ pending
   │
   └──reject(reason required)──▶ rejected ──rediscovery with a new schema──▶ pending
```

- Approval is bound to `schema_sha256`. A rediscovery that produces the same hash
  preserves the decision; a changed hash resets the row to `pending`, clears the
  approver and the rejection reason. Swapping a tool's schema can never inherit an
  approval.
- Repeating the same decision is an idempotent no-op (`changed: false`). Reversing
  a settled decision is `409 mcp_tool.already_decided`.
- A rejected tool is refused with `409 mcp_tool.rejected`; a pending tool with
  `409 mcp_tool.not_approved`. Neither is silently downgraded to "run anyway".

A decision leaves two records, both written after the row commits:

- `workbench_events` → `mcp_tool.approved` / `mcp_tool.rejected` (the SSE stream).
- the **global audit chain** → `audit_global_events`, same append-only hash
  construction as the case chain but over the constant scope `global`, because a
  tool definition belongs to no case and `audit_events.case_id` is NOT NULL.
  `entry.kind` is the event type, `entry.actor` the reviewer, and the payload
  carries `definition_id`, `server_id`, `tool_name`, `schema_sha256`, `decision`.

`GET /api/v1/audit/global` reads that chain back with its verification result
(`events[]` + `verification{ok, event_count, last_seq, last_hash}`). Both records
are best-effort: the decision is already durable, so an append failure is logged
and never reported as a failed decision.

Routes:

| Route | Notes |
| --- | --- |
| `GET /api/v1/workbench/mcp-tools/{definition_id}` | Returns the definition and the `etag` its decision needs |
| `POST /api/v1/workbench/mcp-tools/{definition_id}/decision` | `Idempotency-Key` + required `If-Match`; returns `ETag` |
| `POST /api/v1/workbench/mcp-tool-calls` | Executes one approved tool |
| `GET /api/v1/audit/global` | Reads the global audit chain (tool decisions) and verifies it |

`If-Match` carries `"mtool-" + sha256(id:revision:schema_sha256)[:32]`. Because the
token is derived from the schema hash, a rediscovery that changes neither keeps a
reviewer's token valid, and one that changes the schema rotates it — so a stale
approval cannot land.

Execution goes through core's `internal/mcp` client (`cobble mcp-call`): the
broker resolves the approved target, validates the arguments against the reviewed
schema, and only then asks core to spawn the server and call the tool. The result
is an ordinary tool run — persisted, audited, evidence-bearing — so an MCP call is
visible exactly like a native tool call. The server command travels as a JSON argv
array and its environment travels in the child process environment, never in argv.

Supported revisions: `2025-06-18` (requested), `2025-03-26`, `2024-11-05`. The
discovery probe and the execution client share this set, so a server cannot pass
discovery and then fail execution on a revision mismatch.

Error codes:

| Code | HTTP | Meaning |
| --- | --- | --- |
| `mcp_tool.if_match_required` | 400 | Decision sent without `If-Match` |
| `mcp_tool.reason_required` | 400 | Rejection without a reason |
| `mcp_tool.revision_mismatch` | 409 | `If-Match` does not match the current schema token |
| `mcp_tool.already_decided` | 409 | Reversing a settled decision |
| `mcp_tool.not_approved` | 409 | Execution of a pending tool |
| `mcp_tool.rejected` | 409 | Execution of a rejected tool |
| `mcp_tool.ambiguous` | 400 | Tool name exists on more than one server; pass `server_id` |
| `mcp_tool.transport_unsupported` | 400 | `http`/`sse` servers cannot be executed by this build |
| `mcp_tool.arguments_invalid` | 400 / 502 | Arguments do not satisfy the reviewed schema (400 at the review edge, 502 when the run fails) |
| `mcp_tool.identity_mismatch` | 502 | The call names a tool that is not the approved definition's |
| `mcp.unreachable` | 502 (run) / 503 (direct) | The server process could not be started or never answered |
| `mcp.protocol_incompatible` | 502 / 503 | The peer does not speak a supported MCP revision |
| `mcp.timeout` | 502 / 503 | No answer within the server's timeout |
| `mcp.response_too_large` | 502 / 503 | Response exceeded 4 MiB |
| `mcp.tool_failed` | 502 | The tool itself reported `isError` |

A refused *decision* is an HTTP error (the decision did not happen). A failed
*execution* is a persisted, failed tool run reported in the response body with
`ok: false` and one of these codes, because the run exists and must stay
auditable.

Events: `mcp_tool.approved`, `mcp_tool.rejected`.

### 15.3 Report leases (Phase 4C)

Two control-plane processes could run the same report twice. Migration `0027` adds
`report_leases` (`report_id` primary key, `holder`, `attempt_no`, `acquired_at`,
`renewed_at`, `expires_at`), and ownership is decided by **one conditional
write**, never by a read followed by a write:

```sql
INSERT INTO report_leases (...) VALUES (...)
ON CONFLICT(report_id) DO UPDATE SET holder = excluded.holder, ...
WHERE report_leases.expires_at <= excluded.renewed_at
```

The decision is `cursor.rowcount`: 1 means this process owns the attempt, 0 means
another live owner exists. The read inside the same `BEGIN IMMEDIATE` transaction
exists only to record *who* was displaced, never to decide whether to displace
them.

Semantics:

- Lease TTL is `2 × report timeout + 120s`, floor 300s, fallback 1800s. The owner
  renews on claim and releases on completion or failure.
- `start()` reconciles: an expired lease is taken over and the report re-run; a
  report stuck at `status = 'running'` with **no** lease row is reclaimed too,
  because claim and status flip are one transaction, so a running report without a
  lease is genuinely ownerless.
- A stale owner that finishes after losing its lease gets
  `409 report.lease_lost` and cannot complete or fail the report; only one
  revision is written.
- `holder` defaults to `<hostname>-<pid>-<uuid4[:8]>`, so two processes on the same
  host are distinguishable.

Events: `report.lease_taken_over`, `report.lease_reclaimed`, `report.lease_lost`,
in addition to the Phase 2 `report.started|completed|failed`.

A takeover and a reclaim also append to the **case audit chain**
(`audit_events.kind` = the event type, `actor` = `report_service:<holder>`,
payload `{report_id, holder, displaced_attempt, reason}`) and not only to the live
stream: who ran an attempt is a fact about the case, and a live stream is not
evidence. Both records are best-effort — the lease is already decided by the
conditional write, so an append failure is logged rather than allowed to change
the outcome.

### 15.4 Model runtime: how to enable it, and what happens when it is off (Phase 4D)

Enable path (all three must hold):

1. `harness.enabled = true` in `control-plane/config/app.yaml`, or
   `COBBLE_HARNESS_ENABLED=1`.
2. `harness.mode = "agent"` (a `diagnostic` harness refuses task turns with
   `400 harness.mode_agent_required`).
3. A reachable provider: `harness.provider` / `harness.model` must name a provider
   whose route resolves to a credential, and the endpoint must answer. The default
   `cobble-mock` route points at `COBBLE_MOCK_BASE_URL`
   (default `http://127.0.0.1:18082`) with `apiKeyEnv: COBBLE_MOCK_API_KEY`.

`./start.sh check` reports this as a WARN line, never a FAIL — a build without the
model runtime is a supported read-only workbench:

- `模型运行时: 未启用（harness.enabled=false）…` — turns will answer 503.
- `WARN 模型运行时: 已启用但缺少 <paths>` — the harness cannot start.
- `WARN 模型运行时: 已启用但 mock provider <url> 不可达` — start the mock or move to
  a real provider.
- `模型运行时: 就绪（profile=… provider=… model=… mode=…）`.

**Degradation contract (fixed):** with the runtime off,
`POST /api/v1/tasks/{task_id}/turns` answers

```
503 {"error": {"code": "model.runtime_disabled", "retryable": false, ...}}
```

and the turn **is still persisted** as `failed`, bound to its Session, with
`error.code = "model.runtime_disabled"`, an `llm_call` in the usage ledger, and
`failed_calls = 1`. It is never "silently not stored": the operator must be able to
see the attempt in the timeline and count it in usage. Retrying cannot help, so
`retryable` is `false` — retrying is what an operator does after enabling the
runtime.

**Enabled readback** (`GET /api/v1/turns/{turn_id}`): `usage.total_tokens`,
`usage.model`, `usage.provider`, `finish_reason`, `tool_run_ids`,
`cancel_requested_at`. `POST /api/v1/tasks/{task_id}/turns` also returns
`provider` / `model` / `total_tokens` / `finish_reason`. Cancellation writes
`cancel_requested_at` immediately and the runtime decides the terminal state
(`cancelled` turn, `interrupted` task); a settled turn is not re-verdict-ed.

**Provider failure codes** are stable, mapped from the provider's own words:

| Provider condition | Code | Retryable |
| --- | --- | --- |
| Rate limited (HTTP 429 / `RATE_LIMIT`) | `model.provider_rate_limited` | true |
| Request timeout | `model.provider_timeout` | true |
| Quota exhausted | `model.provider_quota_exhausted` | false |
| Missing / invalid credential | `model.provider_credential_missing` | false |
| Unknown model | `model.provider_model_unknown` | false |
| Anything else | `model.provider_turn_failed` | false |

All are HTTP `502`, and each fails the turn and the Session while leaving the
usage ledger with the accounted attempt.

### 15.5 Session creation is permanently absent (Phase 4E)

Decision (2026-12-01): **Sessions are bound by the runtime.** No
`POST /api/v1/workbench/sessions` exists, and none will be added.

The reasons are structural, not stylistic:

- `agent_sessions.case_id` / `task_id` are `NOT NULL` with foreign keys to
  `cases` / `tasks` (migration `0009`), so an "empty Session" would have to hang off
  some Task anyway; it cannot deliver "start a conversation without a task".
- `status` allows only `running|completed|failed|interrupted`. There is no draft
  state, and writing `running` on a Session that is not running would be a lie.
- The id is minted by the turn path (`session-<uuid4hex>`). Pre-seeding it would
  introduce an operator-vs-runtime ownership invariant plus takeover, role
  disagreement and empty-row GC.
- `dsh_sessions` (`0006`) mirrors the runtime's session log by source path, size,
  sha256 and cursor. An empty Session has no log to mirror.

Therefore "new conversation" in the UI means **new Task**
(`POST /api/v1/cases/{case_id}/tasks`), and the Session appears on the first turn
together with its Context Plan. The frontend's `session.create` declaration is
deleted on the frontend side; the backend adds no route for it.

Regression test: `control-plane/tests/test_session_creation_absent.py` asserts

- `GET /api/v1/workbench/sessions` is the only method on that path (`POST` → 405),
- no `*/sessions` route accepts a mutating verb,
- `POST /api/v1/workbench/sessions` with a valid `Idempotency-Key` still refuses,
- the Task creation route exists and `PATCH /api/v1/sessions/{session_id}` is the
  only Session mutation.

### 15.6 Acceptance-test index

Every route and error code below is pinned by a test, so the contract cannot drift
away from the code.

| Route / code | Test |
| --- | --- |
| `POST /challenges/{id}/candidates` (201, idempotent replay) | `tests/test_flag_write_api.py::test_candidate_create_ground_and_reject_round_trip` |
| `POST …/candidates` without `source_fact_id` → 400 `candidate.source_required` | `…::test_a_candidate_without_a_source_fact_is_refused` |
| `POST …/candidates/{cid}/ground` | `internal/workbench/flags_test.go` (`TestGroundCandidateUsesTheSharedVerificationPath`) |
| `POST …/candidates/{cid}/reject` → 409 `candidate.already_decided` | `internal/workbench/flags_test.go` (`TestRejectCandidateBlocksSubmissionAndKeepsItsReason`) |
| `POST …/submissions` (201, real platform verdict, score) | `…::test_a_grounded_candidate_is_submitted_and_the_platform_verdict_is_recorded` |
| `POST …/submissions` ungrounded → 409 `candidate.not_grounded` | `…::test_an_ungrounded_candidate_cannot_be_submitted` |
| `POST …/submissions` duplicate → 409 `submission.duplicate` | `tests/test_flag_write_api.py::test_a_grounded_candidate_is_submitted_and_the_platform_verdict_is_recorded` |
| `candidate.*` / `submission.recorded` events carry `flag_sha256` | `internal/workbench/flags_test.go` (`TestFlagWriteEventsCarryTheHashNotTheLiteral`) |
| Candidate write ordering and verb naming | `internal/workbench/flags_test.go` (`TestFlagWriteOperationsRunInOrderThroughApplyOperations`) |
| `POST /workbench/mcp-tools/{id}/decision` pending → approved | `tests/test_mcp_tools.py::test_discovered_tool_is_pending_until_a_reviewer_approves_it` |
| pending tool call → 409 `mcp_tool.not_approved` | same test |
| `POST /workbench/mcp-tool-calls` executes through core | same test (`summary == "echo:hello"`, run `completed`) |
| reject requires a reason, then `409 mcp_tool.rejected` | `…::test_a_rejected_tool_cannot_execute_and_needs_a_reason` |
| `If-Match` missing / stale / reversal | `…::test_the_decision_is_bound_to_the_schema_by_if_match` |
| schema drift resets to pending | `…::test_a_changed_schema_sends_the_tool_back_to_pending` |
| argument + identity binding | `…::test_arguments_and_tool_identity_are_bound_to_the_approved_schema` |
| `mcp.unreachable` | `…::test_an_unreachable_peer_is_a_stable_code_not_a_hang` |
| `mcp.protocol_incompatible` | `…::test_an_incompatible_protocol_is_reported_as_such` |
| both MCP mutations require `Idempotency-Key` | `…::test_both_mcp_mutations_require_an_idempotency_key` |
| approval and rejection are audited globally (`GET /audit/global`, chain verifies, append-only) | `…::test_a_decision_is_recorded_in_the_global_audit_chain` |
| core MCP client error taxonomy | `internal/mcp/client_test.go` (7 tests) |
| second process cannot run a leased report | `tests/test_report_leases.py::test_a_live_lease_blocks_a_second_process_and_survives_its_start` |
| expired lease taken over once, stale owner gets `report.lease_lost` | `…::test_an_expired_lease_is_taken_over_once_and_recorded` |
| claim is one conditional write | `…::test_the_claim_is_a_conditional_write_not_a_read_then_write` |
| `_complete` on a foreign lease → `report.lease_lost` | `…::test_completing_a_report_another_process_owns_is_refused` |
| `report.lease_taken_over|reclaimed` also lands in the case audit chain | `…::test_an_expired_lease_is_taken_over_once_and_recorded` |
| `503 model.runtime_disabled` + turn persisted failed | `tests/test_model_runtime_contract.py::test_a_disabled_runtime_refuses_the_turn_but_still_records_it` |
| enabled readback: usage/model/finish_reason/tool_run_ids | `…::test_an_enabled_runtime_reads_back_usage_model_and_finish_reason` |
| provider timeout / 429 / quota codes | `…::test_a_provider_failure_has_a_stable_code_and_retry_hint` |
| `POST /workbench/sessions` does not exist | `tests/test_session_creation_absent.py` (3 tests) |
| migrations 0027/0028/0029 apply and roll back | `tests/test_migrations.py::test_latest_migrations_roll_back_and_reapply` |

## 16. Phase 5 dual graph and configuration health

### 16.1 Dual-graph projection (ADR-0031)

Core is the only writer of graph facts. The BFF exposes a read-only projection:

- `GET /api/v1/workbench/graph?challenge_id=<id>&environment=<production|test>`
  returns `{ challenge_id, environment, revision, nodes, edges, assets, anchors }`.
  `revision` is a sha256 over the projected nodes, edges, assets and anchors. The
  route reads core through `cobble wb-graph`; an unknown challenge or a challenge
  in another environment is `404 graph.challenge_not_found`.
- `POST /api/v1/workbench/hints` with `{ challenge_id, content, author? }`
  (requires `Idempotency-Key`, returns `201`) appends exactly one hint in core.
  This is the graph API's only write and it creates no edge.
- Node kinds are existing entities: `goal` from `workbench_challenges`,
  `intent` from core `intents`, `fact` from core `facts`, `hint` from `hints`,
  `finding` from `flag_candidates`. A read-only view `v_graph_nodes` projects
  them.
- Edges live in `graph_edges` with direction upstream → downstream and relations
  `spawns`, `derived_from`, `yields`, `proves`, `supports`, `contradicts`,
  `depends_on`. Core validates the relation endpoint matrix, node existence and
  no self-loop at write time. `evidence_edges` is a different axis and is not
  merged.
- The BFF `task_intents` table is an execution log, **not** a graph source.
- The core CLI also exposes `cobble graph export --challenge <id> --format json`
  and `cobble graph hint-add --challenge <id> --content <text>`.

Tests: `internal/blackboard/graph_test.go`, `control-plane/tests/test_workbench_graph.py`,
and `internal/state/orchestrator_test.go::TestHintsAndGraphContextAreInjectedIntoReasonPrompt`.

### 16.2 Configuration health and probe echo

- `ModelProfileResponse` and `McpServerResponse` now include `status`
  (`unknown|healthy|degraded|failing`), `last_error`, `checked_at` and
  `latency_ms`, read from the latest `configuration_health_checks` row.
- `GET /api/v1/workbench/model-profiles/{id}/health` and
  `GET /api/v1/workbench/mcp-servers/{id}/health` return the same four-state
  health document.
- `POST /api/v1/workbench/model-profiles/{id}/test` returns `details` with
  `latency_ms`, `reply`, `model`, `models` and `effective` (`model`,
  `max_tokens`, `reasoning_effort`).

### 16.3 ModelProfile P1 fields

- Migration `0030` adds `is_default` to `configuration_resources` with a partial
  unique index per environment for `kind='model_profile'`. Setting a new default
  clears the previous one; deleting or clearing the last default is refused with
  `configuration.in_use` / `model.default_required`.
- `ModelProfileCreate/Update/Response` additionally carry `format`
  (`openai|anthropic|openai-responses`), `thinking_type`
  (`disabled|enabled`), `rate_per_second`, `is_default`, and health
  `cooldown_until`.
- `GET /api/v1/workbench/model-profiles/{id}/models` is the discovery read used
  by the Models page; a probe/test returns latency, reply and effective params.
- Phase 5 also exposes plan-shaped aliases: `GET /api/v1/models/discover`
  (`profile_id` or bounded `base_url` + `provider` + `api_key`),
  `GET /api/v1/models/{id}/models`, `GET /api/v1/models/{id}/health` and
  `POST /api/v1/models/{id}/test`.

## 17. Phase 5 backend implementation delta (2A–2E)

> Implementation date: 2026-12-18. This section appends the backend delta that
> closes the remaining Phase 5 gaps. Core remains the only writer of graph
> facts and the only owner of Challenge state (ADR-0029/0031/0033); the BFF
> projects core responses verbatim and never authors graph rows.

### 17.1 Generic graph asset and anchor extraction (2A)

Core automatically derives challenge-scoped assets from persisted tool
results, artifact metadata and fact/evidence text. The BFF and worker never
write `challenge_assets` or `asset_anchors` directly.

- Asset kinds and program-computed identities (`UNIQUE(challenge_id, kind,
  identity_key)`; identities are never accepted from an agent/model):
  - `file` / `binary`: `sha256:<64 hex>` from the artifact's existing hash.
    A binary needs executable/container magic (ELF/PE/Mach-O) recorded in the
    artifact metadata; unknown bytes remain a plain `file`.
  - `endpoint`: normalized `scheme://host[:port]/path` (lower-case scheme/host,
    default ports dropped, path kept, query and fragment dropped).
  - `service`: `host:port/proto` from explicit `service=<host>:<port>/<proto>`
    markers or structured metadata (`services`); protocols are a fixed
    allowlist.
  - `credential`: `credential:<kind>/<account>`; payload stores only `kind`,
    `account`, optional `ref` and `mask`. Secret-bearing keys (`secret`,
    `value`, `password`, `token`, `api_key`) are ignored and a credential value
    is never stored, logged, emitted or returned. Credentials come from
    explicit `credential(kind=...,account=...,ref=...,mask=...)` markers or
    structured metadata only.
- Existing `UpsertAsset` semantics are preserved and tightened: repeated
  upserts keep one row, update `last_seen`, overwrite the label only when the
  new label is non-empty, and merge payload objects recursively with array
  unions (for example `tags`). Assets are strictly per challenge; the same
  hash or URL in two challenges yields two rows.
- Automatic anchors validate the node through the same `nodeExists` scope check
  (including `challenge_id`/external-id scope) before writing. Extraction is
  transactional: an invalid anchor or payload leaves no partial asset/anchor.
- Core entry points: `ExtractFactGraphAssets` (called after
  `Executor.recordFact`), `ExtractArtifactGraphAssets` and the existing
  `LinkFactToArtifacts` flow. Extraction failures are logged and never block
  intent completion; `evidence_edges` remains a separate axis and is not
  merged into `graph_edges`.

Tests: `internal/blackboard/graph_extract_test.go`
(`TestGraphExtractFactAssetsDeduplicatesAndMergesPayload`,
`TestGraphExtractIsolatesChallengesAndArtifacts`,
`TestGraphAnchorRejectsMissingNodeWithoutPartialWrite`,
`TestGraphExtractParsersAreConservativeOnBadInput`).

### 17.2 Explicit challenge reopen (2B)

A solved challenge can only return to `active` through the explicit feedback
path; ordinary `MarkChallenge` still rejects `solved -> active`.

- Core: `Blackboard.ReopenChallenge(challengeID, reason, source)` (and the
  workbench write protocol operation `challenge.reopen`) requires a non-empty
  reason and appends one fact with `source = reopen:<source>` whose content
  names the source, UTC time and reason. It then moves the runtime challenge
  (when mapped) and the Workbench challenge projection to `active`, bumping the
  Workbench revision. Old candidates, submissions and facts are never edited
  or deleted.
- Repeat calls while already `active` are idempotent: they return the existing
  reopen feedback fact with `reopened = false` and append no duplicate fact.
- BFF route: `POST /api/v1/workbench/challenges/{challenge_id}/reopen`
  - requires `Idempotency-Key` (standard mutation middleware) and `If-Match:
    <revision>` (`400 resource.if_match_required` / `resource.if_match_invalid`);
  - body `{ "reason": string(1..2000), "source"?: string(1..128, default
    "operator") }` with `extra="forbid"`;
  - returns `{ challenge: ChallengeResponse, reopened: bool,
    feedback_fact_id: int, feedback_fact_source: string,
    feedback_fact_content: string }`;
  - the feedback fact is readable from `GET /api/v1/workbench/graph` as a
    `fact` node.
- Stable error codes:
  - `404 challenge.not_found` — unknown challenge;
  - `409 challenge.not_solved` — challenge is not solved and has no reopen
    feedback fact;
  - `409 challenge.archived` — archived challenges cannot be reopened;
  - `409 resource.revision_conflict` — stale `If-Match`;
  - `400 challenge.reopen_reason_required` / `challenge.reopen_source_invalid`
    — invalid input (also enforced by the request schema).

Tests: `internal/blackboard/reopen_test.go`
(`TestReopenRequiresReasonAndKeepsMarkChallengeStrict`,
`TestReopenAppendsFeedbackFactAndIsIdempotent`,
`TestReopenRejectsArchivedUnknownAndPlainActive`,
`TestReopenWorksForRuntimeOnlyChallenge`),
`control-plane/tests/test_phase5_reopen.py`
(`test_reopen_requires_if_match_feedback_reason_and_makes_fact_readable`,
`test_reopen_rejects_archived_unknown_and_stale_revision`).

### 17.3 Graph read pagination (2C)

- `GET /api/v1/workbench/graph?challenge_id=<id>&environment=<production|test>&limit=<1..500>&cursor=<opaque>`
  keeps the no-parameter response backward compatible. With `limit`, each
  collection (`nodes`, `edges`, `assets`, `anchors`) is paged independently;
  concatenating pages in cursor order reproduces the unpaginated projection.
- Response adds `next_cursor` (null on the last page) and `has_more`.
  `revision` remains `sha256:` over the **whole** projection (not a page), so
  all pages in one revision share the same value. Ordering is stable: nodes by
  `(kind, node_id)` (numeric-aware ids), edges and assets by id, anchors by
  `(asset_id, node_kind, node_id)`.
- A cursor is bound to the challenge and full revision. Malformed cursors are
  `400 graph.invalid_cursor`; a cursor issued for another revision is
  `409 graph.cursor_stale`; the BFF validates `limit` in `1..500` (`422`).
  Core CLI equivalents: `cobble wb-graph --limit/--cursor` and
  `cobble graph export --limit/--cursor`.
- Environment filtering and `404 graph.challenge_not_found` semantics are
  unchanged; reads write nothing.

Tests: `internal/blackboard/graph_test.go`
(`TestGraphPaginationIsStableAndCoversFullSnapshot`,
`TestGraphLimitOnePagingBoundary`),
`control-plane/tests/test_phase5_graph_paging.py`
(`test_graph_limit_and_cursor_reassemble_the_full_snapshot`,
`test_graph_paging_rejects_bad_and_stale_cursors_and_limit`).

### 17.4 Model format mapping and layered resolution (2D)

**Format mapping.** `ModelProfile.format` is resolved once into an explicit
model document and transport mapping by
`components/model_resolution.py::resolve_profile`. Both execution paths consume
that resolved shape:

| format | DSH provider alias / api | DSH provider env | Core gateway path / auth |
| --- | --- | --- | --- |
| `openai` | `cobble-openai` / `openai-completions` | `COBBLE_MODEL_BASE_URL`, `COBBLE_MODEL_API_KEY` | `/chat/completions`, `Authorization: Bearer` |
| `anthropic` | `cobble-anthropic` / `anthropic-messages` | same | `/messages`, `x-api-key` + `anthropic-version: 2023-06-01` |
| `openai-responses` | `cobble-openai-responses` / `openai-responses` | same | `/responses`, `Authorization: Bearer` |

- Reporter execution (`DshReporterRunner`) passes `provider`, `model`,
  `reasoning_effort`, `max_tokens`, `api_format`, `base_url`, `api_key`, env
  and timeouts explicitly into `DshRuntimeConfig`; it no longer derives them
  from harness defaults per field. `thinking_type=disabled` forces
  `reasoning_effort=null` on the wire. The shipped DSH patches provide the
  three format provider aliases.
- Model probes (`ModelProfileProbe`) choose endpoint, headers, request body
  and response parsing from `format`, not the provider label.
- Core gateway reads `COBBLE_MODEL_FORMAT` (`openai` default; `start.sh`
  exports the default) and implements the same three formats for request,
  headers, non-stream JSON and SSE parsing. Unknown formats fail in
  `Config.Validate` with `gateway: unsupported model format`; there is no
  silent fallback to another provider shape.
- **Known integration boundary:** the core gateway is a separate `cobble run`
  process configured through env, not spawned by the BFF. The resolution API
  exposes the `mapping` block for operators/frontends; automatic injection of
  BFF ModelProfile config into an already-running core process is not part of
  this phase (historic Phase 5 backend status, archived per
  `docs/migration/2026-12-docs-cleanup/README.md`; current status in
  `docs/prtseek-replication/status/phase-5.md`).

**Layered resolution.** Precedence is
`session override > task override > Agent > project default > global default`.
Each task/session layer stores only the fields it overrides; absent fields fall
back to the next layer. Profile references (`model_profile_id`) and field
overrides are resolved once per execution (report generation uses the
resolved model supplied by `ReportService`).

- Migration `0031_model_scope_overrides` adds `model_scope_overrides
  (scope_type IN ('session','task'), scope_id, overrides_json, created_at,
  updated_at)` with `PRAGMA user_version = 31`; the `.down.sql` drops the table
  and restores `user_version = 30`. Rollback/reapply is covered by
  `tests/test_migrations.py`.
- `GET /api/v1/workbench/model-resolution` (query: optional `environment`,
  `project_id`, `task_id`, `session_id`, `agent_profile_id`) returns one
  resolved document:
  `{ environment, project_id, task_id, session_id, agent_profile_id,
  profile_id, profile_source, effective, source, mapping, layers }`.
  `effective` contains the resolved model fields (never `api_key`); `source`
  maps each field to `session_override | task_override | agent_override |
  agent_profile | project_default | global_default` (profile base fields use
  the profile source layer); `mapping` is the format transport table above.
- `PUT /api/v1/workbench/tasks/{task_id}/model-override` and
  `PUT /api/v1/workbench/sessions/{session_id}/model-override` replace that
  layer's partial document. Body is `ModelOverrideRequest` (`extra="forbid"`,
  all fields optional, at least one required): `model_profile_id`, `provider`,
  `format`, `base_url`, `model`, `context_window`, `max_tokens`,
  `reasoning_effort`, `thinking_type`, `request_timeout_seconds`,
  `idle_timeout_seconds`, `max_retries`, `rate_limit_per_minute`,
  `rate_per_second`, `proxy`. Secrets are not accepted in overrides.
  `DELETE` on the same paths clears the layer (`204`, idempotent).
- Stable resolution error codes: `404 model.default_missing` (no selected
  profile and no global default), `404 model.project_default_missing`,
  `model.global_default_missing`, `model.agent_model_missing`,
  `model.override_model_missing`, `404 model.agent_profile_missing`, `409
  model.profile_disabled`, `409 model.agent_profile_disabled`, `400
  model.profile_invalid`, `model.provider_required`, `model.base_url_required`,
  `model.model_required`, `model.format_unsupported`,
  `model.thinking_type_invalid`, `model.environment_mismatch`,
  `model.resolution_scope_mismatch`, `404 model.override_not_found`, `400
  model.override_empty`.
- Existing `is_default` uniqueness and delete/default protection are unchanged;
  old `projects.default_model_id` semantics feed the new project layer.

Tests: `internal/gateway/formats_test.go`
(`TestGatewayRejectsUnsupportedFormat`,
`TestGatewayAnthropicFormatRequestAndResponse`,
`TestGatewayOpenAIResponsesFormatRequestAndResponse`,
`TestGatewayAnthropicAndResponsesStreaming`),
`control-plane/tests/test_phase5_model_resolution.py`
(`test_reporter_receives_explicit_resolved_fields_after_profile_update`,
`test_resolution_rejects_unknown_format_and_maps_transport`,
`test_probe_uses_format_not_provider_name_for_wire_shape`),
`control-plane/tests/test_phase5_model_resolution_api.py`
(`test_four_layer_precedence_and_per_field_fallback`,
`test_resolution_stable_errors_and_override_validation`).

### 17.5 Tool Schema metadata (2D)

`GET /api/v1/tool-definitions` now returns `input_schema` for both sources in
addition to the existing metadata:

- native actions: JSON Schema generated from the resolved Pydantic
  `arguments_model` (properties, types, defaults, enums and required fields);
- discovered MCP tools: the stored `input_schema` JSON verbatim.

The response stays metadata-only (no credential values, no execution
authority). A frontend can render a JSON Schema to parameter table from this
field without any new execution path.

Test: `control-plane/tests/test_tool_definitions_api.py::test_tool_definitions_expose_json_schema_for_schema_to_table_rendering`.

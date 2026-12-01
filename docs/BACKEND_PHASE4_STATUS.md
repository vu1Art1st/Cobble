# Backend Phase 4 status

Scope: `var/prompts/phase4-backend.md` (Phase 4 slices 3A–3E), branch
`codex/backend-phase4`, baseline Phase 3 merge `9c7ade8`.

Every row separates **implemented** (what this branch does, verified by a named
test) from **target** (what the task book asked for). A row that is only partly
achieved says so, including the part that is not.

## 1. Summary

| Slice | Target | Implemented | Evidence |
| --- | --- | --- | --- |
| 3A | Flag write path in core + BFF, reusing core's verification | **Done** | 5 routes; 12 Go tests; 8 pytest |
| 3B | MCP `pending → approved`, execute for real, stable codes | **Done** | 4 routes (3 workbench + `GET /audit/global`); migrations `0028`/`0029`; 7 Go tests in `internal/mcp`; 9 pytest |
| 3C | Cross-process report lease | **Done** | migration `0027`, 4 pytest (incl. the audit entry a takeover must leave) |
| 3D | Runtime enable path + degradation contract | **Done except live external provider acceptance** | `start.sh check` line; 6 pytest |
| 3E | Session creation permanently absent | **Done** | 3 pytest + contract §15.5 |

Gates: see §6 — every one of them is green, including the two static gates the task
book lists (`mypy --strict`, `ruff`) and the three live checks. Commits, in order:
3A `7dea512`, 3C `fc827f2`, 3B `ed5c4fd`, docs `ab7f608`, 3D `52cd02a`, the audit
chain `173cb26`, plus three repairs of debt that predates this branch
(`a42c8ed` gofmt, `388deff` ruff, `0e00f8a` mypy + a real bug it found).

## 2. 3A — CandidateFlag write path

Implemented:

- Core owns the write path: `internal/workbench/flags.go` adds `GetCandidate`,
  `CreateCandidate`, `RecordGrounding`, `RejectCandidate`, `CreateSubmission`;
  `cmd/cobble` exposes `wb-candidate-create|ground|reject` and
  `wb-submission-create`.
- Grounding **reuses** `internal/state/flag_verification.go`
  (`GroundStoredCandidate` → `verifyCandidateEvidence`), so the BFF has no second
  implementation. Modes `off|fallback|strict`; verdicts `grounded_direct`,
  `verified_replay`, `grounded_literal`, `rejected`, `accepted`.
- `source_fact_id > 0` is the provenance gate and doubles as the round machine's
  evidence fact id.
- BFF: 5 routes (§15.1), `candidate.*` / `submission.recorded` events carrying
  `flag_sha256` only, typed 404/409/503 codes.
- A submission returns the platform's own verdict (`accepted` / `rejected` /
  error) and records the score the platform reported; duplicates are refused
  before the platform is asked twice.

Not claimed: multi-flag platforms (one flag per challenge) and partial-credit
scoring are still outside the model.

## 3. 3B — MCP tools

Implemented:

- Migration `0028` drops the hard-coded `CHECK (execution_allowed = 0)` that made
  the status column decorative, and enforces the coherence rule instead.
- Approval is bound to `schema_sha256` through an `If-Match` token; schema drift
  resets to `pending` and clears the approver. Repeating a decision is idempotent;
  reversing it is a conflict; a rejection requires a reason.
- Execution runs through core (`internal/mcp/client.go` → `cobble mcp-call`) as a
  first-class tool run: persisted, audited, evidence-bearing, with the reviewed
  schema hash recorded in the run facts.
- Typed failures for unreachable peer, unsupported protocol revision, timeout,
  oversized response and tool error; the discovery probe and the execution client
  share one supported-revision set (`2025-06-18`, `2025-03-26`, `2024-11-05`), so a
  server cannot pass discovery and then fail execution on a version mismatch.
- A decision leaves two records: `mcp_tool.approved|rejected` on the stream, and an
  entry in a new **global audit chain** (migration `0029`). The case chain could
  not hold it — `audit_events.case_id` is NOT NULL — so the global chain is the
  same append-only hash construction over the constant scope `global`, with its own
  verification and `GET /api/v1/audit/global` to read it back. Keeping the two
  constructions separate is deliberate: folding `scope` into the case material
  would invalidate every stored case chain.

Not claimed:

- Only `stdio` transport executes (`mcp_tool.transport_unsupported` for `http`/
  `sse`). Discovery still probes all three.
- Approval is per (server, tool, schema hash), not per argument shape: the reviewed
  JSON Schema subset is validated (type/required/enum/length/extra keys), and a
  schema using `$ref`/`oneOf`/`anyOf`/`allOf` is refused rather than assumed safe.

## 4. 3C — Report lease

Implemented: `report_leases` (migration `0027`), one conditional
`INSERT … ON CONFLICT DO UPDATE … WHERE expires_at <= ?` whose `rowcount` is the
decision, TTL `2 × timeout + 120s` (floor 300s), renewal, release-on-completion,
`start()` reconciliation for expired leases **and** for `running` reports with no
lease row, `report.lease_taken_over|reclaimed|lost` events, an audit-chain entry
for every takeover and reclaim (`kind` = the event type, `actor` =
`report_service:<holder>`, `displaced_attempt` + `reason` in the payload), and
`409 report.lease_lost` for a stale owner.

Not claimed: the lease is advisory against cooperating processes. A process that
ignores `report_leases` entirely can still write a report revision; there is no
database-level enforcement of single ownership.

## 5. 3D — Model runtime

Implemented:

- Enable path documented (§15.4) with all three conditions, and an
  `./start.sh check` line that reports `未启用` / missing paths / unreachable mock
  provider / `就绪`, as a WARN, never a FAIL.
- Degradation contract pinned by test: `503 model.runtime_disabled`,
  `retryable: false`, **turn persisted failed with its Session binding**, usage
  ledger records the failed call.
- Enabled readback: `usage.total_tokens`, `usage.model`, `usage.provider`,
  `finish_reason`, `tool_run_ids`, `cancel_requested_at` (the model and provider
  are now part of the stored usage object; before this slice the usage JSON carried
  tokens only).
- Provider failures classified into stable codes with a retry hint
  (`model.provider_rate_limited` / `_timeout` / `_quota_exhausted` /
  `_credential_missing` / `_model_unknown` / `model.provider_turn_failed`).

Not achieved (honest gaps):

- **Live external provider acceptance (task §3D.4) is not done.** This environment
  has no external model credentials and no egress, so "one real inference, one
  timeout, one 429 against a real provider" was not executed. What *is* covered is
  the mapping from the provider's own error words to the stable codes above, driven
  through the real adapter projection with a fake harness. To close it: set
  `harness.enabled=true`, `harness.mode=agent`, point `harness.provider`/`model` at
  a keyed route, export its `apiKeyEnv`, then run
  `harness/scripts/python-sdk-smoke.py` (inference) plus a 429 and a timeout
  injection at the provider, and confirm the codes in §15.4.

## 6. Gates (task §6)

Run on this branch, in this order, all green unless noted:

| # | Command | Result |
| --- | --- | --- |
| 1 | `tools/bin/gofmt -l cmd internal` | clean. Two files were already unformatted on `main` (`internal/selfheal/config.go`, `internal/tools/manifest_test.go`); they are fixed in a separate whitespace-only commit `a42c8ed` so the gate is genuinely clean instead of conditionally clean |
| 2 | `./start.sh build` (bash, zsh) | exit 0 |
| 3 | `tools/bin/go vet ./...` | exit 0 |
| 4 | `tools/bin/go test -count=1 ./...` | all packages ok |
| 5 | `tools/bin/python -m compileall -q worker` | exit 0 |
| 6 | `cd control-plane && .venv/bin/python -m pytest -q` | **351 passed** (Phase 3 baseline was 321; no test was removed or weakened) |
| 6a | `cd control-plane && .venv/bin/mypy --strict src` | `Success: no issues found in 157 source files` |
| 6b | `cd control-plane && .venv/bin/ruff check .` | `All checks passed!` — the 44 findings that already existed on `main` are cleared in `388deff` (mechanical, no logic change) |
| 6c | `cd control-plane && .venv/bin/ruff format --check .` | `212 files already formatted` |
| 7 | `tools/cobble-toolcheck` (bash, zsh) | `toolcheck: OK` |
| 7a | `./start.sh workbench --no-build` then `GET /api/v1/tasks/{id}` | `can_pause/can_resume/can_cancel/can_retry` present (live) |
| 7b | `POST /api/v1/tasks/{id}/turns` with the runtime disabled (live) | `503 model.runtime_disabled`, `retryable:false`; `GET /tasks/{id}/turns` returns one `failed` turn bound to `session-…` |
| 7c | `POST /api/v1/workbench/sessions` (live) | `405 http.request_failed` — the route does not exist |
| 8 | `scripts/m0_test.sh` … `m6_harness_test.sh` | `M*_OK` (fixture-dependent cases skip with a reason) |
| 9 | `cd frontend && pnpm run build` | `frontend/dist/` produced (reference only; no frontend source touched) |
| 10 | `GET /api/v1/health` on a running control plane | `{"status":"ok","service":"cobble"}` |
| 11 | `python3 -m json.tool benchmarks/harness_cases.json` | valid |
| 12 | `scripts/mock_e2e.py 18080` + `./start.sh --no-build check` | `platform check ok` + `检查通过` |
| 13 | `./start.sh workbench --no-build` + `curl 127.0.0.1:8765/`, then `stop` | `HTTP=200`, port released |

## 7. Phase 3 leftovers: discharged, carried, or handed over

Task §7.2 asks for `docs/BACKEND_PHASE3_STATUS.md`'s open items to be closed one
by one or handed over. Each item, with the disposition:

| Phase 3 item | Disposition |
| --- | --- |
| 3C.1 `POST /sessions` (explicit Session creation) | **Closed as a decision**: permanently absent (§15.5), regression test `tests/test_session_creation_absent.py` |
| 3C.2 CandidateFlag create/ground/reject, Submission create | **Closed**: implemented in 3A on core's verification path (§15.1), 5 routes, 12 Go + 8 pytest |
| 3C.3 Settings read/write/version/audit | Already closed in Phase 3C; unchanged here |
| 3C.5 Idempotency and revision coverage over the new writes | **Closed for Phase 4**: both new MCP routes join `NATIVE_FACT_MUTATIONS` and are pinned by `test_both_mcp_mutations_require_an_idempotency_key`; the decision route additionally requires `If-Match` (`mcp_tool.if_match_required`); the flag writes are pinned by `test_a_missing_idempotency_key_is_refused_on_the_flag_write_path` |
| 3B.1 Drop `secret_json` from both tables | **Carried over.** `restore_plaintext_secrets()` is the documented down path of migration `0023`, so dropping the column removes the rollback target. It needs a release-cycle decision, not a code change on this branch. Owner: whoever plans the next breaking migration. |
| 3B.2 Deregister secret owner references when a configuration is deleted | **Closed** (already present): `ConfigurationService.delete` calls `_release_secret_references` after the delete and publishes `config.secret_ref_removed`, which `tests/test_workbench_event_coverage.py` asserts |
| 3D DTO/error-code gaps from real frontend integration | **Still open, handed to frontend Phase 4**: this branch touches no frontend source; gaps appear when the frontend runs against the BFF |
| 3D legacy `/cases` and `/tasks` mutations outside the unified idempotency middleware; no `Deprecation`/`Sunset` published | **Closed in Phase 3D/4**: the middleware classifies legacy routes and every response carries `Deprecation`/`Sunset` (contract §14.2), with a test that every classified route is actually served |

## 8. Known open items

- ~~`gofmt` drift~~ **closed**: `a42c8ed` reformats the two files that were
  already unformatted on `main` (whitespace only), so `tools/bin/gofmt -l cmd
  internal` is now empty rather than empty-except-two
- Live external provider acceptance for 3D (see §5).
- `frontend/` still declares `session.create` as blocked; deleting that declaration
  is frontend work (Phase 4 frontend), and the backend deliberately adds no route
  for it (§15.5).

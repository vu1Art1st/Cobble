# Harness Optimization P0-P5

Date: 2026-10-23
Status: implemented

This rollout keeps Cobble's safety boundary while restoring model-driven
analysis. The executor validates structure; the model decides whether returned
evidence is useful and how to change filters, fields, scripts, or hypotheses.

## P0: script runtime

- `python_script` receives `PATH=<repo>/tools/bin:$PATH`.
- `COBBLE_TOOL_ROOT` points at the bundled tools directory.
- `worker/runtime/cobble_runtime.py` provides `tool_path()` and `tool_argv()`.
- `COBBLE_TOOL_PATH_INJECT=0` disables PATH injection for rollback testing.

## P1: canonical contracts

- `tshark` accepts structured params only: `path`, `mode`, `display_filter`,
  `fields`, `frame_range`, `dest`, `limit`.
- `unzip` and `seven_zip` require `archive` and `action`.
- `python_script` requires `code`.
- Raw `args` and legacy aliases are rejected when
  `COBBLE_HARNESS_CANONICAL=1` (default).
- Tool schemas, Go preflight, and Python builders now share the same surface.

## P2: evidence and diagnostics

Tool results include:

- `status`: `ok`, `empty_output`, or `tool_error`
- `diagnostics.stderr_tail`
- `truncated`
- tshark fields: `columns`, `row_count`, `field_count`, `sample_rows`

`empty_output` is operational information, not a semantic verdict. The model
can inspect `sample_rows`, raw artifact paths, and `read_evidence` slices, then
optimize the next structured request.

## P3: model loop

- Plan JSON parse failures trigger one compact JSON repair model call when
  `COBBLE_HARNESS_PARSE_RETRY=1`.
- Gateway truncation (`finish_reason=length`) enters the same repair path
  instead of consuming the challenge as a terminal model error.
- The repair call preserves the original request, includes the parse error and
  response prefix, and is committed to budget/audit.
- `COBBLE_HARNESS_PARSE_RETRY=0` restores the previous one-shot behavior.
- Tool facts include result status so the planner can distinguish schema,
  execution, empty-output, and semantic-insufficiency cases.

## P4: benchmark

- `benchmarks/harness_cases.json` defines six generic categories: pcap,
  archive, logs, crypto, binary, mixed.
- `scripts/harness_bench.py` records direct wall time and harness model/tool
  metrics per case.
- Missing fixtures are recorded as skipped rather than silently passing.

## P5: rollout

Use:

```bash
scripts/harness_rollout.sh canary
scripts/harness_rollout.sh active
scripts/harness_rollout.sh rollback
```

`canary` and `active` enable the optimized contracts. `rollback` disables
canonical validation, parse repair, and PATH injection, then runs the retained
compatibility path. All commands must run on the remote development host.

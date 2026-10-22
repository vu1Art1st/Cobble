# Cobble

CTF agent: Go control plane + one-shot Python workers, for a 1 vCPU / 1 GB
contest box. See `Agent_Dev_Plan.md` for the full design.

## Milestones

### M0 骨架与封印 — done

- [x] Go module + SQLite blackboard (intents with claim/requeue/finish)
- [x] `runWorker`: `exec.CommandContext` + self-shim `RLIMIT_AS`/`RLIMIT_CPU`
      + process-group kill + stdout/stderr truncation
- [x] Python one-shot JSON-RPC worker (`worker/main.py`)
- [x] `state.json` heartbeat + `slog` JSON logs

### M1 平台接入与登录态 — done

- [x] Platform HTTP client: login / list / detail / submit flag / attachment
- [x] Form-encoded POST, `err`-first semantics, uid/sig cookies, ObjectId
- [x] Error classification: network (408/429/5xx backoff), auth (no retry),
      business (semantic routing)
- [x] Cookie persistence + 2-day TTL, bounded re-login (max 3, no loops)
- [x] Attachment streaming + same-origin/whitelist + symlink-escape guard

### M2 模型网关与意图生成 — done

- [x] `deepseek-v4.1-flash` thin client: JSON mode, 75s timeout, retry+jitter
- [x] Token budgets: total + per-challenge; exhaustion abandons with reason
- [x] Strict model-output JSON schema (verdicts + planned intents)
- [x] Bootstrap: one model call for all 4 challenges → intents/facts/verdicts
- [x] Reason: fact folding (12 KB cap) → new intents / solved / abandon
- [x] Round clock: 90 min, T-5min wrap-up, hard `expired` boundary
- [x] Skill selection by tags + summary injection within manifest budget

## M0 status

- [x] Go module + SQLite blackboard (intents with claim/requeue/finish)
- [x] `runWorker`: `exec.CommandContext` + self-shim `RLIMIT_AS`/`RLIMIT_CPU`
      + process-group kill + stdout/stderr truncation
- [x] Python one-shot JSON-RPC worker (`worker/main.py`)
- [x] `state.json` heartbeat + `slog` JSON logs

## Run (native, default)

```bash
# Build once
go build -trimpath -ldflags="-s -w" -o bin/cobble ./cmd/cobble

# Daemon: one `run` = one round; crashes restart with backoff,
# stale heartbeats are force-killed and restarted.
export COBBLE_PLATFORM_URL=...  COBBLE_UID=...  COBBLE_PASSWORD=...
export COBBLE_MODEL_API_KEY=...  COBBLE_TOKEN_BUDGET=100000
deploy/run-native.sh
```

Production systemd unit: `deploy/cobble.service` (Restart=always,
WatchdogSec, memory/pids ceilings). Docker packaging is kept as an optional
isolation layer in `deploy/Dockerfile` + `deploy/run.sh`.

## Build & test

```bash
go build ./...
go test ./...
./scripts/m0_test.sh
```

## Usage

```bash
cobble -db cobble.db add echo '{"hello":"world"}'
cobble -db cobble.db -once
cobble -db cobble.db ls
```

Worker kinds for M0 smoke tests: `echo`, `ping`, `oom` (memory-seal probe),
`boom` (CPU-spin probe for the timeout path).
# Cobble

CTF agent: Go control plane + one-shot Python workers, for a 1 vCPU / 1 GB
contest box. See `Agent_Dev_Plan.md` for the full design.

## M0 status

- [x] Go module + SQLite blackboard (intents with claim/requeue/finish)
- [x] `runWorker`: `exec.CommandContext` + self-shim `RLIMIT_AS`/`RLIMIT_CPU`
      + process-group kill + stdout/stderr truncation
- [x] Python one-shot JSON-RPC worker (`worker/main.py`)
- [x] `state.json` heartbeat + `slog` JSON logs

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
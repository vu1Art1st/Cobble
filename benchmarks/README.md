# Harness Benchmark Cases

`harness_cases.json` is the repository's fixed case list used by
`scripts/harness_bench.py`. Extend it with one case per benchmark category
when adding new fixtures. Each case selects a challenge from SQLite by
`challenge_id` or `title_like`, then reports solve rate, evidence latency,
accepted-flag latency, token cost, duplicate action rate, no-yield streaks,
and P50/P95 model/tool call times.

`direct_command` is an optional baseline. `fixture_candidates` makes a case
skip explicitly when the local fixture is absent. Put reusable fixtures under
`benchmarks/fixtures/`; they are not required for harness-only measurements.

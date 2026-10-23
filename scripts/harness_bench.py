#!/usr/bin/env python3
"""Generic harness optimization benchmark.

The runner measures two independent things:
  * direct path wall time for a declared command, when the fixture exists;
  * harness cost from SQLite and model audit logs for the matching challenge.

It is intentionally category-based, not challenge-specific. Cases may be
skipped when their fixtures are absent; skipped cases are recorded explicitly.
"""

from __future__ import annotations

import argparse
import json
import shlex
import sqlite3
import subprocess
import time
from pathlib import Path
from typing import Any


def percentile(values: list[int | float], p: float) -> float | None:
    if not values:
        return None
    ordered = sorted(float(value) for value in values)
    if len(ordered) == 1:
        return ordered[0]
    position = (len(ordered) - 1) * p
    lower = int(position)
    upper = min(lower + 1, len(ordered) - 1)
    fraction = position - lower
    return ordered[lower] + (ordered[upper] - ordered[lower]) * fraction


def load_cases(path: Path) -> list[dict[str, Any]]:
    data = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(data, list):
        raise ValueError("cases file must contain a JSON array")
    return data


def harness_metrics(db: Path, case: dict[str, Any]) -> dict[str, Any]:
    if not db.is_file():
        return {"available": False}
    challenge_id = case.get("challenge_id", "")
    title_like = case.get("title_like", "")
    with sqlite3.connect(db) as conn:
        conn.row_factory = sqlite3.Row
        params: tuple[Any, ...]
        where = "1=1"
        if challenge_id:
            where += " and challenge_id=?"
            params = (challenge_id,)
        elif title_like:
            row = conn.execute("select pid from challenges where title like ? limit 1", (f"%{title_like}%",)).fetchone()
            if not row:
                return {"available": True, "challenge_id": "", "matched": False}
            challenge_id = row["pid"]
            where += " and challenge_id=?"
            params = (challenge_id,)
        else:
            params = ()
        model = conn.execute(
            f"select count(*) calls, coalesce(sum(duration_ms),0) ms, coalesce(sum(total_tokens),0) tokens from model_calls where {where}",
            params,
        ).fetchone()
        tools = conn.execute(
            f"select count(*) calls, coalesce(sum(duration_ms),0) ms from tool_runs where {where}",
            params,
        ).fetchone()
        facts = conn.execute(f"select count(*) n, min(created_at) first_at from facts where {where}", params).fetchone()
        intents = conn.execute(f"select count(*) n from intents where {where}", params).fetchone()
        submissions = conn.execute(f"select count(*) n from submissions where {where}", params).fetchone()
        submission_status = {
            row["status"]: row["n"]
            for row in conn.execute(
                f"select status, count(*) n from submissions where {where} group by status", params
            )
        }
        accepted_at = conn.execute(
            f"select min(created_at) first_at from submissions where {where} and status='accepted'", params
        ).fetchone()["first_at"]
        challenge = conn.execute(
            "select pid, title, status, score, type, type_confidence, created_at from challenges where pid=?",
            (challenge_id,),
        ).fetchone()
        model_times = [
            row["duration_ms"]
            for row in conn.execute(
                f"select duration_ms from model_calls where {where} order by created_at", params
            )
        ]
        tool_times = [
            row["duration_ms"]
            for row in conn.execute(
                f"select duration_ms from tool_runs where {where} order by id", params
            )
        ]
        action_rows = list(
            conn.execute(
                f"select action_signature, yielded from tool_metrics where {where} order by id", params
            )
        )
    duplicate_signatures = 0
    counts: dict[str, int] = {}
    for row in action_rows:
        signature = row["action_signature"]
        counts[signature] = counts.get(signature, 0) + 1
    duplicate_signatures = sum(1 for count in counts.values() if count > 1)
    no_yield_streak = 0
    current_streak = 0
    for row in action_rows:
        if row["yielded"]:
            current_streak = 0
        else:
            current_streak += 1
            no_yield_streak = max(no_yield_streak, current_streak)
    created_at = challenge["created_at"] if challenge else 0
    accepted = submission_status.get("accepted", 0)
    return {
        "available": True,
        "matched": True,
        "challenge_id": challenge_id,
        "challenge_status": challenge["status"] if challenge else "",
        "challenge_type": challenge["type"] if challenge else "",
        "type_confidence": challenge["type_confidence"] if challenge else None,
        "accepted": accepted > 0,
        "accepted_count": accepted,
        "submission_status": submission_status,
        "model_calls": model["calls"],
        "model_ms": model["ms"],
        "total_tokens": model["tokens"],
        "tool_calls": tools["calls"],
        "tool_ms": tools["ms"],
        "facts": facts["n"],
        "intents": intents["n"],
        "submissions": submissions["n"],
        "first_useful_evidence_latency_ms": (
            max(0, int(facts["first_at"]) - int(created_at)) * 1000 if facts["first_at"] and created_at else None
        ),
        "accepted_flag_latency_ms": (
            max(0, int(accepted_at) - int(created_at)) * 1000 if accepted_at and created_at else None
        ),
        "tokens_per_solve": model["tokens"] / accepted if accepted else None,
        "duplicate_action_rate": duplicate_signatures / len(action_rows) if action_rows else 0.0,
        "max_no_yield_streak": no_yield_streak,
        "model_p50_ms": percentile(model_times, 0.50),
        "model_p95_ms": percentile(model_times, 0.95),
        "tool_p50_ms": percentile(tool_times, 0.50),
        "tool_p95_ms": percentile(tool_times, 0.95),
    }


def direct_metrics(case: dict[str, Any], root: Path, timeout_s: int) -> dict[str, Any]:
    command = case.get("direct_command")
    if not command:
        return {"available": False, "reason": "no direct_command"}
    cwd = root / case.get("cwd", ".")
    fixture = ""
    candidates = case.get("fixture_candidates", [])
    if candidates:
        for rel in candidates:
            candidate = cwd / rel
            if candidate.exists():
                fixture = rel
                break
        if not fixture:
            return {"available": False, "reason": "missing fixture", "missing": candidates}
        command = command.format(fixture=fixture)
    required = [cwd / p for p in case.get("required_paths", [])]
    missing = [str(p) for p in required if not p.exists()]
    if missing:
        return {"available": False, "reason": "missing fixture", "missing": missing}
    argv = shlex.split(command)
    started = time.monotonic()
    proc = subprocess.run(argv, cwd=cwd, capture_output=True, text=True, timeout=timeout_s, check=False)
    return {
        "available": True,
        "exit_code": proc.returncode,
        "wall_ms": int((time.monotonic() - started) * 1000),
        "stdout_bytes": len(proc.stdout.encode()),
        "stderr_bytes": len(proc.stderr.encode()),
        "stdout_prefix": proc.stdout[:1000],
        "fixture": fixture,
    }


def summarize(rows: list[dict[str, Any]]) -> dict[str, Any]:
    harness = [row["harness"] for row in rows if row.get("harness", {}).get("matched")]
    accepted = [item for item in harness if item.get("accepted")]
    total_tokens = sum(int(item.get("total_tokens") or 0) for item in harness)
    tokens_per_solve = total_tokens / len(accepted) if accepted else None
    evidence_latency = [
        item["first_useful_evidence_latency_ms"]
        for item in harness
        if item.get("first_useful_evidence_latency_ms") is not None
    ]
    accepted_latency = [
        item["accepted_flag_latency_ms"]
        for item in accepted
        if item.get("accepted_flag_latency_ms") is not None
    ]
    duplicate_rates = [float(item.get("duplicate_action_rate") or 0.0) for item in harness]
    model_p50 = [item["model_p50_ms"] for item in harness if item.get("model_p50_ms") is not None]
    model_p95 = [item["model_p95_ms"] for item in harness if item.get("model_p95_ms") is not None]
    tool_p50 = [item["tool_p50_ms"] for item in harness if item.get("tool_p50_ms") is not None]
    tool_p95 = [item["tool_p95_ms"] for item in harness if item.get("tool_p95_ms") is not None]
    return {
        "cases_total": len(rows),
        "cases_matched": len(harness),
        "cases_accepted": len(accepted),
        "solve_rate": len(accepted) / len(harness) if harness else None,
        "total_tokens": total_tokens,
        "tokens_per_solve": tokens_per_solve,
        "mean_first_useful_evidence_latency_ms": (
            sum(evidence_latency) / len(evidence_latency) if evidence_latency else None
        ),
        "mean_accepted_flag_latency_ms": (
            sum(accepted_latency) / len(accepted_latency) if accepted_latency else None
        ),
        "mean_duplicate_action_rate": (
            sum(duplicate_rates) / len(duplicate_rates) if duplicate_rates else None
        ),
        "max_no_yield_streak": max((int(item.get("max_no_yield_streak") or 0) for item in harness), default=0),
        "p50_model_ms": percentile(model_p50, 0.50),
        "p95_model_ms": percentile(model_p95, 0.95),
        "p50_tool_ms": percentile(tool_p50, 0.50),
        "p95_tool_ms": percentile(tool_p95, 0.95),
    }


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--cases", default="benchmarks/harness_cases.json")
    ap.add_argument("--db", default="var/data/cobble.db")
    ap.add_argument("--root", default=".")
    ap.add_argument("--out", default="var/data/tests/harness-bench.jsonl")
    ap.add_argument("--summary-out", default="")
    ap.add_argument("--direct-timeout", type=int, default=60)
    args = ap.parse_args()

    root = Path(args.root).resolve()
    cases = load_cases(Path(args.cases))
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    rows: list[dict[str, Any]] = []
    for case in cases:
        row = {
            "id": case.get("id"),
            "category": case.get("category"),
            "direct": direct_metrics(case, root, args.direct_timeout),
            "harness": harness_metrics(Path(args.db), case),
        }
        rows.append(row)
        print(json.dumps(row, ensure_ascii=False))
    out.write_text("".join(json.dumps(row, ensure_ascii=False) + "\n" for row in rows), encoding="utf-8")
    summary = summarize(rows)
    summary_path = Path(args.summary_out) if args.summary_out else out.with_suffix(".summary.json")
    summary_path.write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"wrote {out} rows={len(rows)}")
    print(f"wrote {summary_path} solve_rate={summary['solve_rate']} tokens_per_solve={summary['tokens_per_solve']}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

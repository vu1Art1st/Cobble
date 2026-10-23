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
        facts = conn.execute(f"select count(*) n from facts where {where}", params).fetchone()
        intents = conn.execute(f"select count(*) n from intents where {where}", params).fetchone()
        submissions = conn.execute(f"select count(*) n from submissions where {where}", params).fetchone()
    return {
        "available": True,
        "matched": True,
        "challenge_id": challenge_id,
        "model_calls": model["calls"],
        "model_ms": model["ms"],
        "total_tokens": model["tokens"],
        "tool_calls": tools["calls"],
        "tool_ms": tools["ms"],
        "facts": facts["n"],
        "intents": intents["n"],
        "submissions": submissions["n"],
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


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--cases", default="benchmarks/harness_cases.json")
    ap.add_argument("--db", default="var/data/cobble.db")
    ap.add_argument("--root", default=".")
    ap.add_argument("--out", default="var/data/tests/harness-bench.jsonl")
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
    print(f"wrote {out} rows={len(rows)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

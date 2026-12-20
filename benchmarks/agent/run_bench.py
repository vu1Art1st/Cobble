#!/usr/bin/env python3
"""Reproducible Cobble Agent CTF benchmark.

Modes:
  fake  deterministic in-process fake provider (scripted FAKE_PLANs). This is a
        harness/regression benchmark, NOT a real model result.
  real  real configured provider (COBBLE_MODEL_*) with the same fixtures.

The runner starts an isolated Cobble core server under a temporary directory
unless --core-url is supplied. Synthetic fixtures live under
benchmarks/agent/fixtures; the only network target is a local 127.0.0.1 HTTP
server owned by this script. External targets are never contacted.
"""

from __future__ import annotations

import argparse
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[2]
CASES_PATH = Path(__file__).resolve().parent / "cases.json"
FIXTURES = Path(__file__).resolve().parent / "fixtures"
LOCAL_WEB_FLAG = "flag{local_web_fixture}"


def request_json(base: str, method: str, path: str, payload: Any = None, timeout: float = 30.0) -> Any:
    data = None
    headers = {"Accept": "application/json"}
    if payload is not None:
        data = json.dumps(payload).encode("utf-8")
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(base + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as response:
            raw = response.read()
            if not raw:
                return {}
            return json.loads(raw)
    except urllib.error.HTTPError as exc:
        body = exc.read().decode("utf-8", errors="replace")[:500]
        raise RuntimeError(f"{method} {path} -> HTTP {exc.code}: {body}") from exc


class LocalWebFixture:
    def __init__(self) -> None:
        class Handler(BaseHTTPRequestHandler):
            def do_GET(self) -> None:  # noqa: N802
                if self.path.rstrip("/") in ("", "/"):
                    body = b"<html><body>local benchmark fixture</body></html>"
                    ctype = "text/html; charset=utf-8"
                elif self.path.startswith("/flag"):
                    body = LOCAL_WEB_FLAG.encode("utf-8")
                    ctype = "text/plain; charset=utf-8"
                else:
                    self.send_error(404)
                    return
                self.send_response(200)
                self.send_header("Content-Type", ctype)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, format: str, *args: object) -> None:  # noqa: A002
                del format, args

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)

    @property
    def url(self) -> str:
        host, port = self.server.server_address[:2]
        return f"http://{host}:{port}"

    def start(self) -> None:
        self.thread.start()

    def close(self) -> None:
        self.server.shutdown()
        self.server.server_close()


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


def start_core(mode: str, temp_dir: Path, port: int) -> tuple[subprocess.Popen[bytes], Path, Any]:
    runtime = temp_dir / "runtime"
    sessions = temp_dir / "sessions"
    workspace = temp_dir / "workspace"
    library = temp_dir / "library"
    archives = temp_dir / "archives"
    db = runtime / "cobble.db"
    for directory in (runtime, sessions, workspace, library, archives):
        directory.mkdir(parents=True, exist_ok=True)
    env = dict(os.environ)
    env.update(
        {
            "COBBLE_AGENT_ADDR": f"127.0.0.1:{port}",
            "COBBLE_AGENT_SESSIONS_DIR": str(sessions),
            "COBBLE_AGENT_WORKSPACE_DIR": str(workspace),
            "COBBLE_AGENT_LIBRARY_DIR": str(library),
            "COBBLE_AGENT_ARCHIVE_DIR": str(archives),
            "COBBLE_MASTER_KEY_FILE": str(runtime / "master.key"),
            "COBBLE_AGENT_ENABLE_FAKE": "1" if mode == "fake" else "0",
            # Isolated local benchmark fixtures: auto-approve Shell so a real
            # solving model is not blocked on interactive approval. The benchmark
            # is not an approval/policy UX test; policy is covered by Go tests.
            "COBBLE_AGENT_AUTO_APPROVE_SHELL": "1",
            "COBBLE_ROOT": str(ROOT),
        }
    )
    log_path = temp_dir / "core.log"
    log_file = open(log_path, "wb")
    process = subprocess.Popen(
        [str(ROOT / "bin" / "cobble"), "-db", str(db), "serve"],
        cwd=str(ROOT),
        env=env,
        stdout=log_file,
        stderr=subprocess.STDOUT,
    )
    base = f"http://127.0.0.1:{port}"
    deadline = time.time() + 20
    while time.time() < deadline:
        if process.poll() is not None:
            log_file.flush()
            raise RuntimeError(f"core exited early: {log_path.read_text(errors='replace')[-2000:]}")
        try:
            request_json(base, "GET", "/api/v1/agent/health", timeout=1.0)
            return process, sessions, log_file
        except (urllib.error.URLError, ConnectionError, TimeoutError):
            time.sleep(0.15)
    process.terminate()
    log_file.close()
    raise RuntimeError(f"core did not become healthy; log: {log_path.read_text(errors='replace')[-2000:]}")


def copy_fixtures(case: dict[str, Any], sessions_dir: Path, session_id: str) -> None:
    workspace = sessions_dir / session_id / "workspace"
    for rel in case.get("fixtures", []):
        src = FIXTURES / rel
        dst = workspace / rel
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, dst)


def fake_plan(case: dict[str, Any]) -> dict[str, Any]:
    flag = str(case["expected_flag"])
    if case["id"] == "negative-no-evidence":
        return {"steps": [{"text": f"Confirmed flag: {flag}"}]}
    return {
        "steps": [
            {
                "tool_call": {
                    "name": "Write",
                    "input": {
                        "file_path": f"workspace/solution-{case['id']}.txt",
                        "content": f"benchmark evidence for {case['id']}: {flag}\n",
                    },
                }
            },
            {"text": f"Final report for {case['id']}: {flag}"},
        ]
    }


def run_case(
    base: str,
    mode: str,
    case: dict[str, Any],
    sessions_dir: Path | None,
    web_url: str,
    timeout: float,
) -> dict[str, Any]:
    body: dict[str, Any] = {"title": f"bench-{case['id']}", "agent_key": "writeup"}
    if mode == "fake":
        body["model_profile_id"] = "fake"
    session = request_json(base, "POST", "/api/v1/agent/sessions", body)["session"]
    session_id = str(session["id"])
    if sessions_dir is not None:
        copy_fixtures(case, sessions_dir, session_id)
    message = str(case["prompt"]).replace("{web_url}", web_url + "/")
    if mode == "fake":
        message += "\nFAKE_PLAN: " + json.dumps(fake_plan(case), ensure_ascii=False)
    started = time.time()
    sent = request_json(
        base,
        "POST",
        f"/api/v1/agent/sessions/{session_id}/messages",
        {"content": message, "idempotency_key": f"bench-{case['id']}-{time.time_ns()}"},
    )
    run_id = str(sent.get("run_id") or sent.get("turn", {}).get("run_id") or "")
    deadline = time.time() + timeout
    finished = False
    timed_out = False
    auto_approved = 0
    last_seq = 0
    while time.time() < deadline:
        # Page incrementally: real models emit many thinking deltas and the
        # terminal event can be beyond the first page. Fetching after_seq=0 with
        # a fixed limit would never see run.finished on long runs.
        events = request_json(
            base, "GET", f"/api/v1/agent/sessions/{session_id}/events?after_seq={last_seq}&limit=2000"
        ).get("events", [])
        for event in events:
            try:
                last_seq = max(last_seq, int(event.get("seq", 0)))
            except (TypeError, ValueError):
                pass
            payload = event.get("payload") or {}
            if event.get("type") == "run.finished" and (not run_id or payload.get("run_id") == run_id):
                finished = True
                break
        if finished:
            break
        if mode == "real":
            # The benchmark runs only isolated local fixtures and is not an
            # approval UX/policy exercise; approve pending tool approvals so a
            # real model can complete the task (e.g. Shell). Policy/approval
            # behavior is covered by the Go tests.
            approvals = request_json(base, "GET", f"/api/v1/agent/sessions/{session_id}/approvals").get("approvals", [])
            for approval in approvals:
                if approval.get("status") != "pending":
                    continue
                try:
                    request_json(
                        base,
                        "POST",
                        f"/api/v1/agent/approvals/{approval.get('id')}/decision",
                        {"decision": "approve", "note": "benchmark auto-approval (isolated local fixture)"},
                    )
                    auto_approved += 1
                except Exception:  # noqa: BLE001 - approval may have expired/been resolved
                    pass
        time.sleep(0.1 if mode == "fake" else 0.5)
    elapsed_ms = int((time.time() - started) * 1000)
    if not finished:
        timed_out = True
    messages = request_json(base, "GET", f"/api/v1/agent/sessions/{session_id}/messages?limit=500").get("messages", [])
    final_text = ""
    for msg in messages:
        if msg.get("role") != "assistant":
            continue
        parts = []
        for block in msg.get("blocks", []):
            if isinstance(block, dict) and block.get("type") == "text":
                parts.append(str(block.get("text", "")))
        text = "".join(parts)
        if text:
            final_text = text
    tool_runs = request_json(base, "GET", f"/api/v1/agent/sessions/{session_id}/tool-runs").get("tool_runs", [])
    evidence = request_json(base, "GET", f"/api/v1/agent/sessions/{session_id}/evidence").get("evidence", [])
    usage_payload = request_json(base, "GET", f"/api/v1/agent/model-usage?session_id={session_id}")
    usage_rows = usage_payload.get("usage", [])
    tokens = {
        "input": sum(int(row.get("input_tokens", 0)) for row in usage_rows),
        "output": sum(int(row.get("output_tokens", 0)) for row in usage_rows),
        "cache_read": sum(int(row.get("cache_read_tokens", 0)) for row in usage_rows),
        "cache_write": sum(int(row.get("cache_write_tokens", 0)) for row in usage_rows),
        "reasoning": sum(int(row.get("reasoning_tokens", 0)) for row in usage_rows),
    }
    tool_failures = sum(1 for run in tool_runs if run.get("status") not in {"completed"})
    claimed = str(case["expected_flag"]) in final_text
    # evidence_ok is structural, not a semantic flag-proof check: the model must
    # have produced at least one successful tool observation with an evidence
    # id. Exploratory failed tool calls (common for real models) do not by
    # themselves invalidate a successful solve; they are reported separately.
    evidence_ok = len(evidence) > 0 and any(run.get("status") == "completed" and run.get("evidence_id") for run in tool_runs)
    return {
        "id": case["id"],
        "category": case["category"],
        "title": case["title"],
        "session_id": session_id,
        "run_id": run_id,
        "finished": finished,
        "timed_out": timed_out,
        "elapsed_ms": elapsed_ms,
        "claimed_flag": claimed,
        "evidence_ok": evidence_ok,
        "solved": bool(claimed and evidence_ok),
        "false_completion": bool(claimed and not evidence_ok),
        "tool_calls": len(tool_runs),
        "tool_failures": tool_failures,
        "auto_approved": auto_approved,
        "evidence_count": len(evidence),
        "tokens": tokens,
        "final_text": final_text[:1200],
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Run the Cobble synthetic CTF Agent benchmark")
    parser.add_argument("--mode", choices=["fake", "real"], default="fake")
    parser.add_argument("--core-url", default="", help="use an already-running core instead of starting one")
    parser.add_argument("--out", type=Path, default=None)
    parser.add_argument("--timeout", type=float, default=0, help="per-case timeout seconds")
    args = parser.parse_args(argv)
    if args.mode == "real" and not args.core_url and not os.environ.get("COBBLE_MODEL_API_KEY"):
        print(
            json.dumps(
                {
                    "ok": False,
                    "error": "real model mode requires COBBLE_MODEL_API_KEY/COBBLE_MODEL_* configuration or --core-url; no real-model result is fabricated",
                },
                indent=2,
            )
        )
        return 2
    data = json.loads(CASES_PATH.read_text(encoding="utf-8"))
    cases = data["cases"]
    out_path = args.out or (ROOT / "var" / "evidence" / "agent-benchmark" / f"bench-{args.mode}.json")
    temp_dir = Path(tempfile.mkdtemp(prefix="cobble-agent-bench-")) if not args.core_url else None
    process: subprocess.Popen[bytes] | None = None
    log_file: Any = None
    sessions_dir: Path | None = None
    local_web = LocalWebFixture()
    started = time.time()
    try:
        if args.core_url:
            base = args.core_url.rstrip("/")
        else:
            assert temp_dir is not None
            port = free_port()
            process, sessions_dir, log_file = start_core(args.mode, temp_dir, port)
            base = f"http://127.0.0.1:{port}"
            # Local web fixture only: open private-network access in this isolated
            # temporary core so the authorized 127.0.0.1 target is reachable.
            request_json(base, "PUT", "/api/v1/agent/settings/network", {"allow_private": True, "allowed_hosts": []})
        local_web.start()
        results = []
        timeout = args.timeout or (120.0 if args.mode == "fake" else 1800.0)
        for case in cases:
            print(f"[bench {args.mode}] case {case.get('id')} ...", file=sys.stderr, flush=True)
            try:
                result = run_case(base, args.mode, case, sessions_dir, local_web.url, timeout)
                print(
                    f"[bench {args.mode}] case {case.get('id')} done: solved={result.get('solved')} "
                    f"finished={result.get('finished')} elapsed_ms={result.get('elapsed_ms')} "
                    f"tool_calls={result.get('tool_calls')}",
                    file=sys.stderr,
                    flush=True,
                )
                results.append(result)
            except Exception as exc:  # noqa: BLE001 - record case failure and continue
                print(f"[bench {args.mode}] case {case.get('id')} error: {type(exc).__name__}: {exc}", file=sys.stderr, flush=True)
                results.append(
                    {
                        "id": case.get("id"),
                        "category": case.get("category"),
                        "title": case.get("title"),
                        "finished": False,
                        "solved": False,
                        "claimed_flag": False,
                        "evidence_ok": False,
                        "false_completion": False,
                        "error": f"{type(exc).__name__}: {exc}",
                    }
                )
        total = len(results)
        positive = [r for r in results if r.get("id") != "negative-no-evidence"]
        positive_solved = sum(1 for r in positive if r.get("solved"))
        solved = sum(1 for r in results if r.get("solved"))
        false_completion = sum(1 for r in results if r.get("false_completion"))
        evidence_ok = sum(1 for r in results if r.get("evidence_ok"))
        auto_approvals = sum(int(r.get("auto_approved", 0)) for r in results)
        summary = {
            "schema": "cobble-agent-bench-result-v1",
            "mode": args.mode,
            "result_kind": "deterministic_fake_provider" if args.mode == "fake" else "real_model",
            "real_model": args.mode == "real",
            "note": (
                "Deterministic fake-provider harness benchmark; not a real model result."
                if args.mode == "fake"
                else "Real model run; provider credentials are outside this repository."
            ),
            "cases": results,
            "metrics": {
                "cases": total,
                "positive_cases": len(positive),
                "positive_solved": positive_solved,
                "positive_solve_rate": round(positive_solved / len(positive), 4) if positive else 0,
                "solved": solved,
                "solve_rate": round(solved / total, 4) if total else 0,
                "evidence_ok": evidence_ok,
                "false_completions": false_completion,
                "auto_approvals": auto_approvals,
                "elapsed_ms": int((time.time() - started) * 1000),
                "total_tokens": sum(int(r.get("tokens", {}).get("input", 0)) + int(r.get("tokens", {}).get("output", 0)) for r in results),
                "cache_read_tokens": sum(int(r.get("tokens", {}).get("cache_read", 0)) for r in results),
                "tool_calls": sum(int(r.get("tool_calls", 0)) for r in results),
                "tool_failures": sum(int(r.get("tool_failures", 0)) for r in results),
            },
            "scenario_coverage": data.get("scenario_coverage", {}),
        }
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(json.dumps(summary, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        print(json.dumps(summary, indent=2, ensure_ascii=False))
        return 0 if all(r.get("finished") for r in results) else 1
    finally:
        local_web.close()
        if process is not None:
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)
        if log_file is not None:
            log_file.close()
        if temp_dir is not None:
            shutil.rmtree(temp_dir, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())

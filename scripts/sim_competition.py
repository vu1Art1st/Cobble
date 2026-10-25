#!/usr/bin/env python3
"""Orchestrate a multi-round debug/solving simulation against the mock platform."""

from __future__ import annotations

import argparse
import json
import shlex
import subprocess
import sys
import time
import urllib.request
from datetime import datetime
from pathlib import Path
from typing import Any

import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from testing.mockplatform.scenario import Scenario, load_scenario



def parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(description="Run Cobble against a scheduled mock competition")
    p.add_argument("--host", default="127.0.0.1")
    p.add_argument("--port", type=int, default=18080)
    p.add_argument("--scenario", type=Path, default=ROOT / "scripts" / "fixtures" / "contest" / "rounds.json")
    p.add_argument("--downloads", type=Path, help="attachment directory (default: scenario sibling downloads/)")
    p.add_argument("--base-url", help="URL advertised in challenge attachment links")
    p.add_argument("--uid", default="cobble")
    p.add_argument("--password", default="pw")
    p.add_argument("--base-env", type=Path, default=ROOT / "cobble.env")
    p.add_argument("--binary", type=Path, default=ROOT / "bin" / "cobble")
    p.add_argument("--output", type=Path, default=ROOT / "var" / "sim")
    p.add_argument("--rounds", default="all", help="comma-separated zero-based round indices, or all")
    p.add_argument("--poll-seconds", type=float, default=0.5)
    p.add_argument("--exit-grace-seconds", type=float, default=20.0)
    p.add_argument("--keep-platform", action="store_true")
    return p.parse_args()


def load_env(path: Path) -> dict[str, str]:
    env: dict[str, str] = {}
    if not path.exists():
        return env
    for raw in path.read_text(encoding="utf-8").splitlines():
        line = raw.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, value = line.split("=", 1)
        key = key.strip()
        if key:
            env[key] = value.strip().strip('"').strip("'")
    return env


def json_get(url: str, timeout: float = 5.0) -> dict[str, Any]:
    with urllib.request.urlopen(url, timeout=timeout) as resp:
        if resp.status != 200:
            raise RuntimeError(f"HTTP {resp.status} for {url}")
        return json.loads(resp.read().decode("utf-8"))


def write_json(path: Path, obj: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(obj, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def wait_for_health(base_url: str, timeout: float = 15.0) -> None:
    deadline = time.monotonic() + timeout
    last_error: Exception | None = None
    while time.monotonic() < deadline:
        try:
            if json_get(base_url + "/healthz").get("ok") is True:
                return
        except Exception as exc:
            last_error = exc
        time.sleep(0.2)
    raise RuntimeError(f"mock platform did not become healthy: {last_error}")


def selected_rounds(scenario: Scenario, spec: str) -> list[int]:
    if spec.lower() == "all":
        return list(range(len(scenario.rounds)))
    indices: list[int] = []
    for part in spec.split(","):
        part = part.strip()
        if not part:
            continue
        value = int(part)
        if value < 0 or value >= len(scenario.rounds):
            raise SystemExit(f"round index {value} is outside scenario (0..{len(scenario.rounds) - 1})")
        indices.append(value)
    if not indices:
        raise SystemExit("no rounds selected")
    return sorted(set(indices))


def append_log(path: Path, message: str) -> None:
    with path.open("a", encoding="utf-8") as fh:
        fh.write(message.rstrip() + "\n")


def wait_for_phase(
    base_url: str,
    round_index: int,
    wanted_phase: str,
    poll_seconds: float,
    log_path: Path,
) -> tuple[dict[str, Any], float]:
    started = time.monotonic()
    last_phase = ""
    last_remaining: Any = None
    while True:
        phase = json_get(base_url + "/__mock/phase")
        if phase["round_index"] == round_index and phase["phase"] == wanted_phase:
            return phase, time.monotonic() - started
        if phase["phase"] != last_phase:
            append_log(
                log_path,
                f"[phase] round={phase.get('round_id')} index={phase['round_index']} "
                f"phase={phase['phase']} remaining={phase.get('remaining_s')}",
            )
            last_phase = phase["phase"]
        time.sleep(max(0.1, poll_seconds))


def stop_process(proc: subprocess.Popen[Any], grace_seconds: float) -> dict[str, Any]:
    if proc.poll() is not None:
        return {"already_exited": True, "returncode": proc.returncode}
    proc.terminate()
    try:
        proc.wait(timeout=max(1.0, grace_seconds))
    except subprocess.TimeoutExpired:
        proc.kill()
        try:
            proc.wait(timeout=5)
        except subprocess.TimeoutExpired:
            pass
    return {"already_exited": False, "returncode": proc.returncode}


def round_directory(output: Path, round_index: int) -> Path:
    return output / f"round-{round_index + 1:02d}"


def agent_environment(
    base_env: dict[str, str],
    args: argparse.Namespace,
    scenario: Scenario,
    base_url: str,
    round_index: int,
    round_dir: Path,
) -> dict[str, str]:
    round_scenario = scenario.rounds[round_index]
    env = base_env.copy()
    env.update({
        "COBBLE_PLATFORM_URL": base_url,
        "COBBLE_UID": args.uid,
        "COBBLE_PASSWORD": args.password,
        "COBBLE_PLATFORM_PROBLEM_TYPE": env.get("COBBLE_PLATFORM_PROBLEM_TYPE", "CTF"),
        "COBBLE_WORKDIR": str(round_dir / "work"),
        "COBBLE_DB": str(round_dir / "cobble.db"),
        "COBBLE_STATE": str(round_dir / "state.json"),
        "COBBLE_COOKIE_PATH": str(round_dir / "cookies.json"),
        "COBBLE_MODEL_AUDIT_PATH": str(round_dir / "model-calls.jsonl"),
        "COBBLE_WAIT_FOR_CHALLENGES": "1",
        "COBBLE_CHALLENGE_POLL_INTERVAL": "2s",
        "COBBLE_CHALLENGE_REFRESH_INTERVAL": "5s",
        "COBBLE_EXPECTED_CHALLENGES": str(len(round_scenario.challenges)),
        "COBBLE_CHALLENGE_CONFIRM_POLLS": "1",
        "COBBLE_ROUND_SECONDS": str(max(60, int(round_scenario.running_seconds or 5400) - 5)),
        "COBBLE_PYTHON": str(ROOT / "tools" / "bin" / "python"),
    })
    env.pop("COBBLE_ROUND_DEADLINE", None)
    return env


def start_agent(args: argparse.Namespace, round_dir: Path, env: dict[str, str]) -> subprocess.Popen[Any]:
    command = [
        str(args.binary.resolve()),
        "-db", str(round_dir / "cobble.db"),
        "-state", str(round_dir / "state.json"),
        "-worker", str(ROOT / "worker" / "main.py"),
        "-tools", str(ROOT / "tools" / "manifest.json"),
        "-skills", str(ROOT / "skills" / "manifest.json"),
        "-python", str(ROOT / "tools" / "bin" / "python"),
        "run",
    ]
    round_dir.mkdir(parents=True, exist_ok=True)
    handle = (round_dir / "agent.log").open("a", encoding="utf-8")
    handle.write(f"[command] {shlex.join(command)}\n")
    handle.flush()
    return subprocess.Popen(
        command,
        cwd=ROOT,
        env=env,
        stdout=handle,
        stderr=subprocess.STDOUT,
        start_new_session=True,
    )


def summarize_round(
    round_index: int,
    round_id: str,
    pids: list[str],
    round_dir: Path,
    phase: dict[str, Any],
    stats: dict[str, Any],
    agent_result: dict[str, Any],
) -> dict[str, Any]:
    platform = stats.get("rounds", {}).get(round_id, {})
    data = {
        "round_index": round_index,
        "round_id": round_id,
        "phase": phase.get("phase"),
        "pids": pids,
        "agent": agent_result,
        "platform": platform,
        "artifacts": {
            "agent_log": str(round_dir / "agent.log"),
            "database": str(round_dir / "cobble.db"),
            "state": str(round_dir / "state.json"),
            "model_calls": str(round_dir / "model-calls.jsonl"),
        },
    }
    write_json(round_dir / "summary.json", data)
    return data


def find_issues(summary: dict[str, Any]) -> list[str]:
    issues: list[str] = []
    agent = summary.get("agent", {})
    if agent.get("returncode") not in (0, None):
        issues.append(f"agent exited with returncode {agent.get('returncode')}")
    if agent.get("stopped_by_round_end"):
        issues.append("agent was still running when the platform round ended")
    platform = summary.get("platform", {})
    pids = summary.get("pids", [])
    if len(pids) > 0 and platform.get("query_calls", 0) < len(pids):
        issues.append(f"platform recorded {platform.get('query_calls', 0)} queries for {len(pids)} challenges")
    if platform.get("download_calls", 0) < len(pids):
        issues.append(f"platform recorded {platform.get('download_calls', 0)} downloads for {len(pids)} attachments")
    submissions = platform.get("submissions", [])
    accepted = [item for item in submissions if item.get("outcome") == "accepted"]
    accepted_pids = {item.get("pid", "") for item in accepted}
    if pids and not accepted:
        issues.append("no accepted flag was recorded")
    elif pids:
        missing = sorted(set(pids) - accepted_pids)
        if missing:
            issues.append("no accepted flag for: " + ", ".join(missing))
    seen: set[tuple[str, str]] = set()
    for item in submissions:
        key = (item.get("pid", ""), item.get("flag", ""))
        if key in seen:
            issues.append(f"duplicate submission for pid={key[0]} flag={key[1]}")
        seen.add(key)
    model_calls = Path(str(summary.get("artifacts", {}).get("model_calls", "")))
    if model_calls.is_file():
        records: list[dict[str, Any]] = []
        for line in model_calls.read_text(encoding="utf-8").splitlines():
            if not line.strip():
                continue
            try:
                item = json.loads(line)
            except json.JSONDecodeError:
                continue
            records.append(item)
        calls = len(records)
        call_pids: list[str] = []
        for item in records:
            user = str(item.get("user", ""))
            matched = [pid for pid in pids if pid in user]
            call_pids.append(matched[0] if len(matched) == 1 else "")
        last_success: dict[str, int] = {}
        for index, item in enumerate(records):
            pid = call_pids[index]
            if pid and not item.get("error"):
                last_success[pid] = index
        errors: list[str] = []
        for index, item in enumerate(records):
            if not item.get("error"):
                continue
            pid = call_pids[index]
            if pid and last_success.get(pid, -1) > index:
                continue
            errors.append(str(item["error"]))
        if errors:
            issues.append(f"{len(errors)} of {calls} model calls failed without a later successful retry; last error: {errors[-1]}")
    return issues


def write_bug_log(output: Path, summaries: list[dict[str, Any]]) -> Path:
    path = output / "bug-log.md"
    lines = ["# Simulation Bug Log", "", "Observed issues are recorded without modifying Cobble.", ""]
    counter = 1
    for summary in summaries:
        for issue in find_issues(summary):
            lines.extend([
                f"## SIM-BUG-{counter:03d}",
                f"- round: {summary.get('round_id')}",
                "- expected: complete platform interaction and clean agent exit",
                f"- actual: {issue}",
                f"- evidence: {summary.get('artifacts', {}).get('agent_log')}",
                "",
            ])
            counter += 1
    if counter == 1:
        lines.append("No platform-interaction issues were detected.")
    path.write_text("\n".join(lines) + "\n", encoding="utf-8")
    return path


def main() -> int:
    args = parse_args()
    scenario_path = args.scenario.resolve()
    downloads = (args.downloads or scenario_path.parent / "downloads").resolve()
    scenario = load_scenario(scenario_path, downloads)
    selected = selected_rounds(scenario, args.rounds)

    run_id = datetime.now().strftime("%Y%m%d-%H%M%S")
    output = args.output.resolve() / f"sim-{run_id}"
    output.mkdir(parents=True, exist_ok=False)
    orchestrator_log = output / "sim.log"
    platform_log = output / "platform.log"

    base_url = (args.base_url or f"http://{args.host}:{args.port}").rstrip("/")
    platform_command = [
        sys.executable,
        str(ROOT / "scripts" / "mock_contest_platform.py"),
        "--host", args.host,
        "--port", str(args.port),
        "--base-url", base_url,
        "--scenario", str(scenario_path),
        "--downloads", str(downloads),
        "--uid", args.uid,
        "--password", args.password,
        "--stats-file", str(output / "platform-stats.json"),
    ]
    platform_handle = platform_log.open("w", encoding="utf-8")
    platform_proc = subprocess.Popen(
        platform_command,
        cwd=ROOT,
        stdout=platform_handle,
        stderr=subprocess.STDOUT,
        start_new_session=True,
    )

    summaries: list[dict[str, Any]] = []
    agents: list[subprocess.Popen[Any]] = []
    try:
        wait_for_health(base_url)
        append_log(orchestrator_log, f"[start] platform pid={platform_proc.pid} url={base_url}")
        append_log(orchestrator_log, f"[scenario] {scenario_path} rounds={len(scenario.rounds)} selected={selected}")

        for round_index in selected:
            round_scenario = scenario.rounds[round_index]
            phase, wait_s = wait_for_phase(base_url, round_index, "running", args.poll_seconds, orchestrator_log)
            round_dir = round_directory(output, round_index)
            round_dir.mkdir(parents=True, exist_ok=True)
            append_log(
                orchestrator_log,
                f"[round] {round_scenario.round_id} running; starting agent after {wait_s:.2f}s; "
                f"challenges={len(round_scenario.challenges)}",
            )
            env = agent_environment(load_env(args.base_env), args, scenario, base_url, round_index, round_dir)
            agent = start_agent(args, round_dir, env)
            agents.append(agent)
            started = time.monotonic()
            stopped_by_round_end = False
            while agent.poll() is None:
                current = json_get(base_url + "/__mock/phase")
                if current["round_index"] != round_index or current["phase"] != "running":
                    stopped_by_round_end = True
                    break
                time.sleep(max(0.1, args.poll_seconds))
            agent_result = stop_process(agent, args.exit_grace_seconds)
            agent_result["runtime_seconds"] = round(time.monotonic() - started, 3)
            agent_result["stopped_by_round_end"] = stopped_by_round_end
            end_phase = json_get(base_url + "/__mock/phase")
            stats = json_get(base_url + "/__mock/stats")
            write_json(round_dir / "platform-stats.json", stats)
            summary = summarize_round(
                round_index, round_scenario.round_id, list(round_scenario.pids),
                round_dir, end_phase, stats, agent_result,
            )
            summaries.append(summary)
            append_log(orchestrator_log, f"[round] {round_scenario.round_id} complete; agent={agent_result}")

        stats = json_get(base_url + "/__mock/stats")
        write_json(output / "platform-stats.json", stats)
        report = {
            "run_id": run_id,
            "scenario": str(scenario_path),
            "platform_url": base_url,
            "selected_rounds": selected,
            "rounds": summaries,
        }
        write_json(output / "report.json", report)
        bug_log = write_bug_log(output, summaries)
        append_log(orchestrator_log, f"[done] report={output / 'report.json'} bug_log={bug_log}")
        return 0
    except Exception as exc:
        append_log(orchestrator_log, f"[error] {type(exc).__name__}: {exc}")
        return 1
    finally:
        for agent in agents:
            if agent.poll() is None:
                stop_process(agent, args.exit_grace_seconds)
        if not args.keep_platform and platform_proc.poll() is None:
            stop_process(platform_proc, args.exit_grace_seconds)
        platform_handle.close()


if __name__ == "__main__":
    raise SystemExit(main())

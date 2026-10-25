"""Command-line entry point for the standalone mock contest platform."""

from __future__ import annotations

import argparse
import json
import signal
import sys
import threading
from pathlib import Path

from testing.mockplatform.scenario import load_scenario
from testing.mockplatform.scheduler import Scheduler
from testing.mockplatform.server import MockConfig, MockPlatformServer
from testing.mockplatform.stats import Stats


DEFAULT_FIXTURE = Path(__file__).resolve().parents[2] / "scripts" / "fixtures" / "contest" / "challenges.json"


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    p = argparse.ArgumentParser(description="Mock the archived CTF platform API")
    p.add_argument("--host", default="127.0.0.1")
    p.add_argument("--port", type=int, default=18080)
    p.add_argument("--base-url", help="base URL advertised in rewritten attachment links")
    p.add_argument("--uid", default="cobble")
    p.add_argument("--password", default="pw")
    source = p.add_mutually_exclusive_group()
    source.add_argument("--fixture", type=Path, help="legacy one-round challenge fixture")
    source.add_argument("--scenario", type=Path, help="multi-round scenario fixture")
    p.add_argument("--downloads", type=Path, help="attachment directory (default: fixture sibling downloads/)")
    p.add_argument("--login-path", default="/api/login")
    p.add_argument("--list-path", default="/api/challenge/list")
    p.add_argument("--query-path", default="/api/challenge/query")
    p.add_argument("--submit-path", default="/api/challenge/submit_flag")
    p.add_argument("--download-path", default="/download")
    p.add_argument("--problem-type", default="CTF")
    p.add_argument("--debug-seconds", type=float, default=0.0, help="legacy fixture debug period")
    p.add_argument("--round-seconds", type=float, help="legacy fixture solving window; default is unlimited")
    p.add_argument("--advance-mode", choices=("auto", "manual"), default="auto")
    p.add_argument("--stats-file", type=Path)
    p.add_argument("--verbose", action="store_true")
    return p.parse_args(argv)


def build_config(args: argparse.Namespace) -> MockConfig:
    if args.scenario is not None:
        scenario_path = args.scenario.resolve()
        downloads = (args.downloads or scenario_path.parent / "downloads").resolve()
        scenario = load_scenario(scenario_path, downloads)
    else:
        fixture = (args.fixture or DEFAULT_FIXTURE).resolve()
        downloads = (args.downloads or fixture.parent / "downloads").resolve()
        scenario = load_scenario(
            fixture,
            downloads,
            legacy_debug_seconds=args.debug_seconds,
            legacy_running_seconds=args.round_seconds,
        )
    if not downloads.is_dir():
        raise SystemExit(f"downloads directory not found: {downloads}")

    scheduler = Scheduler(scenario, auto=args.advance_mode == "auto")
    base_url = (args.base_url or f"http://{args.host}:{args.port}").rstrip("/")
    return MockConfig(
        base_url=base_url,
        uid=args.uid,
        password=args.password,
        downloads=downloads,
        login_path=args.login_path,
        list_path=args.list_path,
        query_path=args.query_path,
        submit_path=args.submit_path,
        download_path=args.download_path,
        problem_type=args.problem_type,
        scenario=scenario,
        scheduler=scheduler,
        stats_file=args.stats_file.resolve() if args.stats_file else None,
    )


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    cfg = build_config(args)
    stats = Stats()
    server = MockPlatformServer((args.host, args.port), cfg, stats, args.verbose)

    def stop(_signum: int, _frame: object) -> None:
        threading.Thread(target=server.shutdown, daemon=True).start()

    signal.signal(signal.SIGINT, stop)
    signal.signal(signal.SIGTERM, stop)
    print(f"MOCK_PLATFORM_READY {cfg.base_url}", flush=True)
    print("mock flags: " + json.dumps(cfg.scenario.mock_flags, ensure_ascii=False), flush=True)
    try:
        server.serve_forever()
    finally:
        final_stats = server.stats.as_dict()
        if cfg.stats_file is not None:
            cfg.stats_file.parent.mkdir(parents=True, exist_ok=True)
            cfg.stats_file.write_text(
                json.dumps(final_stats, ensure_ascii=False, indent=2) + "\n",
                encoding="utf-8",
            )
        print(json.dumps(final_stats, ensure_ascii=False), file=sys.stderr, flush=True)
        server.server_close()
    return 0

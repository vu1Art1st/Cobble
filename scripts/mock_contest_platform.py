#!/usr/bin/env python3
"""Small stdlib-only mock of the archived CTF contest platform.

The service follows the packet archive in /home/xue/ctf_api_packets:
  POST {login}                  form uid/pass -> uid/sig cookies
  GET  {list}?problem_type=CTF  challenge summaries
  GET  {query}?pid=...          challenge detail using desc/tag fields
  GET  {download}/<filename>    attachment bytes
  POST {submit}                 form pid/flag

The endpoint paths and base URL are command-line options so the same service
can test a contest whose API changes between rounds.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import mimetypes
import re
import signal
import sys
import threading
from dataclasses import dataclass, field
from http import HTTPStatus
from http.cookies import SimpleCookie
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any
from urllib.parse import parse_qs, quote, unquote, urlparse

LOGIN_SALT = "ebc49f119ffc96b22a4e6994a99175b5"
DEFAULT_FIXTURE = Path(__file__).resolve().parent / "fixtures" / "contest" / "challenges.json"


def login_digest(uid: str, password: str) -> str:
    inner = hashlib.md5(uid.lower().encode()).hexdigest().encode()
    return hashlib.md5(inner + LOGIN_SALT.encode() + password.encode()).hexdigest()


def read_json(path: Path) -> dict[str, Any]:
    return json.loads(path.read_text(encoding="utf-8"))


@dataclass
class MockConfig:
    host: str
    port: int
    base_url: str
    uid: str
    password: str
    fixture: Path
    downloads: Path
    login_path: str = "/api/login"
    list_path: str = "/api/challenge/list"
    query_path: str = "/api/challenge/query"
    submit_path: str = "/api/challenge/submit_flag"
    download_path: str = "/download"
    problem_type: str = "CTF"
    stats_file: Path | None = None
    challenges: dict[str, dict[str, Any]] = field(default_factory=dict)
    mock_flags: dict[str, str] = field(default_factory=dict)


class State:
    def __init__(self) -> None:
        self.lock = threading.Lock()
        self.login_calls = 0
        self.list_calls = 0
        self.query_calls = 0
        self.download_calls = 0
        self.submit_calls = 0
        self.submitted_flags: list[str] = []
        self.solved: dict[str, str] = {}

    def as_dict(self) -> dict[str, Any]:
        with self.lock:
            return {
                "login_calls": self.login_calls,
                "list_calls": self.list_calls,
                "query_calls": self.query_calls,
                "download_calls": self.download_calls,
                "submit_calls": self.submit_calls,
                "submitted_flags": list(self.submitted_flags),
                "solved": dict(self.solved),
            }


class Handler(BaseHTTPRequestHandler):
    server_version = "CobbleMockPlatform/1.0"

    @property
    def cfg(self) -> MockConfig:
        return self.server.cfg  # type: ignore[attr-defined]

    @property
    def state(self) -> State:
        return self.server.state  # type: ignore[attr-defined]

    def log_message(self, fmt: str, *args: Any) -> None:
        if getattr(self.server, "verbose", False):  # type: ignore[attr-defined]
            super().log_message(fmt, *args)

    def _read_form(self) -> dict[str, list[str]]:
        length = int(self.headers.get("Content-Length", "0"))
        raw = self.rfile.read(length).decode("utf-8", "replace")
        return parse_qs(raw, keep_blank_values=True)

    def _json(self, obj: Any, status: int = 200, cookies: list[str] | None = None) -> None:
        body = json.dumps(obj, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        for cookie in cookies or []:
            self.send_header("Set-Cookie", cookie)
        self.end_headers()
        self.wfile.write(body)

    def _authorized(self) -> bool:
        cookie = SimpleCookie()
        try:
            cookie.load(self.headers.get("Cookie", ""))
        except Exception:
            return False
        uid = cookie.get("uid")
        sig = cookie.get("sig")
        return bool(uid and sig and uid.value == self.cfg.uid and sig.value == "mock-session")

    def _require_auth(self) -> bool:
        if self._authorized():
            return True
        self._json({"err": "login_required", "msg": "login required"})
        return False

    def do_POST(self) -> None:  # noqa: N802
        path = urlparse(self.path).path
        if path == self.cfg.login_path:
            self._handle_login()
            return
        if path == self.cfg.submit_path:
            self._handle_submit()
            return
        self._json({"err": "not_found"}, HTTPStatus.NOT_FOUND)

    def do_GET(self) -> None:  # noqa: N802
        parsed = urlparse(self.path)
        path = parsed.path
        if path == self.cfg.list_path:
            self._handle_list(parse_qs(parsed.query))
            return
        if path == self.cfg.query_path:
            self._handle_query(parse_qs(parsed.query))
            return
        if path == "/healthz":
            self._json({"ok": True})
            return
        if path == "/__mock/stats":
            self._json(self.state.as_dict())
            return
        if path == "/__mock/flags":
            self._json({"flags": self.cfg.mock_flags})
            return
        if path.startswith(self.cfg.download_path.rstrip("/") + "/"):
            self._handle_download(path)
            return
        self._json({"err": "not_found"}, HTTPStatus.NOT_FOUND)

    def _handle_login(self) -> None:
        with self.state.lock:
            self.state.login_calls += 1
        form = self._read_form()
        uid = form.get("uid", [""])[0]
        digest = form.get("pass", [""])[0]
        if uid != self.cfg.uid or digest != login_digest(self.cfg.uid, self.cfg.password):
            self._json({"err": "invalid_param", "msg": "bad uid or password digest"})
            return
        self._json(
            {"err": None, "msg": "success", "uid": uid, "sig": "mock-session"},
            cookies=[
                f"uid={quote(uid)}; Max-Age=172800; Path=/; HttpOnly",
                "sig=mock-session; Max-Age=172800; Path=/; HttpOnly",
            ],
        )

    def _handle_list(self, query: dict[str, list[str]]) -> None:
        with self.state.lock:
            self.state.list_calls += 1
        if not self._require_auth():
            return
        problem_type = query.get("problem_type", [self.cfg.problem_type])[0]
        if problem_type != self.cfg.problem_type:
            self._json({"err": "invalid_param", "msg": f"problem_type={problem_type}"})
            return
        problems = []
        for c in self.cfg.challenges.values():
            problems.append({
                "title": c.get("title", ""),
                "desc": c.get("desc", ""),
                "score": c.get("score", 0),
                "tag": c.get("tag", c.get("tags", [])),
                "total_solved": 0,
                "pid": c["pid"],
                "already_solved": c["pid"] in self.state.solved,
                "solved_nth": 0 if c["pid"] in self.state.solved else None,
            })
        self._json({"err": None, "msg": "success", "problems": problems})

    def _handle_query(self, query: dict[str, list[str]]) -> None:
        with self.state.lock:
            self.state.query_calls += 1
        if not self._require_auth():
            return
        pid = query.get("pid", [""])[0]
        challenge = self.cfg.challenges.get(pid)
        if challenge is None:
            self._json({"err": "not_found", "msg": f"unknown pid {pid}"})
            return
        out = dict(challenge)
        desc = self._rewrite_download_links(str(out.get("desc", "")))
        out["desc"] = desc
        out["pid"] = pid
        out["enable_submit_flag"] = bool(out.get("enable_submit_flag", True))
        out["already_solved"] = pid in self.state.solved
        out.pop("mock_flag", None)
        out.pop("expected_flags", None)
        out.pop("attachment", None)
        self._json(out)

    def _handle_submit(self) -> None:
        with self.state.lock:
            self.state.submit_calls += 1
        if not self._require_auth():
            return
        form = self._read_form()
        pid = form.get("pid", [""])[0]
        flag = form.get("flag", [""])[0]
        with self.state.lock:
            self.state.submitted_flags.append(flag)
        challenge = self.cfg.challenges.get(pid)
        if challenge is None:
            self._json({"err": "not_found", "score": 0, "msg": "unknown problem"})
            return
        if pid in self.state.solved:
            self._json({"err": "already_solved", "score": 0, "msg": "flag accpeted! But you have already solved this problem before"})
            return
        accepted = {self.cfg.mock_flags[pid], *challenge.get("expected_flags", [])}
        if flag not in accepted:
            self._json({"err": "wrong_flag", "score": 0, "msg": "wrong flag"})
            return
        with self.state.lock:
            self.state.solved[pid] = flag
        self._json({"err": None, "score": int(challenge.get("score", 0)), "msg": "flag accepted"})

    def _handle_download(self, path: str) -> None:
        if not self._require_auth():
            return
        name = unquote(path[len(self.cfg.download_path.rstrip("/")) + 1 :]).strip()
        if not name or "/" in name or name in {".", ".."}:
            self._json({"err": "not_found"}, HTTPStatus.NOT_FOUND)
            return
        root = self.cfg.downloads.resolve()
        target = (root / name).resolve()
        if target.parent != root or not target.is_file():
            self._json({"err": "not_found"}, HTTPStatus.NOT_FOUND)
            return
        with self.state.lock:
            self.state.download_calls += 1
        data = target.read_bytes()
        content_type = mimetypes.guess_type(target.name)[0] or "application/octet-stream"
        self.send_response(HTTPStatus.OK)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def _rewrite_download_links(self, desc: str) -> str:
        replacement = self.cfg.base_url.rstrip("/") + self.cfg.download_path.rstrip("/") + "/"
        return re.sub(r"https?://[^/\s)]+/download/", replacement, desc)


class Server(ThreadingHTTPServer):
    daemon_threads = True

    def __init__(self, address: tuple[str, int], cfg: MockConfig, verbose: bool) -> None:
        super().__init__(address, Handler)
        self.cfg = cfg
        self.state = State()
        self.verbose = verbose


def parse_args() -> argparse.Namespace:
    p = argparse.ArgumentParser(description="Mock the archived CTF platform API")
    p.add_argument("--host", default="127.0.0.1")
    p.add_argument("--port", type=int, default=18080)
    p.add_argument("--base-url", help="base URL advertised in rewritten attachment links")
    p.add_argument("--uid", default="cobble")
    p.add_argument("--password", default="pw")
    p.add_argument("--fixture", type=Path, default=DEFAULT_FIXTURE)
    p.add_argument("--downloads", type=Path, help="attachment directory (default: fixture sibling downloads/)")
    p.add_argument("--login-path", default="/api/login")
    p.add_argument("--list-path", default="/api/challenge/list")
    p.add_argument("--query-path", default="/api/challenge/query")
    p.add_argument("--submit-path", default="/api/challenge/submit_flag")
    p.add_argument("--download-path", default="/download")
    p.add_argument("--problem-type", default="CTF")
    p.add_argument("--stats-file", type=Path)
    p.add_argument("--verbose", action="store_true")
    return p.parse_args()


def main() -> int:
    args = parse_args()
    fixture = args.fixture.resolve()
    docs = read_json(fixture)
    challenges = {c["pid"]: c for c in docs.get("challenges", [])}
    if not challenges:
        raise SystemExit(f"no challenges in {fixture}")
    downloads = (args.downloads or fixture.parent / "downloads").resolve()
    if not downloads.is_dir():
        raise SystemExit(f"downloads directory not found: {downloads}")
    base_url = (args.base_url or f"http://127.0.0.1:{args.port}").rstrip("/")
    cfg = MockConfig(
        host=args.host,
        port=args.port,
        base_url=base_url,
        uid=args.uid,
        password=args.password,
        fixture=fixture,
        downloads=downloads,
        login_path=args.login_path,
        list_path=args.list_path,
        query_path=args.query_path,
        submit_path=args.submit_path,
        download_path=args.download_path,
        problem_type=args.problem_type,
        stats_file=args.stats_file,
        challenges=challenges,
        mock_flags={pid: c["mock_flag"] for pid, c in challenges.items() if c.get("mock_flag")},
    )
    server = Server((cfg.host, cfg.port), cfg, args.verbose)

    def stop(_signum: int, _frame: Any) -> None:
        threading.Thread(target=server.shutdown, daemon=True).start()

    signal.signal(signal.SIGINT, stop)
    signal.signal(signal.SIGTERM, stop)
    print(f"MOCK_PLATFORM_READY http://{cfg.host}:{cfg.port}", flush=True)
    print("mock flags: " + json.dumps(cfg.mock_flags, ensure_ascii=False), flush=True)
    try:
        server.serve_forever()
    finally:
        stats = server.state.as_dict()
        if cfg.stats_file:
            cfg.stats_file.write_text(json.dumps(stats, ensure_ascii=False, indent=2), encoding="utf-8")
        print(json.dumps(stats, ensure_ascii=False), file=sys.stderr, flush=True)
        server.server_close()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

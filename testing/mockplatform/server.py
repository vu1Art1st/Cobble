"""HTTP implementation of the contest-platform contract."""

from __future__ import annotations

import hashlib
import json
import mimetypes
import re
from dataclasses import dataclass
from http import HTTPStatus
from http.cookies import SimpleCookie
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any
from urllib.parse import parse_qs, quote, unquote, urlparse

from testing.mockplatform.scenario import RoundScenario
from testing.mockplatform.scheduler import Phase, Scheduler, SchedulerSnapshot
from testing.mockplatform.stats import Stats


LOGIN_SALT = "ebc49f119ffc96b22a4e6994a99175b5"


def login_digest(uid: str, password: str) -> str:
    inner = hashlib.md5(uid.lower().encode()).hexdigest().encode()
    return hashlib.md5(inner + LOGIN_SALT.encode() + password.encode()).hexdigest()


@dataclass
class MockConfig:
    base_url: str
    uid: str
    password: str
    downloads: Path
    login_path: str
    list_path: str
    query_path: str
    submit_path: str
    download_path: str
    problem_type: str
    scenario: object
    scheduler: Scheduler
    stats_file: Path | None = None


class Handler(BaseHTTPRequestHandler):
    server_version = "CobbleMockPlatform/2.0"

    @property
    def cfg(self) -> MockConfig:
        return self.server.cfg  # type: ignore[attr-defined]

    @property
    def stats(self) -> Stats:
        return self.server.stats  # type: ignore[attr-defined]

    @property
    def scheduler(self) -> Scheduler:
        return self.server.cfg.scheduler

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

    def _snapshot(self) -> SchedulerSnapshot:
        return self.scheduler.snapshot()

    def _active_round(self) -> RoundScenario | None:
        return self.scheduler.active_round()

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
        parsed = urlparse(self.path)
        path = parsed.path
        if path == self.cfg.login_path:
            self._handle_login()
            return
        if path == self.cfg.submit_path:
            self._handle_submit()
            return
        if path == "/__mock/advance":
            self._handle_advance(parse_qs(parsed.query))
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
        if path == "/__mock/phase":
            self._json(self._snapshot().as_dict())
            return
        if path == "/__mock/stats":
            self._json(self.stats.as_dict())
            return
        if path == "/__mock/flags":
            self._json({"flags": self.cfg.scenario.mock_flags})
            return
        if path == "/__mock/advance":
            self._handle_advance(parse_qs(parsed.query))
            return
        if path.startswith(self.cfg.download_path.rstrip("/") + "/"):
            self._handle_download(path)
            return
        self._json({"err": "not_found"}, HTTPStatus.NOT_FOUND)

    def _handle_login(self) -> None:
        snapshot = self._snapshot()
        self.stats.record_call("login_calls", snapshot)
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
        snapshot = self._snapshot()
        self.stats.record_call("list_calls", snapshot)
        if not self._require_auth():
            return
        problem_type = query.get("problem_type", [self.cfg.problem_type])[0]
        if problem_type != self.cfg.problem_type:
            self._json({"err": "invalid_param", "msg": f"problem_type={problem_type}"})
            return
        active = self._active_round()
        problems: list[dict[str, Any]] = []
        if active is not None:
            for challenge in active.challenges:
                pid = str(challenge["pid"])
                solved = self.stats.is_solved(pid)
                problems.append({
                    "title": challenge.get("title", ""),
                    "desc": challenge.get("desc", ""),
                    "score": challenge.get("score", 0),
                    "tag": challenge.get("tag", challenge.get("tags", [])),
                    "total_solved": challenge.get("total_solved", 0),
                    "pid": pid,
                    "already_solved": solved,
                    "solved_nth": 0 if solved else None,
                })
        self._json({"err": None, "msg": "success", "problems": problems})

    def _handle_query(self, query: dict[str, list[str]]) -> None:
        snapshot = self._snapshot()
        self.stats.record_call("query_calls", snapshot)
        if not self._require_auth():
            return
        pid = query.get("pid", [""])[0]
        active = self._active_round()
        if active is None:
            self._json({"err": "round_not_active", "msg": "round is not in the running phase"})
            return
        challenge = active.challenge_by_pid(pid)
        if challenge is None:
            self._json({"err": "not_found", "msg": f"unknown pid {pid}"})
            return
        out = dict(challenge)
        out["desc"] = self._rewrite_download_links(str(out.get("desc", "")))
        out["pid"] = pid
        out["enable_submit_flag"] = bool(out.get("enable_submit_flag", True))
        out["already_solved"] = self.stats.is_solved(pid)
        out.pop("mock_flag", None)
        out.pop("expected_flags", None)
        out.pop("attachment", None)
        self._json(out)

    def _handle_submit(self) -> None:
        snapshot = self._snapshot()
        if not self._require_auth():
            self.stats.record_call("submit_calls", snapshot)
            return
        form = self._read_form()
        pid = form.get("pid", [""])[0]
        flag = form.get("flag", [""])[0]
        if snapshot.phase == Phase.DEBUG:
            self.stats.record_submission(pid, flag, "round_not_started", snapshot)
            self._json({"err": "round_not_started", "score": 0, "msg": "round has not started"})
            return
        if snapshot.phase == Phase.ENDED:
            self.stats.record_submission(pid, flag, "round_ended", snapshot)
            self._json({"err": "round_ended", "score": 0, "msg": "round has ended"})
            return
        active = self._active_round()
        challenge = active.challenge_by_pid(pid) if active is not None else None
        if challenge is None:
            self.stats.record_submission(pid, flag, "not_found", snapshot)
            self._json({"err": "not_found", "score": 0, "msg": "unknown problem"})
            return
        if self.stats.is_solved(pid):
            self.stats.record_submission(pid, flag, "already_solved", snapshot)
            self._json({
                "err": "already_solved",
                "score": 0,
                "msg": "flag accpeted! But you have already solved this problem before",
            })
            return
        accepted = set(challenge.get("expected_flags", []))
        if challenge.get("mock_flag"):
            accepted.add(str(challenge["mock_flag"]))
        if flag not in accepted:
            self.stats.record_submission(pid, flag, "wrong_flag", snapshot)
            self._json({"err": "wrong_flag", "score": 0, "msg": "wrong flag"})
            return
        self.stats.record_submission(pid, flag, "accepted", snapshot)
        self._json({"err": None, "score": int(challenge.get("score", 0)), "msg": "flag accepted"})

    def _handle_download(self, path: str) -> None:
        snapshot = self._snapshot()
        self.stats.record_call("download_calls", snapshot)
        if not self._require_auth():
            return
        active = self._active_round()
        if active is None:
            self._json({"err": "round_not_active", "msg": "round is not in the running phase"})
            return
        prefix = self.cfg.download_path.rstrip("/") + "/"
        name = unquote(path[len(prefix):]).strip()
        if not name or "/" in name or name in {".", ".."}:
            self._json({"err": "not_found"}, HTTPStatus.NOT_FOUND)
            return
        valid_names = {
            str(challenge["attachment"])
            for challenge in active.challenges
            if challenge.get("attachment")
        }
        if name not in valid_names:
            self._json({"err": "not_found"}, HTTPStatus.NOT_FOUND)
            return
        root = self.cfg.downloads.resolve()
        target = (root / name).resolve()
        if target.parent != root or not target.is_file():
            self._json({"err": "not_found"}, HTTPStatus.NOT_FOUND)
            return
        data = target.read_bytes()
        content_type = mimetypes.guess_type(target.name)[0] or "application/octet-stream"
        self.send_response(HTTPStatus.OK)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def _handle_advance(self, query: dict[str, list[str]]) -> None:
        if self.headers.get("Content-Type", "").startswith("application/x-www-form-urlencoded"):
            query.update(self._read_form())
        raw = query.get("seconds", [""])[0]
        if not raw:
            self._json({"err": "invalid_param", "msg": "seconds is required"}, HTTPStatus.BAD_REQUEST)
            return
        try:
            seconds = float(raw)
        except ValueError:
            self._json({"err": "invalid_param", "msg": "seconds must be numeric"}, HTTPStatus.BAD_REQUEST)
            return
        if seconds < 0:
            self._json({"err": "invalid_param", "msg": "seconds must be >= 0"}, HTTPStatus.BAD_REQUEST)
            return
        self._json(self.scheduler.advance(seconds).as_dict())

    def _rewrite_download_links(self, desc: str) -> str:
        replacement = self.cfg.base_url.rstrip("/") + self.cfg.download_path.rstrip("/") + "/"
        return re.sub(r"https?://[^/\s)]+/download/", replacement, desc)


class MockPlatformServer(ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = True

    def __init__(
        self,
        address: tuple[str, int],
        cfg: MockConfig,
        stats: Stats | None = None,
        verbose: bool = False,
    ) -> None:
        super().__init__(address, Handler)
        self.cfg = cfg
        self.stats = stats or Stats()
        self.verbose = verbose

    def phase(self) -> SchedulerSnapshot:
        return self.cfg.scheduler.snapshot()

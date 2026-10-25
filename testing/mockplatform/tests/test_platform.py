import json
import tempfile
import threading
import unittest
import urllib.parse
import urllib.request
from pathlib import Path

from testing.mockplatform.scenario import load_scenario
from testing.mockplatform.scheduler import Scheduler
from testing.mockplatform.server import MockConfig, MockPlatformServer, login_digest
from testing.mockplatform.stats import Stats


CHALLENGE_A = {
    "pid": "65711f4e2b1c3d4e5f607182",
    "title": "alpha",
    "desc": "Download [alpha.bin](http://example.test/download/alpha.bin)",
    "score": 100,
    "tag": ["misc"],
    "mock_flag": "flag{alpha}",
    "attachment": "alpha.bin",
    "enable_submit_flag": True,
}
CHALLENGE_B = {
    "pid": "65711f4e2b1c3d4e5f607183",
    "title": "beta",
    "desc": "Download [beta.bin](http://example.test/download/beta.bin)",
    "score": 200,
    "tag": ["traffic"],
    "mock_flag": "flag{beta}",
    "attachment": "beta.bin",
    "enable_submit_flag": True,
}


class ScenarioTest(unittest.TestCase):
    def test_loads_rounds_and_chunks_flat_challenges(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            downloads = root / "downloads"
            downloads.mkdir()
            for name in ("alpha.bin", "beta.bin"):
                (downloads / name).write_bytes(name.encode())
            path = root / "rounds.json"
            path.write_text(json.dumps({
                "round_size": 1,
                "debug_seconds": 10,
                "running_seconds": 20,
                "challenges": [CHALLENGE_A, CHALLENGE_B],
            }), encoding="utf-8")
            scenario = load_scenario(path, downloads)
            self.assertEqual(len(scenario.rounds), 2)
            self.assertEqual(scenario.rounds[0].pids, (CHALLENGE_A["pid"],))
            self.assertEqual(scenario.rounds[1].pids, (CHALLENGE_B["pid"],))
            self.assertEqual(scenario.mock_flags[CHALLENGE_A["pid"]], "flag{alpha}")

    def test_rejects_duplicate_pids_across_rounds(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            downloads = root / "downloads"
            downloads.mkdir()
            (downloads / "alpha.bin").write_bytes(b"alpha")
            path = root / "rounds.json"
            path.write_text(json.dumps({
                "rounds": [
                    {"round_id": "r1", "debug_seconds": 1, "running_seconds": 1, "challenges": [CHALLENGE_A]},
                    {"round_id": "r2", "debug_seconds": 1, "running_seconds": 1, "challenges": [CHALLENGE_A]},
                ]
            }), encoding="utf-8")
            with self.assertRaises(SystemExit):
                load_scenario(path, downloads)


class SchedulerTest(unittest.TestCase):
    def scenario(self, root: Path):
        path = root / "rounds.json"
        path.write_text(json.dumps({
            "rounds": [
                {"round_id": "r1", "debug_seconds": 30, "running_seconds": 60, "challenges": [CHALLENGE_A]},
                {"round_id": "r2", "debug_seconds": 30, "running_seconds": 60, "challenges": [CHALLENGE_B]},
            ]
        }), encoding="utf-8")
        return load_scenario(path, root / "downloads")

    def test_manual_phase_transitions(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "downloads").mkdir()
            (root / "downloads" / "alpha.bin").write_bytes(b"alpha")
            (root / "downloads" / "beta.bin").write_bytes(b"beta")
            scheduler = Scheduler(self.scenario(root), auto=False)
            self.assertEqual(scheduler.snapshot().phase, "debug")
            scheduler.advance(30)
            self.assertEqual(scheduler.snapshot().phase, "running")
            self.assertEqual(scheduler.snapshot().pids, (CHALLENGE_A["pid"],))
            scheduler.advance(60)
            self.assertEqual(scheduler.snapshot().phase, "debug")
            self.assertEqual(scheduler.snapshot().round_id, "r2")
            scheduler.advance(30)
            self.assertEqual(scheduler.snapshot().phase, "running")
            self.assertEqual(scheduler.snapshot().pids, (CHALLENGE_B["pid"],))
            scheduler.advance(60)
            self.assertEqual(scheduler.snapshot().phase, "ended")


class ServerTest(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        self.downloads = self.root / "downloads"
        self.downloads.mkdir()
        for name in ("alpha.bin", "beta.bin"):
            (self.downloads / name).write_bytes(name.encode())
        scenario_path = self.root / "rounds.json"
        scenario_path.write_text(json.dumps({
            "rounds": [
                {
                    "round_id": "r1", "debug_seconds": 10, "running_seconds": 20,
                    "challenges": [CHALLENGE_A],
                },
                {
                    "round_id": "r2", "debug_seconds": 10, "running_seconds": 20,
                    "challenges": [CHALLENGE_B],
                },
            ]
        }), encoding="utf-8")
        self.scenario = load_scenario(scenario_path, self.downloads)
        self.scheduler = Scheduler(self.scenario, auto=False)
        self.server = MockPlatformServer(
            ("127.0.0.1", 0),
            MockConfig(
                base_url="http://127.0.0.1",
                uid="cobble",
                password="pw",
                downloads=self.downloads,
                login_path="/api/login",
                list_path="/api/challenge/list",
                query_path="/api/challenge/query",
                submit_path="/api/challenge/submit_flag",
                download_path="/download",
                problem_type="CTF",
                scenario=self.scenario,
                scheduler=self.scheduler,
            ),
            Stats(),
        )
        self.base_url = f"http://127.0.0.1:{self.server.server_port}"
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def tearDown(self) -> None:
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=5)
        self.tmp.cleanup()

    def request(self, path: str, data: dict | None = None):
        body = None if data is None else urllib.parse.urlencode(data).encode()
        req = urllib.request.Request(
            self.base_url + path,
            data=body,
            headers={"Cookie": self.cookie},
        )
        with urllib.request.urlopen(req) as resp:
            return resp.status, json.loads(resp.read().decode("utf-8"))

    @property
    def cookie(self) -> str:
        if not hasattr(self, "_cookie"):
            body = urllib.parse.urlencode({
                "uid": "cobble",
                "pass": login_digest("cobble", "pw"),
            }).encode()
            req = urllib.request.Request(self.base_url + "/api/login", data=body)
            with urllib.request.urlopen(req) as resp:
                raw = resp.headers.get_all("Set-Cookie") or []
            values = [item.split(";", 1)[0] for item in raw]
            self._cookie = "; ".join(values)
        return self._cookie

    def test_debug_running_and_ended_visibility(self) -> None:
        _, body = self.request("/api/challenge/list?problem_type=CTF")
        self.assertEqual(body["problems"], [])
        _, detail = self.request("/api/challenge/query?pid=" + CHALLENGE_A["pid"])
        self.assertEqual(detail["err"], "round_not_active")

        self.scheduler.advance(10)
        _, listed = self.request("/api/challenge/list?problem_type=CTF")
        self.assertEqual([item["pid"] for item in listed["problems"]], [CHALLENGE_A["pid"]])
        _, detail = self.request("/api/challenge/query?pid=" + CHALLENGE_A["pid"])
        self.assertEqual(detail.get("err"), None)
        self.assertIn("/download/alpha.bin", detail["desc"])
        self.assertNotIn("mock_flag", detail)

        self.scheduler.advance(20)
        _, listed = self.request("/api/challenge/list?problem_type=CTF")
        self.assertEqual(listed["problems"], [])
        _, detail = self.request("/api/challenge/query?pid=" + CHALLENGE_A["pid"])
        self.assertEqual(detail["err"], "round_not_active")

    def test_round_two_exposes_only_new_pid(self) -> None:
        self.scheduler.advance(50)
        _, listed = self.request("/api/challenge/list?problem_type=CTF")
        self.assertEqual([item["pid"] for item in listed["problems"]], [CHALLENGE_B["pid"]])
        _, old = self.request("/api/challenge/query?pid=" + CHALLENGE_A["pid"])
        self.assertEqual(old["err"], "not_found")

    def test_submit_and_download_during_running(self) -> None:
        self.scheduler.advance(10)
        _, wrong = self.request("/api/challenge/submit_flag", {
            "pid": CHALLENGE_A["pid"], "flag": "flag{wrong}",
        })
        self.assertEqual(wrong["err"], "wrong_flag")
        _, accepted = self.request("/api/challenge/submit_flag", {
            "pid": CHALLENGE_A["pid"], "flag": "flag{alpha}",
        })
        self.assertEqual(accepted["err"], None)
        self.assertEqual(accepted["score"], 100)

        req = urllib.request.Request(
            self.base_url + "/download/alpha.bin",
            headers={"Cookie": self.cookie},
        )
        with urllib.request.urlopen(req) as resp:
            self.assertEqual(resp.read(), b"alpha.bin")

        _, stats = self.request("/__mock/stats")
        self.assertEqual(stats["rounds"]["r1"]["submit_calls"], 2)
        self.assertEqual(stats["solved"][CHALLENGE_A["pid"]], "flag{alpha}")

    def test_submit_rejected_outside_running(self) -> None:
        _, before = self.request("/api/challenge/submit_flag", {
            "pid": CHALLENGE_A["pid"], "flag": "flag{alpha}",
        })
        self.assertEqual(before["err"], "round_not_started")
        self.scheduler.advance(80)
        _, ended = self.request("/api/challenge/submit_flag", {
            "pid": CHALLENGE_A["pid"], "flag": "flag{alpha}",
        })
        self.assertEqual(ended["err"], "round_ended")

    def test_manual_advance_endpoint(self) -> None:
        _, phase = self.request("/__mock/advance?seconds=10")
        self.assertEqual(phase["phase"], "running")
        self.assertEqual(phase["round_id"], "r1")


if __name__ == "__main__":
    unittest.main()

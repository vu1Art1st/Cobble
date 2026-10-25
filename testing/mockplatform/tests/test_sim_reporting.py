import json
import tempfile
import unittest
from pathlib import Path

from scripts.sim_competition import find_issues


class SimReportingTest(unittest.TestCase):
    def summary(self, root: Path, pids: list[str], submissions: list[dict[str, str]]) -> dict:
        audit = root / "model-calls.jsonl"
        audit.write_text("", encoding="utf-8")
        return {
            "agent": {"returncode": 0},
            "pids": pids,
            "platform": {
                "query_calls": len(pids),
                "download_calls": len(pids),
                "submissions": submissions,
            },
            "artifacts": {"model_calls": str(audit)},
        }

    def test_reports_exact_partially_unaccepted_pids(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            summary = self.summary(
                Path(tmp),
                ["p1", "p2"],
                [{"pid": "p1", "flag": "flag{one}", "outcome": "accepted"}],
            )
            issues = find_issues(summary)
        self.assertIn("no accepted flag for: p2", issues)

    def test_ignores_model_error_followed_by_successful_retry(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            summary = self.summary(
                Path(tmp),
                ["p1"],
                [{"pid": "p1", "flag": "flag{one}", "outcome": "accepted"}],
            )
            audit = Path(summary["artifacts"]["model_calls"])
            records = [
                {"user": "## Challenge p1", "error": "gateway: transient"},
                {"user": "## Challenge p1", "response": "{}"},
            ]
            audit.write_text(
                "".join(json.dumps(item) + "\n" for item in records),
                encoding="utf-8",
            )
            issues = find_issues(summary)
        self.assertFalse(any("model calls failed" in issue for issue in issues))


if __name__ == "__main__":
    unittest.main()

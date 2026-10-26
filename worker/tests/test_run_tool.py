import os
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "worker"))

from handlers import run_tool  # noqa: E402


class ToolContractTests(unittest.TestCase):
    def test_actual_manifest_declares_output_and_schema(self):
        manifest = run_tool.load_manifest(ROOT / "tools" / "manifest.json")
        self.assertTrue(manifest["tools"])
        for name, tool in manifest["tools"].items():
            self.assertGreater(tool.get("max_output_bytes", 0), 0, name)
            self.assertGreater(tool.get("max_memory_mb", 0), 0, name)
            self.assertGreater(tool.get("timeout_s", 0), 0, name)
            schema = tool.get("input_schema") or {}
            self.assertEqual(schema.get("type"), "object", name)
            properties = schema.get("properties") or {}
            for required in schema.get("required") or []:
                self.assertIn(required, properties, name)

    def test_actual_manifest_commands_are_project_anchored(self):
        manifest = run_tool.load_manifest(ROOT / "tools" / "manifest.json")
        project_root = ROOT.resolve()
        for name, tool in manifest["tools"].items():
            command = tool.get("command") or []
            self.assertTrue(command, name)
            executable = Path(command[0])
            self.assertTrue(executable.is_absolute(), f"{name}: {executable}")
            self.assertTrue(executable.exists(), f"{name}: {executable}")
            self.assertTrue(executable.relative_to(project_root).parts, name)

    def test_manifest_tool_runs_from_round_workdir(self):
        with tempfile.TemporaryDirectory() as tmp:
            workdir = Path(tmp)
            sample = workdir / "sample.bin"
            sample.write_bytes(b"MZ\x00cobble\x00")
            old_cwd = Path.cwd()
            old_root = os.environ.get("COBBLE_ROOT")
            old_manifest = os.environ.get("COBBLE_TOOLS_MANIFEST")
            old_workdir = os.environ.get("COBBLE_WORKDIR")
            os.environ["COBBLE_ROOT"] = str(ROOT)
            os.environ["COBBLE_TOOLS_MANIFEST"] = "tools/manifest.json"
            os.environ["COBBLE_WORKDIR"] = str(workdir)
            os.chdir(workdir)
            try:
                result = run_tool.run("file", {"path": "sample.bin"})
            finally:
                os.chdir(old_cwd)
                for key, value in (
                    ("COBBLE_ROOT", old_root),
                    ("COBBLE_TOOLS_MANIFEST", old_manifest),
                    ("COBBLE_WORKDIR", old_workdir),
                ):
                    if value is None:
                        os.environ.pop(key, None)
                    else:
                        os.environ[key] = value
            self.assertEqual(result["status"], "ok", result)
            self.assertEqual(result["exit_code"], 0)

    def test_schema_rejects_missing_unknown_and_bad_enum(self):
        tool = {
            "name": "probe",
            "input_schema": {
                "type": "object",
                "additionalProperties": False,
                "required": ["path", "mode"],
                "properties": {
                    "path": {"type": "string"},
                    "mode": {"type": "string", "enum": ["a", "b"]},
                },
            },
        }
        with self.assertRaisesRegex(ValueError, "missing required"):
            run_tool.validate_params(tool, {"path": "x"})
        with self.assertRaisesRegex(ValueError, "unknown field"):
            run_tool.validate_params(tool, {"path": "x", "mode": "a", "extra": 1})
        with self.assertRaisesRegex(ValueError, "must be one of"):
            run_tool.validate_params(tool, {"path": "x", "mode": "c"})
        run_tool.validate_params(tool, {"path": "x", "mode": "a"})

    def test_capture_hard_caps_both_streams(self):
        code = "import sys; sys.stdout.write('x'*10000); sys.stderr.write('y'*10000)"
        exit_code, stdout, stderr, timed_out, out_truncated, err_truncated = run_tool._run_capture(
            [sys.executable, "-c", code], 5, 128
        )
        self.assertEqual(exit_code, 0)
        self.assertFalse(timed_out)
        self.assertTrue(out_truncated)
        self.assertTrue(err_truncated)
        self.assertEqual(len(stdout), 128)
        self.assertEqual(len(stderr), 128)


if __name__ == "__main__":
    unittest.main()

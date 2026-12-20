import os
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "worker"))

from handlers import run_tool  # noqa: E402


_TOOLCHAIN_READY = (ROOT / "tools" / "bin" / "file").exists()


class ToolContractTests(unittest.TestCase):
    @unittest.skipUnless(_TOOLCHAIN_READY, "offline toolchain not installed (run ./tools-install.sh)")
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

    @unittest.skipUnless(_TOOLCHAIN_READY, "offline toolchain not installed (run ./tools-install.sh)")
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

    @unittest.skipUnless(_TOOLCHAIN_READY, "offline toolchain not installed (run ./tools-install.sh)")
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

    def test_curl_returns_body_and_disables_redirects(self):
        argv = run_tool._argv_curl({"url": "http://127.0.0.1:1/x", "method": "GET"})
        self.assertIn("-i", argv)
        self.assertNotIn("-o", argv)
        self.assertNotIn("/dev/null", argv)
        self.assertIn("--max-redirs", argv)
        self.assertEqual(argv[argv.index("--max-redirs") + 1], "0")
        self.assertEqual(argv[-1], "http://127.0.0.1:1/x")
        post = run_tool._argv_curl({"url": "http://127.0.0.1:1/x", "method": "POST", "data": "a=1"})
        self.assertIn("POST", post)
        self.assertIn("--data-binary", post)

    def test_python_script_timeout_matches_manifest_and_override(self):
        with tempfile.TemporaryDirectory() as tmp:
            workdir = Path(tmp)
            old_workdir = os.environ.get("COBBLE_WORKDIR")
            os.environ["COBBLE_WORKDIR"] = str(workdir)
            original = run_tool._run_capture
            seen = {}

            def fake_capture(argv, timeout_s, max_bytes, **kwargs):
                seen["timeout_s"] = timeout_s
                return 0, b"ok", b"", False, False, False

            run_tool._run_capture = fake_capture
            tool = {
                "name": "python_script", "command": [sys.executable],
                "timeout_s": 300, "max_memory_mb": 200, "max_output_bytes": 4096,
            }
            try:
                run_tool._run_python_script({"code": "print(1)"}, tool, "t-default")
                self.assertEqual(seen["timeout_s"], 300)
                run_tool._run_python_script({"code": "print(1)", "timeout_s": 5}, tool, "t-small")
                self.assertEqual(seen["timeout_s"], 5)
                run_tool._run_python_script({"code": "print(1)", "timeout_s": 9999}, tool, "t-large")
                self.assertEqual(seen["timeout_s"], 300)
            finally:
                run_tool._run_capture = original
                if old_workdir is None:
                    os.environ.pop("COBBLE_WORKDIR", None)
                else:
                    os.environ["COBBLE_WORKDIR"] = old_workdir

    def test_worker_write_root_confines_extraction_destinations(self):
        with tempfile.TemporaryDirectory() as tmp:
            session = Path(tmp)
            (session / "workspace").mkdir()
            (session / "uploads").mkdir()
            old_workdir = os.environ.get("COBBLE_WORKDIR")
            old_write = os.environ.get("COBBLE_WRITE_ROOT")
            os.environ["COBBLE_WORKDIR"] = str(session)
            os.environ["COBBLE_WRITE_ROOT"] = str(session / "workspace")
            try:
                self.assertTrue(str(run_tool._safe_write_path("workspace/out.txt")).startswith(str((session / "workspace").resolve())))
                with self.assertRaisesRegex(ValueError, "escapes workspace"):
                    run_tool._safe_write_path("uploads/evil.txt")
                with self.assertRaisesRegex(ValueError, "escapes workspace"):
                    run_tool._safe_write_path("../outside.txt")
                # Reads remain allowed inside the workdir (uploads + workspace).
                self.assertTrue(str(run_tool._safe_path("uploads/read-me.txt")).startswith(str((session / "uploads").resolve())))
            finally:
                for key, value in (("COBBLE_WORKDIR", old_workdir), ("COBBLE_WRITE_ROOT", old_write)):
                    if value is None:
                        os.environ.pop(key, None)
                    else:
                        os.environ[key] = value


if __name__ == "__main__":

    unittest.main()

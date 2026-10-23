from __future__ import annotations

import os
import tempfile
import unittest
from pathlib import Path

from worker.handlers.run_tool import _argv_objdump, _argv_radare2, _argv_strings


class ArgvBuilderTests(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.path = Path(self._tmp.name) / "sample.exe"
        self.path.write_bytes(b"MZ")
        self._old = os.environ.get("COBBLE_WORKDIR")
        os.environ["COBBLE_WORKDIR"] = self._tmp.name

    def tearDown(self) -> None:
        if self._old is None:
            os.environ.pop("COBBLE_WORKDIR", None)
        else:
            os.environ["COBBLE_WORKDIR"] = self._old
        self._tmp.cleanup()

    def test_objdump_modes(self) -> None:
        path = str(self.path)
        self.assertEqual(_argv_objdump({"path": "sample.exe", "mode": "headers"}), ["-x", path])
        self.assertEqual(_argv_objdump({"path": "sample.exe", "mode": "section-headers"}), ["-h", path])
        self.assertEqual(_argv_objdump({"path": "sample.exe", "mode": "private-headers"}), ["-p", path])
        self.assertEqual(
            _argv_objdump({"path": "sample.exe", "mode": "disassemble", "intel": True}),
            ["-d", "-M", "intel", path],
        )
        self.assertEqual(
            _argv_objdump({"path": "sample.exe", "mode": "disassemble", "section": ".text", "function": "vuln"}),
            ["-d", "-j", ".text", "--disassemble=vuln", path],
        )
        self.assertEqual(
            _argv_objdump({"path": "sample.exe", "mode": "section-bytes", "section": ".rdata"}),
            ["-s", "-j", ".rdata", path],
        )

    def test_strings_encoding_and_min_length(self) -> None:
        path = str(self.path)
        self.assertEqual(
            _argv_strings({"path": "sample.exe", "min_length": 4, "encoding": "el", "all": True, "offsets": True}),
            ["-a", "-n", "4", "-e", "l", "-t", "x", path],
        )
        self.assertEqual(_argv_strings({"path": "sample.exe", "min_len": 3}), ["-n", "3", path])

    def test_radare2_accepts_schema_array(self) -> None:
        path = str(self.path)
        self.assertEqual(
            _argv_radare2({"path": "sample.exe", "commands": ["izz", "aa;afl"]}),
            ["-c", "izz;aa;afl", path],
        )


if __name__ == "__main__":
    unittest.main()

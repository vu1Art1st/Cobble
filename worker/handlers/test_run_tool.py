from __future__ import annotations

import os
import tempfile
import unittest
from pathlib import Path

from worker.handlers import log_adapter, scapy_adapter
from worker.handlers.run_tool import (
    _argv_binwalk,
    _argv_curl,
    _argv_ghidra,
    _argv_objdump,
    _argv_rabin2,
    _argv_radare2,
    _argv_readelf,
    _argv_strings,
    _argv_tshark,
    _argv_upx,
    _argv_xxd,
    _deobfuscate_text,
    run,
)


class ArgvBuilderTests(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name)
        self.path = self.root / "sample.exe"
        self.path.write_bytes(b"MZ\x00abc\x00flag{test}\x00")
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
            _argv_objdump({"path": "sample.exe", "mode": "section-bytes", "section": ".rdata"}),
            ["-s", "-j", ".rdata", path],
        )

    def test_strings_contract(self) -> None:
        path = str(self.path)
        self.assertEqual(
            _argv_strings({"path": "sample.exe", "min_length": 4, "encoding": "el", "all": True, "offsets": True}),
            ["-a", "-n", "4", "-e", "l", "-t", "x", path],
        )
        self.assertEqual(_argv_strings({"path": "sample.exe", "min_len": 3}), ["-n", "3", path])

    def test_readelf_rabin2_and_radare2(self) -> None:
        path = str(self.path)
        self.assertEqual(_argv_readelf({"path": "sample.exe", "mode": "headers"}), ["-h", path])
        self.assertEqual(_argv_readelf({"path": "sample.exe", "mode": "notes"}), ["-n", path])
        self.assertEqual(_argv_rabin2({"path": "sample.exe", "mode": "info"}), ["-I", path])
        self.assertEqual(_argv_rabin2({"path": "sample.exe", "mode": "exports"}), ["-E", path])
        self.assertEqual(
            _argv_radare2({"path": "sample.exe", "commands": ["izz", "aa;afl"]}),
            ["-c", "izz;aa;afl", path],
        )
        self.assertEqual(
            _argv_radare2({"path": "sample.exe", "commands": ["aaa; axt @ str.Correct_Serial_"]}),
            ["-c", "aaa;axt @ str.Correct_Serial_", path],
        )
        self.assertEqual(
            _argv_radare2({"path": "sample.exe", "commands": ["axt @ str.Correct_Serial!"]}),
            ["-c", "axt @ str.Correct_Serial!", path],
        )
        with self.assertRaises(ValueError):
            _argv_radare2({"path": "sample.exe", "commands": ["!sh"]})

    def test_ghidra_exporter_contract(self) -> None:
        argv = _argv_ghidra({"path": "sample.exe", "export": "pseudocode", "functions": ["main", "0x401000"]})
        self.assertEqual(argv[0], str(self.path))
        self.assertIn("-postScript", argv)
        self.assertIn("CobbleExport.java", argv)
        self.assertIn("main,0x401000", argv)

    def test_decode_numbered_hex_fragments(self) -> None:
        text = "\n".join([
            "03.69735f6e6f745f.exfil.lab.test",
            "01.666c61677b646e735f.exfil.lab.test",
            "04.7365637572657d.exfil.lab.test",
            "02.74756e6e336c5f.exfil.lab.test",
        ])
        flags, _ = _deobfuscate_text(text)
        self.assertIn("flag{dns_tunn3l_is_not_secure}", flags)

    def test_upx_binwalk_xxd_and_curl(self) -> None:
        path = str(self.path)
        self.assertEqual(_argv_upx({"path": "sample.exe", "action": "list"}), ["-l", path])
        unpack = self.root / "unpacked.exe"
        self.assertEqual(
            _argv_upx({"path": "sample.exe", "action": "unpack", "dest": "unpacked.exe"}),
            ["-d", "-o", str(unpack), path],
        )
        extracted = _argv_binwalk({"path": "sample.exe", "mode": "extract", "dest": "out"})
        self.assertEqual(extracted[:3], ["-e", "-C", str(self.root / "out")])
        self.assertEqual(extracted[-1], path)
        self.assertEqual(
            _argv_xxd({"path": "sample.exe", "offset": 16, "length": 8}),
            ["-s", "16", "-l", "8", path],
        )
        post = _argv_curl({
            "url": "http://example.com",
            "method": "POST",
            "headers": ["X-Test: 1"],
            "data": "a=1",
        })
        self.assertIn("-X", post)
        self.assertIn("POST", post)
        self.assertIn("X-Test: 1", post)
        self.assertIn("a=1", post)
        self.assertIn("-I", _argv_curl({"url": "http://example.com", "method": "HEAD"}))

    def test_tshark_frame_range(self) -> None:
        argv = _argv_tshark({"path": "sample.exe", "mode": "display", "frame_range": "1-5,9"})
        self.assertIn("-Y", argv)
        self.assertIn("(((frame.number >= 1 && frame.number <= 5) || frame.number == 9))", argv)

    def test_strings_max_bytes_is_enforced(self) -> None:
        result = run("strings", {"path": "sample.exe", "max_bytes": 1})
        self.assertEqual(result["max_output_bytes"], 1)

    def test_log_adapter_modes_fields_and_top(self) -> None:
        log = self.root / "app.log"
        log.write_text("2026-01-01 10:00:00 user=alice error one\n2026-01-01 10:00:10 user=bob warn two\n", encoding="utf-8")
        result = log_adapter.run({"path": str(log), "mode": "timeline", "fields": ["user"], "top": 1}, "test")
        self.assertEqual(result["mode"], "timeline")
        self.assertEqual(result["top"], 1)
        self.assertTrue(any("field user" in line for line in result["summary"]))

    def test_scapy_adapter_modes(self) -> None:
        from scapy.all import Ether, IP, TCP, Raw, wrpcap

        pcap = self.root / "sample.pcap"
        packet = Ether(dst="00:11:22:33:44:55") / IP(src="10.0.0.1", dst="10.0.0.2") / TCP() / Raw(b"GET / HTTP/1.1\r\nHost: example\r\n")
        wrpcap(str(pcap), [packet])
        result = scapy_adapter.run({"path": str(pcap), "mode": "layers", "max_packets": 1}, "test")
        self.assertEqual(result["mode"], "layers")
        self.assertEqual(result["max_packets"], 1)
        self.assertTrue(any("layers:" in line for line in result["summary"]))


if __name__ == "__main__":
    unittest.main()

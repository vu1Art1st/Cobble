"""Whitelist-enforced tool runner.

Every tool execution must pass four gates:
  1. tool name in tools/manifest.json (whitelist, never bypassed);
  2. argv built by a fixed per-tool builder (no free-form argv);
  3. file params resolved inside the workdir (no /etc/passwd, no traversal);
  4. per-tool RLIMIT_AS/RLIMIT_CPU via preexec_fn (never above the Go seal).

Raw stdout/stderr are persisted to tool-logs/ for audit; the model only
sees the structured summary (facts), capped at 256 KB.
"""

from __future__ import annotations

import hashlib
import json
import os
import re
import resource
import shutil
import subprocess
import time
from pathlib import Path
from typing import Any, Callable

MAX_OUTPUT_BYTES = 256 * 1024
SUMMARY_LINES = 60

FLAG_RE = re.compile(r"(?:flag|FLAG|ctf|CTF)\{[^}\n]{1,200}\}")
DANGEROUS = set("!$`\"';|&<>(){}\n\r")


def _repo_root() -> Path:
    return Path(__file__).resolve().parent.parent.parent


def _manifest_path() -> Path:
    env = os.environ.get("COBBLE_TOOLS_MANIFEST")
    if env:
        return Path(env)
    return _repo_root() / "tools" / "manifest.json"


def _workdir() -> Path:
    env = os.environ.get("COBBLE_WORKDIR")
    root = Path(env) if env else _repo_root()
    return root.resolve()


def load_manifest(path: Path | None = None) -> dict:
    manifest_file = path or _manifest_path()
    with open(manifest_file, encoding="utf-8") as f:
        m = json.load(f)
    tools = {t["name"]: t for t in m.get("tools", [])}
    return {"raw": m, "tools": tools}


def _safe_path(raw: str) -> Path:
    """Resolve a user-supplied path and force it inside the workdir."""
    root = _workdir()
    p = Path(raw)
    if not p.is_absolute():
        p = root / p
    resolved = p.resolve()
    root_resolved = root.resolve()
    try:
        resolved.relative_to(root_resolved)
    except ValueError:
        raise ValueError(f"path escapes workdir: {raw!r}") from None
    return resolved


def _safe_text(value: str, what: str) -> str:
    if any(c in DANGEROUS for c in value):
        raise ValueError(f"unsafe characters in {what}")
    return value


def _argv_file(params: dict) -> list[str]:
    return [str(_safe_path(params["path"]))]


def _argv_strings(params: dict) -> list[str]:
    argv = ["-n", str(params.get("min_len", 6))]
    if params.get("encoding"):
        argv += ["-e", _safe_text(params["encoding"], "encoding")]
    argv.append(str(_safe_path(params["path"])))
    return argv


def _argv_xxd(params: dict) -> list[str]:
    return ["-l", str(int(params.get("max_bytes", 4096))), str(_safe_path(params["path"]))]


READELF_MODES = {"-h", "-l", "-S", "-s", "-d", "-r", "-n", "-x"}


def _argv_readelf(params: dict) -> list[str]:
    mode = params.get("mode", "-h")
    if mode not in READELF_MODES:
        raise ValueError(f"readelf mode not allowed: {mode!r}")
    return [mode, str(_safe_path(params["path"]))]


def _argv_objdump(params: dict) -> list[str]:
    return ["-d", str(_safe_path(params["path"]))]


RABIN2_MODES = {"-I", "-i", "-l", "-s", "-z", "-e", "-E", "-S", "-H"}


def _argv_rabin2(params: dict) -> list[str]:
    mode = params.get("mode", "-I")
    if mode not in RABIN2_MODES:
        raise ValueError(f"rabin2 mode not allowed: {mode!r}")
    return [mode, str(_safe_path(params["path"]))]


def _argv_radare2(params: dict) -> list[str]:
    commands = params.get("commands", "aaa; fl; iI")
    parts = [c.strip() for c in commands.split(";") if c.strip()]
    for c in parts:
        _safe_text(c, "r2 command")
        if ".." in c or "@" in c and "$" in c:
            raise ValueError(f"unsafe r2 command: {c!r}")
    return ["-c", ";".join(parts), str(_safe_path(params["path"]))]


def _argv_tshark(params: dict) -> list[str]:
    argv = ["-r", str(_safe_path(params["path"]))]
    if params.get("display_filter"):
        argv += ["-Y", _safe_text(params["display_filter"], "filter")]
    return argv


def _argv_capinfos(params: dict) -> list[str]:
    return [str(_safe_path(params["path"]))]


def _argv_upx(params: dict) -> list[str]:
    mode = params.get("mode", "-t")
    if mode not in ("-t", "-l", "-d"):
        raise ValueError(f"upx mode must be -t/-l/-d, got {mode!r}")
    return [mode, str(_safe_path(params["path"]))]


def _argv_archive(params: dict) -> list[str]:
    return ["l" if params.get("list_only", True) else "x", str(_safe_path(params["path"]))]


def _argv_tar(params: dict) -> list[str]:
    return ["-tf" if params.get("list_only", True) else "-xf", str(_safe_path(params["path"]))]


def _argv_binwalk(params: dict) -> list[str]:
    return [str(_safe_path(params["path"]))]


def _argv_exiftool(params: dict) -> list[str]:
    return [str(_safe_path(params["path"]))]


def _argv_zbar(params: dict) -> list[str]:
    return ["-q", str(_safe_path(params["path"]))]


def _argv_curl(params: dict) -> list[str]:
    url = _safe_text(params.get("url", ""), "url")
    if not url.startswith(("http://", "https://")):
        raise ValueError("curl only supports http/https")
    return ["-sS", "--max-time", "20", "-o", "/dev/null", "-w", "%{http_code} %{size_download}", url]


def _argv_log_analysis(params: dict) -> list[str]:
    return [str(_safe_path(params["path"]))]


BUILDERS: dict[str, Callable[[dict], list[str]]] = {
    "file": _argv_file,
    "strings": _argv_strings,
    "xxd": _argv_xxd,
    "readelf": _argv_readelf,
    "objdump": _argv_objdump,
    "rabin2": _argv_rabin2,
    "radare2": _argv_radare2,
    "tshark": _argv_tshark,
    "capinfos": _argv_capinfos,
    "upx": _argv_upx,
    "unzip": _argv_archive,
    "seven_zip": _argv_archive,
    "binwalk": _argv_binwalk,
    "exiftool": _argv_exiftool,
    "zbar": _argv_zbar,
    "curl": _argv_curl,
    "log_analysis": _argv_log_analysis,
}

# Python adapters run in-process: the manifest command is informational.
PY_ADAPTERS = {"scapy", "python_crypto", "log_analysis"}


def _seal(mem_mb: int, cpu_s: int) -> Callable[[], None]:
    def apply() -> None:
        # Never raise an inherited hard limit (EPERM); only tighten.
        want = mem_mb * 1024 * 1024
        _, hard_as = resource.getrlimit(resource.RLIMIT_AS)
        if hard_as != resource.RLIM_INFINITY:
            want = min(want, hard_as)
        resource.setrlimit(resource.RLIMIT_AS, (want, want))
        _, hard_cpu = resource.getrlimit(resource.RLIMIT_CPU)
        want_cpu = cpu_s
        if hard_cpu != resource.RLIM_INFINITY:
            want_cpu = min(want_cpu, hard_cpu)
        resource.setrlimit(resource.RLIMIT_CPU, (want_cpu, want_cpu))
    return apply


def _capabilities_one(tool: dict) -> dict:
    cmd = tool["command"][0]
    if tool["name"] in PY_ADAPTERS:
        if tool["name"] == "python_crypto" or tool["name"] == "log_analysis":
            available = True
        else:  # scapy: needs the import at call time
            try:
                import scapy  # noqa: F401
                available = True
            except ImportError:
                available = False
    else:
        available = shutil.which(cmd) is not None or Path(cmd).exists()
    return {"name": tool["name"], "available": available, "command": cmd}


def capabilities(manifest_path: str | None = None) -> dict:
    m = load_manifest(Path(manifest_path) if manifest_path else None)
    return {"tools": [_capabilities_one(t) for t in m["raw"]["tools"]]}


def _normalize(tool: str, stdout: bytes, stderr: bytes) -> list[str]:
    """Turn raw output into a small set of candidate facts."""
    text = stdout.decode("utf-8", "replace")
    facts: list[str] = []
    if tool == "file":
        facts.append(text.strip()[:300])
    lines = text.splitlines()
    facts.append(f"output: {len(lines)} lines, {len(stdout)} bytes")
    flags = FLAG_RE.findall(text)
    if flags:
        facts.append("flag-like strings: " + ", ".join(flags[:5]))
    printable = [l for l in lines if l.strip()][:SUMMARY_LINES]
    facts.append("head: " + " | ".join(l.strip()[:120] for l in printable[:10]))
    if stderr:
        facts.append(f"stderr: {stderr[:500].decode('utf-8', 'replace')!r}")
    return [f for f in facts if f.strip()]


def _write_raw(run_id: str, stdout: bytes, stderr: bytes) -> tuple[Path, Path]:
    logs = _workdir() / "data" / "tool-logs"
    logs.mkdir(parents=True, exist_ok=True)
    out = logs / f"{run_id}.stdout"
    err = logs / f"{run_id}.stderr"
    out.write_bytes(stdout[:MAX_OUTPUT_BYTES])
    err.write_bytes(stderr[:MAX_OUTPUT_BYTES])
    return out, err


def run(tool_name: str, params: dict, manifest_path: str | None = None) -> dict:
    m = load_manifest(Path(manifest_path) if manifest_path else None)
    tool = m["tools"].get(tool_name)
    if tool is None:
        raise ValueError(f"tool not whitelisted: {tool_name!r}")

    mem_mb = int(tool.get("max_memory_mb", 100))
    cpu_s = int(tool.get("timeout_s", 30))
    timeout_s = cpu_s
    run_id = f"{int(time.time() * 1000)}-{tool_name}-{os.getpid()}"

    # Python in-process adapters.
    if tool_name == "python_crypto":
        from . import crypto_adapter
        return crypto_adapter.run(params, run_id)
    if tool_name == "log_analysis":
        from . import log_adapter
        return log_adapter.run(params, run_id)
    if tool_name == "scapy":
        from . import scapy_adapter
        return scapy_adapter.run(params, run_id)

    builder = BUILDERS.get(tool_name)
    if builder is None:
        raise ValueError(f"no safe argv builder for tool {tool_name!r}")
    argv = builder(params)
    base = tool["command"]

    before = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss
    started = time.monotonic()
    try:
        proc = subprocess.run(
            base + argv,
            capture_output=True,
            timeout=timeout_s,
            preexec_fn=_seal(mem_mb, cpu_s),
        )
        exit_code, stdout, stderr = proc.returncode, proc.stdout, proc.stderr
        timed_out = False
        err_msg = None
    except subprocess.TimeoutExpired as exc:
        exit_code, stdout, stderr = 124, exc.stdout or b"", exc.stderr or b""
        timed_out, err_msg = True, f"timeout after {timeout_s}s"
    after = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss
    duration_ms = int((time.monotonic() - started) * 1000)

    out_path, err_path = _write_raw(run_id, stdout, stderr)
    argv_hash = hashlib.sha256(" ".join(base + argv).encode()).hexdigest()[:16]
    result: dict[str, Any] = {
        "tool": tool_name,
        "argv_hash": argv_hash,
        "exit_code": exit_code,
        "timed_out": timed_out,
        "duration_ms": duration_ms,
        "max_rss_kb": max(after, before) if after >= before else after,
        "stdout_bytes": len(stdout),
        "stderr_bytes": len(stderr),
        "stdout_path": str(out_path),
        "stderr_path": str(err_path),
        "summary": _normalize(tool_name, stdout, stderr)[:SUMMARY_LINES],
    }
    if err_msg:
        result["error"] = err_msg
    return result
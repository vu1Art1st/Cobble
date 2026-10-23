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

import base64
import hashlib
import itertools
import json
import os
import re
import resource
import shutil
import subprocess
import time
import urllib.parse
from pathlib import Path
from typing import Any, Callable

from .flag_formats import find_flags

MAX_OUTPUT_BYTES = 256 * 1024
SUMMARY_LINES = 60

DANGEROUS = set("!$`\"';|&<>(){}\n\r")


def _repo_root() -> Path:
    return Path(__file__).resolve().parent.parent.parent


def _tool_root() -> Path:
    return _repo_root() / "tools"


def _script_env() -> dict[str, str]:
    """Expose bundled tools to model-authored scripts without shell wrapping."""
    env = os.environ.copy()
    tool_root = _tool_root()
    env["COBBLE_TOOL_ROOT"] = str(tool_root)
    if os.environ.get("COBBLE_TOOL_PATH_INJECT", "1") != "0":
        bin_dir = tool_root / "bin"
        env["PATH"] = str(bin_dir) + os.pathsep + env.get("PATH", "")
    runtime = _repo_root() / "worker" / "runtime"
    if runtime.is_dir():
        env["PYTHONPATH"] = str(runtime) + os.pathsep + env.get("PYTHONPATH", "")
    return env


def _canonical_contracts() -> bool:
    return os.environ.get("COBBLE_HARNESS_CANONICAL", "1") != "0"


def _result_status(exit_code: int, timed_out: bool, stdout: bytes, stderr: bytes) -> str:
    if timed_out:
        return "tool_error"
    if exit_code != 0:
        return "tool_error"
    if not stdout.strip():
        return "empty_output"
    return "ok"


def _diagnostics(stdout: bytes, stderr: bytes) -> dict[str, Any]:
    text = stderr.decode("utf-8", "replace") if stderr else ""
    lines = [line for line in text.splitlines() if line.strip()]
    return {
        "stderr_lines": len(lines),
        "stderr_tail": lines[-12:],
        "stdout_truncated": len(stdout) > MAX_OUTPUT_BYTES,
        "stderr_truncated": len(stderr) > MAX_OUTPUT_BYTES,
    }


def _manifest_path() -> Path:
    env = os.environ.get("COBBLE_TOOLS_MANIFEST")
    if env:
        return Path(env)
    return _repo_root() / "tools" / "manifest.json"


def _workdir() -> Path:
    env = os.environ.get("COBBLE_WORKDIR")
    root = Path(env) if env else _repo_root() / "var"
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


def _safe_filter(value: str) -> str:
    # TShark filters are passed as one argv element, never through a shell.
    if any(c in "\x00\r\n" for c in value):
        raise ValueError("unsafe control characters in filter")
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
    path = str(_safe_path(params["path"]))
    mode = params.get("mode")
    if _canonical_contracts() and not mode:
        raise ValueError("tshark requires canonical mode")
    mode = mode or "display"
    if mode == "fields":
        fields = params.get("fields")
        if not fields and not _canonical_contracts():
            fields = ["frame.number", "_ws.col.Info"]
        if not isinstance(fields, list) or not fields or len(fields) > 12:
            raise ValueError("tshark fields requires 1-12 field names")
        argv = ["-r", path, "-T", "fields", "-E", "separator=|"]
        for field in fields:
            field = _safe_filter(str(field))
            argv += ["-e", field]
        flt = params.get("display_filter")
        if not flt and not _canonical_contracts():
            flt = params.get("filter")
        if flt:
            argv += ["-Y", _safe_filter(str(flt))]
        if params.get("limit"):
            argv += ["-c", str(max(1, min(int(params["limit"]), 5000)))]
        return argv
    if mode == "objects":
        dest = _safe_path(params.get("dest") or "tshark-objects")
        dest.mkdir(parents=True, exist_ok=True)
        return ["-r", path, "--export-objects", f"http,{dest}"]
    if mode == "protocol-hierarchy":
        return ["-r", path, "-z", "io,phs"]
    if mode == "conversations":
        return ["-r", path, "-z", "conv,tcp"]
    argv = [
        "-r", path,
        "-T", "fields", "-E", "separator=|",
        "-e", "frame.number", "-e", "_ws.col.Protocol", "-e", "_ws.col.Info",
        "-e", "http.authorization", "-e", "http.request.uri", "-e", "dns.qry.name",
    ]
    if params.get("display_filter"):
        argv += ["-Y", _safe_filter(params["display_filter"])]
    if params.get("limit"):
        argv += ["-c", str(max(1, min(int(params["limit"]), 5000)))]
    return argv


def _run_python_script(params: dict, tool: dict, run_id: str) -> dict:
    """Run a model-authored Python script in the round work directory.

    This is intentionally a general compute primitive for CTF work: the model
    may use the standard library, installed analysis packages, and files in
    the current work directory. Existing worker resource limits still apply.
    """
    code = params.get("code")
    if not isinstance(code, str) or not code.strip():
        raise ValueError("python_script requires non-empty code")

    scripts = _workdir() / "data" / "scripts"
    scripts.mkdir(parents=True, exist_ok=True)
    script_path = scripts / f"{run_id}.py"
    input_path = scripts / f"{run_id}.input.json"
    input_path.write_text(json.dumps(params.get("input") or {}, ensure_ascii=False), encoding="utf-8")

    wrapper = (
        "import json\n"
        "with open(r\"%s\", encoding='utf-8') as _f:\n"
        "    input = json.load(_f)\n"
    ) % str(input_path)
    script_path.write_text(wrapper + code, encoding="utf-8")

    base = list(tool["command"])
    executable = base[0]
    if not Path(executable).is_absolute():
        candidate = _repo_root() / executable
        if candidate.exists():
            executable = str(candidate)
    timeout_s = min(int(params.get("timeout_s") or tool.get("timeout_s", 20)), 20)

    before = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss
    started = time.monotonic()
    try:
        proc = subprocess.run(
            [executable, str(script_path)],
            capture_output=True,
            timeout=timeout_s,
            cwd=str(_workdir()),
            env=_script_env(),
            preexec_fn=_seal(int(tool.get("max_memory_mb", 200)), timeout_s),
        )
        exit_code, stdout, stderr = proc.returncode, proc.stdout, proc.stderr
        timed_out = False
        error = None
    except subprocess.TimeoutExpired as exc:
        exit_code, stdout, stderr = 124, exc.stdout or b"", exc.stderr or b""
        timed_out = True
        error = f"timeout after {timeout_s}s"
    after = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss

    out_path, err_path = _write_raw(run_id, stdout, stderr)
    summary = _normalize("python_script", stdout, stderr)[:SUMMARY_LINES]
    result = {
        "tool": "python_script",
        "status": _result_status(exit_code, timed_out, stdout, stderr),
        "argv_hash": hashlib.sha256(script_path.read_bytes()).hexdigest()[:16],
        "exit_code": exit_code,
        "timed_out": timed_out,
        "duration_ms": int((time.monotonic() - started) * 1000),
        "max_rss_kb": max(after, before) if after >= before else after,
        "stdout_bytes": len(stdout),
        "stderr_bytes": len(stderr),
        "stdout_path": str(out_path),
        "stderr_path": str(err_path),
        "script_path": str(script_path),
        "input_path": str(input_path),
        "summary": summary,
        "truncated": len(stdout) > MAX_OUTPUT_BYTES or len(stderr) > MAX_OUTPUT_BYTES,
        "diagnostics": _diagnostics(stdout, stderr),
        "tool_root": str(_tool_root()),
    }
    if error:
        result["error"] = error
    return result


def _argv_capinfos(params: dict) -> list[str]:
    return [str(_safe_path(params["path"]))]


def _argv_upx(params: dict) -> list[str]:
    mode = params.get("mode", "-t")
    if mode not in ("-t", "-l", "-d"):
        raise ValueError(f"upx mode must be -t/-l/-d, got {mode!r}")
    return [mode, str(_safe_path(params["path"]))]


def _archive_path(params: dict) -> str:
    raw = params.get("archive")
    if not raw and not _canonical_contracts():
        raw = params.get("path", "")
    if not raw:
        raise ValueError("archive requires canonical 'archive' parameter")
    return str(_safe_path(raw))


def _archive_action(params: dict) -> str:
    action = params.get("action")
    if action in {"list", "test", "extract"}:
        return action
    if _canonical_contracts():
        raise ValueError("archive requires canonical action=list|test|extract")
    return "list" if params.get("list_only", True) else "extract"


def _argv_unzip(params: dict) -> list[str]:
    path = _archive_path(params)
    action = _archive_action(params)
    password = []
    if params.get("password"):
        password = ["-P", _safe_text(str(params["password"]), "password")]
    if action == "list":
        return ["-l", *password, path]
    if action == "test":
        return ["-t", *password, path]
    dest = _safe_path(params.get("dest") or ".")
    dest.mkdir(parents=True, exist_ok=True)
    return ["-o", *password, path, "-d", str(dest)]


def _argv_seven_zip(params: dict) -> list[str]:
    path = _archive_path(params)
    action = _archive_action(params)
    argv = ["-y", {"list": "l", "test": "t", "extract": "x"}[action], path]
    if params.get("password"):
        argv.append("-p" + _safe_text(str(params["password"]), "password"))
    if action == "extract":
        dest = _safe_path(params.get("dest") or ".")
        dest.mkdir(parents=True, exist_ok=True)
        argv.append("-o" + str(dest))
    return argv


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
    "unzip": _argv_unzip,
    "seven_zip": _argv_seven_zip,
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


def _unique(items: list[str]) -> list[str]:
    out: list[str] = []
    seen: set[str] = set()
    for item in items:
        if item and item not in seen:
            seen.add(item)
            out.append(item)
    return out


def _base64_texts(text: str) -> list[str]:
    tokens = re.findall(r"[A-Za-z0-9+/=_-]{12,}", text)
    if not tokens:
        return []
    attempts = list(tokens)
    joined = "".join(tokens)
    if len(joined) >= 16:
        attempts.append(joined)
    out: list[str] = []
    expanded: list[str] = []
    for token in attempts:
        expanded.append(token)
        if "=" in token and not token.endswith("="):
            expanded.append(token.split("=", 1)[1])
        elif "=" in token and token.endswith("="):
            expanded.append(token.split("=", 1)[1])
    for token in expanded[:200]:
        compact = token.strip().replace("-", "+").replace("_", "/")
        compact += "=" * ((4 - len(compact) % 4) % 4)
        try:
            decoded = base64.b64decode(compact, validate=False)
        except Exception:
            continue
        try:
            text_dec = decoded.decode("utf-8", "replace")
        except Exception:
            continue
        if not text_dec:
            continue
        printable = sum(ch.isprintable() or ch in "\n\r\t" for ch in text_dec)
        replacement = text_dec.count("\ufffd")
        if printable / max(len(text_dec), 1) >= 0.8 and replacement <= max(2, len(text_dec) // 10):
            out.append(text_dec)
    return _unique(out)


def _xor_single_byte_flags(text: str) -> list[str]:
    found: list[str] = []
    for hx in re.findall(r"\b[0-9a-fA-F]{12,}\b", text):
        if len(hx) % 2:
            continue
        try:
            raw = bytes.fromhex(hx)
        except ValueError:
            continue
        for key in range(256):
            dec = bytes(b ^ key for b in raw).decode("utf-8", "ignore")
            found.extend(find_flags(dec))
        if found:
            break
    return found


def _deobfuscate_text(text: str, depth: int = 0) -> tuple[list[str], list[str]]:
    flags = find_flags(text)
    decoded_samples: list[str] = []
    base_decoded = _base64_texts(urllib.parse.unquote(text))
    candidates = [text]
    candidates.extend(base_decoded)
    decoded_samples.extend(x.strip()[:500] for x in base_decoded if x.strip())
    if depth < 3:
        for candidate in list(candidates):
            direct_flags = find_flags(candidate)
            if direct_flags:
                flags.extend(direct_flags)
                continue
            sub_flags, sub_samples = _deobfuscate_text(candidate, depth + 1)
            flags.extend(sub_flags)
            decoded_samples.extend(sub_samples)
    for candidate in candidates:
        flags.extend(_xor_single_byte_flags(candidate))
    return _unique(flags), _unique(decoded_samples)

def _archive_result_summary(dest: Path) -> list[str]:
    if not dest.exists():
        return []
    files = sorted((p for p in dest.rglob("*") if p.is_file()), key=lambda p: str(p))
    rels = [str(p.relative_to(_workdir())) for p in files[:80] if str(p).startswith(str(_workdir()))]
    out = ["extracted files: " + (", ".join(rels) or "none")]
    flags: list[str] = []
    for p in files[:80]:
        try:
            if p.stat().st_size > 1_000_000:
                continue
            data = p.read_bytes()
        except OSError:
            continue
        text = data.decode("utf-8", "replace")
        found, _ = _deobfuscate_text(text)
        flags.extend(found)
    if flags:
        out.append("extracted flag-like strings: " + ", ".join(_unique(flags)[:8]))
    return out

def _normalize(tool: str, stdout: bytes, stderr: bytes) -> list[str]:
    """Turn raw output into a small set of candidate facts."""
    text = stdout.decode("utf-8", "replace")
    facts: list[str] = []
    if tool == "file":
        facts.append(text.strip()[:300])
    lines = text.splitlines()
    facts.append(f"output: {len(lines)} lines, {len(stdout)} bytes")
    flags = find_flags(text)
    if flags:
        facts.append("flag-like strings: " + ", ".join(flags[:5]))
    decoded_flags, decoded_samples = _deobfuscate_text(text)
    if decoded_flags:
        facts.append("decoded flag-like strings: " + ", ".join(decoded_flags[:8]))
    if decoded_samples:
        facts.append("decoded samples: " + " | ".join(x.replace("\n", "\\n")[:300] for x in decoded_samples[:5]))
        for sample in decoded_samples[:5]:
            if ":" in sample and sample.count(":") == 1 and " " not in sample:
                user, password = sample.split(":", 1)
                if user and password and len(user) <= 64 and len(password) <= 128:
                    facts.append(f"credential candidate: username={user} password={password}")
    printable = [l for l in lines if l.strip()][:SUMMARY_LINES]
    head_limit = 40 if tool in {"unzip", "seven_zip", "tshark", "log_analysis", "strings"} else 20
    facts.append("head: " + " | ".join(l.strip()[:500] for l in printable[:head_limit]))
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

    # Python in-process adapters need the same workdir-relative path policy.
    params = dict(params)
    if params.get("path"):
        params["path"] = str(_safe_path(str(params["path"])))
    if tool_name == "python_script":
        return _run_python_script(params, tool, run_id)
    if tool_name == "python_crypto":
        from . import crypto_adapter
        return crypto_adapter.run(params, run_id)
    if tool_name == "log_analysis":
        from . import log_adapter
        return log_adapter.run(params, run_id)
    if tool_name == "scapy":
        from . import scapy_adapter
        return scapy_adapter.run(params, run_id)

    if _canonical_contracts() and "args" in params:
        raise ValueError(f"{tool_name} does not accept raw args; use canonical structured params")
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
    summary = _normalize(tool_name, stdout, stderr)[:SUMMARY_LINES]
    result_extra: dict[str, Any] = {}
    if tool_name == "tshark" and params.get("mode") == "fields":
        rows = [line.split("|") for line in stdout.decode("utf-8", "replace").splitlines()[:200]]
        if rows:
            summary.insert(1, "field rows: " + " || ".join(",".join(row) for row in rows))
        result_extra.update({
            "columns": params.get("fields") or [],
            "row_count": len(rows),
            "field_count": len(params.get("fields") or []),
            "sample_rows": rows[:5],
        })
    if tool_name == "tshark" and params.get("mode") == "objects":
        dest = _safe_path(params.get("dest") or "tshark-objects")
        exported = sorted((p for p in dest.rglob("*") if p.is_file()), key=lambda p: str(p))
        names = [p.name for p in exported]
        rels = [str(p.relative_to(_workdir())) for p in exported if str(p).startswith(str(_workdir()))]
        obj_facts = ["exported objects: " + (", ".join(names[:40]) or "none")]
        if rels:
            obj_facts.append("exported object paths: " + ", ".join(rels[:40]))
        summary = summary[:1] + obj_facts + summary[1:]
    if tool_name in {"unzip", "seven_zip"} and params.get("action") == "extract":
        arch_facts = _archive_result_summary(_safe_path(params.get("dest") or "."))
        summary = summary[:1] + arch_facts + summary[1:]
    result: dict[str, Any] = {
        "tool": tool_name,
        "status": _result_status(exit_code, timed_out, stdout, stderr),
        "argv_hash": argv_hash,
        "exit_code": exit_code,
        "timed_out": timed_out,
        "duration_ms": duration_ms,
        "max_rss_kb": max(after, before) if after >= before else after,
        "stdout_bytes": len(stdout),
        "stderr_bytes": len(stderr),
        "stdout_path": str(out_path),
        "stderr_path": str(err_path),
        "summary": summary,
        "truncated": len(stdout) > MAX_OUTPUT_BYTES or len(stderr) > MAX_OUTPUT_BYTES,
        "diagnostics": _diagnostics(stdout, stderr),
    }
    result.update(result_extra)
    if err_msg:
        result["error"] = err_msg
    return result

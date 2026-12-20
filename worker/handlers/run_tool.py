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
import signal
import shutil
import subprocess
import threading
import time
import urllib.parse
from pathlib import Path
from typing import Any, Callable

from .flag_formats import find_flags

SUMMARY_LINES = 60

DANGEROUS = set("!$`\"';|&<>(){}\n\r")


def _repo_root() -> Path:
    configured = os.environ.get("COBBLE_ROOT")
    if configured:
        return Path(configured).resolve()
    return Path(__file__).resolve().parent.parent.parent


def _tool_root() -> Path:
    return _repo_root() / "tools"


def _script_env() -> dict[str, str]:
    """Expose bundled tools to model-authored scripts without shell wrapping."""
    env = os.environ.copy()
    tool_root = _tool_root()
    env["COBBLE_TOOL_ROOT"] = str(tool_root)
    if os.environ.get("COBBLE_TOOL_PATH_INJECT", "1") != "0":
        path_dirs = [
            tool_root / "opt" / "static-cli" / "bin",
            tool_root / "bin",
            tool_root / "opt" / "static-cli" / "applets",
        ]
        env["PATH"] = os.pathsep.join(str(p) for p in path_dirs) + os.pathsep + env.get("PATH", "")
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


def _diagnostics(stdout: bytes, stderr: bytes, out_truncated: bool, err_truncated: bool) -> dict[str, Any]:
    text = stderr.decode("utf-8", "replace") if stderr else ""
    lines = [line for line in text.splitlines() if line.strip()]
    return {
        "stderr_lines": len(lines),
        "stderr_tail": lines[-12:],
        "stdout_truncated": out_truncated,
        "stderr_truncated": err_truncated,
    }


def _manifest_path() -> Path:
    env = os.environ.get("COBBLE_TOOLS_MANIFEST")
    if env:
        path = Path(env)
        if not path.is_absolute():
            path = _repo_root() / path
        return path.resolve()
    return _repo_root() / "tools" / "manifest.json"


def _workdir() -> Path:
    env = os.environ.get("COBBLE_WORKDIR")
    root = Path(env) if env else Path("var")
    if not root.is_absolute():
        root = _repo_root() / root
    return root.resolve()


def _write_root() -> Path:
    """Writable root for model-visible tool output (the agent workspace).

    The agent runtime sets COBBLE_WORKDIR to the session directory so uploads and
    workspace remain readable with the same relative paths as the other file
    tools, and COBBLE_WRITE_ROOT to the session workspace so extraction/unpack
    writes cannot escape it.
    """
    env = os.environ.get("COBBLE_WRITE_ROOT")
    if env:
        root = Path(env)
        if not root.is_absolute():
            root = _repo_root() / root
        return root.resolve()
    return _workdir()


def _anchor_manifest_commands(manifest: dict) -> None:
    """Resolve distribution-relative executables without changing manifest files."""
    root = _repo_root()
    for tool in manifest.get("tools", []):
        command = tool.get("command")
        if not isinstance(command, list) or not command or not isinstance(command[0], str):
            continue
        executable = command[0]
        if Path(executable).is_absolute():
            continue
        if "/" not in executable and "\\" not in executable:
            continue  # Bare command names intentionally use PATH.
        command[0] = str((root / executable).absolute())


def load_manifest(path: Path | None = None) -> dict:
    manifest_file = path or _manifest_path()
    with open(manifest_file, encoding="utf-8") as f:
        m = json.load(f)
    _anchor_manifest_commands(m)
    tools = {t["name"]: t for t in m.get("tools", [])}
    return {"raw": m, "tools": tools}


def _safe_path(raw: str) -> Path:
    """Resolve a user-supplied read path and force it inside the workdir."""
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


def _safe_write_path(raw: str) -> Path:
    """Resolve a user-supplied write path and force it inside the write root."""
    root = _workdir()
    p = Path(raw)
    if not p.is_absolute():
        p = root / p
    resolved = p.resolve()
    write_root = _write_root()
    try:
        resolved.relative_to(write_root)
    except ValueError:
        raise ValueError(f"write path escapes workspace: {raw!r}") from None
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


def _safe_r2_command(value: str) -> str:
    # radare2 commands are passed as one -c argv element. Allow common seek
    # (@), grep (~), and address syntax while rejecting shell/command execution.
    if value.lstrip().startswith("!"):
        raise ValueError("unsafe characters in r2 command")
    blocked = set("$`\"'|&<>(){}\n\r")
    if any(c in blocked for c in value):
        raise ValueError("unsafe characters in r2 command")
    if ".." in value or ("@" in value and "$" in value):
        raise ValueError(f"unsafe r2 command: {value!r}")
    return value


def _output_limit(tool: dict) -> int:
    limit = int(tool.get("max_output_bytes") or 0)
    if limit <= 0:
        raise ValueError(f"tool {tool.get('name', '?')} has no max_output_bytes")
    return min(limit, 8 * 1024 * 1024)


def _type_matches(expected: Any, value: Any) -> bool:
    if isinstance(expected, list):
        return any(_type_matches(item, value) for item in expected)
    if expected == "string":
        return isinstance(value, str)
    if expected == "integer":
        return isinstance(value, int) and not isinstance(value, bool)
    if expected == "number":
        return isinstance(value, (int, float)) and not isinstance(value, bool)
    if expected == "boolean":
        return isinstance(value, bool)
    if expected == "array":
        return isinstance(value, list)
    if expected == "object":
        return isinstance(value, dict)
    if expected == "null":
        return value is None
    return True


def _validate_value(value: Any, schema: dict, path: str) -> None:
    expected = schema.get("type")
    if expected is not None and not _type_matches(expected, value):
        raise ValueError(f"{path or 'params'} must be {expected}")
    if "enum" in schema and value not in schema["enum"]:
        raise ValueError(f"{path or 'params'} must be one of {schema['enum']}")
    if isinstance(value, (int, float)) and not isinstance(value, bool):
        if "minimum" in schema and value < schema["minimum"]:
            raise ValueError(f"{path} must be >= {schema['minimum']}")
        if "maximum" in schema and value > schema["maximum"]:
            raise ValueError(f"{path} must be <= {schema['maximum']}")
    if isinstance(value, str):
        if "minLength" in schema and len(value) < schema["minLength"]:
            raise ValueError(f"{path} is shorter than {schema['minLength']}")
        if "maxLength" in schema and len(value) > schema["maxLength"]:
            raise ValueError(f"{path} is longer than {schema['maxLength']}")
    if isinstance(value, list) and isinstance(schema.get("items"), dict):
        for index, item in enumerate(value):
            _validate_value(item, schema["items"], f"{path}[{index}]")
    if isinstance(value, dict):
        properties = schema.get("properties") or {}
        for name in schema.get("required") or []:
            if name not in value:
                raise ValueError(f"{path or 'params'} missing required field {name!r}")
        if schema.get("additionalProperties") is False:
            for name in value:
                if name not in properties:
                    raise ValueError(f"{path or 'params'} has unknown field {name!r}")
        for name, child in properties.items():
            if name in value:
                _validate_value(value[name], child, f"{path}.{name}" if path else name)


def validate_params(tool: dict, params: Any) -> None:
    schema = tool.get("input_schema") or {}
    if not isinstance(schema, dict) or schema.get("type") != "object":
        raise ValueError(f"tool {tool.get('name', '?')} has invalid input_schema")
    if not isinstance(params, dict):
        raise ValueError("params must be an object")
    _validate_value(params, schema, "")


def _normalize_params(tool_name: str, params: Any) -> Any:
    if not isinstance(params, dict):
        return params
    normalized = dict(params)
    if tool_name == "radare2":
        commands = normalized.get("commands")
        if isinstance(commands, str):
            normalized["commands"] = [part.strip() for part in commands.split(";") if part.strip()]
    elif tool_name == "ghidra":
        functions = normalized.get("functions")
        if isinstance(functions, str):
            normalized["functions"] = [part.strip() for part in functions.split(",") if part.strip()]
        export = str(normalized.get("export") or "").lower()
        if export in {"decompile", "c", "pseudo"}:
            normalized["export"] = "pseudocode"
    elif tool_name == "objdump":
        mode = str(normalized.get("mode") or "").lower()
        aliases = {
            "-d": "disassemble",
            "disasm": "disassemble",
            "disassemble": "disassemble",
            "-x": "headers",
            "headers": "headers",
            "-h": "section-headers",
            "sections": "section-headers",
            "section-headers": "section-headers",
            "-p": "private-headers",
            "private-headers": "private-headers",
            "-s": "section-bytes",
            "section-bytes": "section-bytes",
        }
        if mode in aliases:
            normalized["mode"] = aliases[mode]
    elif tool_name == "rabin2":
        mode = str(normalized.get("mode") or "").lower()
        aliases = {
            "info": "info",
            "metadata": "info",
            "imports": "imports",
            "exports": "exports",
            "sections": "sections",
            "symbols": "symbols",
        }
        if mode in aliases:
            normalized["mode"] = aliases[mode]
    elif tool_name == "tshark":
        mode = str(normalized.get("mode") or "").lower()
        if mode in {"read", "packets"}:
            normalized["mode"] = "fields" if normalized.get("fields") else "display"
        elif mode == "protocol_hierarchy":
            normalized["mode"] = "protocol-hierarchy"
        if normalized.get("limit") is not None:
            normalized["limit"] = max(1, min(int(normalized["limit"]), 5000))
        if isinstance(normalized.get("fields"), str):
            normalized["fields"] = [part.strip() for part in re.split(r"[,\s]+", normalized["fields"]) if part.strip()]
    return normalized


def _run_capture(
    argv: list[str],
    timeout_s: int,
    max_bytes: int,
    *,
    cwd: str | None = None,
    env: dict[str, str] | None = None,
    preexec_fn: Callable[[], None] | None = None,
) -> tuple[int, bytes, bytes, bool, bool, bool]:
    proc = subprocess.Popen(
        argv,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        cwd=cwd,
        env=env,
        preexec_fn=preexec_fn,
        start_new_session=True,
    )
    stdout = bytearray()
    stderr = bytearray()
    out_truncated = False
    err_truncated = False

    def drain(stream, target: bytearray) -> None:
        nonlocal out_truncated, err_truncated
        while True:
            chunk = stream.read(64 * 1024)
            if not chunk:
                break
            room = max_bytes - len(target)
            if room > 0:
                target.extend(chunk[:room])
            if len(chunk) > room:
                if target is stdout:
                    out_truncated = True
                else:
                    err_truncated = True

    readers = [
        threading.Thread(target=drain, args=(proc.stdout, stdout), daemon=True),
        threading.Thread(target=drain, args=(proc.stderr, stderr), daemon=True),
    ]
    for reader in readers:
        reader.start()
    timed_out = False
    try:
        proc.wait(timeout=timeout_s)
    except subprocess.TimeoutExpired:
        timed_out = True
        try:
            os.killpg(proc.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        proc.wait()
    for reader in readers:
        reader.join(timeout=2)
    if proc.stdout is not None:
        proc.stdout.close()
    if proc.stderr is not None:
        proc.stderr.close()
    return proc.returncode, bytes(stdout), bytes(stderr), timed_out, out_truncated, err_truncated


def _argv_file(params: dict) -> list[str]:
    return [str(_safe_path(params["path"]))]


STRINGS_ENCODINGS = {"s":"s","S":"S","b":"b","B":"B","l":"l","L":"L","el":"l","EL":"L","utf16le":"l","utf16be":"b"}


def _argv_strings(params: dict) -> list[str]:
    min_len = int(params.get("min_length", params.get("min_len", 6)))
    if min_len < 1 or min_len > 4096:
        raise ValueError("strings min_length must be between 1 and 4096")
    argv: list[str] = []
    if params.get("all"):
        argv.append("-a")
    argv += ["-n", str(min_len)]
    if params.get("encoding"):
        encoding = _safe_text(str(params["encoding"]), "encoding")
        if encoding not in STRINGS_ENCODINGS:
            raise ValueError(f"strings encoding not allowed: {encoding!r}")
        argv += ["-e", STRINGS_ENCODINGS[encoding]]
    if params.get("offsets"):
        argv += ["-t", "x"]
    argv.append(str(_safe_path(params["path"])))
    return argv


def _argv_xxd(params: dict) -> list[str]:
    offset = max(0, int(params.get("offset", 0)))
    length = int(params.get("length", params.get("max_bytes", 4096)))
    if length < 1 or length > 8 * 1024 * 1024:
        raise ValueError("xxd length must be between 1 and 8388608")
    return ["-s", str(offset), "-l", str(length), str(_safe_path(params["path"]))]


READELF_MODES = {
    "headers": "-h",
    "sections": "-S",
    "symbols": "-s",
    "notes": "-n",
}


def _argv_readelf(params: dict) -> list[str]:
    mode = params.get("mode", "headers")
    flag = mode if mode in {"-h", "-l", "-S", "-s", "-d", "-r", "-n", "-x"} else READELF_MODES.get(mode)
    if not flag:
        raise ValueError(f"readelf mode not allowed: {mode!r}")
    return [flag, str(_safe_path(params["path"]))]


def _argv_objdump(params: dict) -> list[str]:
    mode = params.get("mode")
    path = str(_safe_path(params["path"]))
    if mode == "headers":
        return ["-x", path]
    if mode == "section-headers":
        return ["-h", path]
    if mode == "private-headers":
        return ["-p", path]
    if mode == "disassemble":
        argv = ["-d"]
        if params.get("intel"):
            argv += ["-M", "intel"]
        if params.get("section"):
            argv += ["-j", _safe_text(str(params["section"]), "section")]
        if params.get("function"):
            argv.append("--disassemble=" + _safe_text(str(params["function"]), "function"))
        argv.append(path)
        return argv
    if mode == "section-bytes":
        section = params.get("section")
        if not section:
            raise ValueError("objdump section-bytes requires section")
        return ["-s", "-j", _safe_text(str(section), "section"), path]
    raise ValueError(f"objdump mode not allowed: {mode!r}")


RABIN2_MODES = {
    "info": "-I",
    "imports": "-i",
    "exports": "-E",
    "sections": "-S",
    "symbols": "-s",
}


def _argv_rabin2(params: dict) -> list[str]:
    mode = params.get("mode", "info")
    flag = mode if mode in {"-I", "-i", "-l", "-s", "-z", "-e", "-E", "-S", "-H"} else RABIN2_MODES.get(mode)
    if not flag:
        raise ValueError(f"rabin2 mode not allowed: {mode!r}")
    return [flag, str(_safe_path(params["path"]))]


def _argv_radare2(params: dict) -> list[str]:
    commands = params.get("commands", ["aaa", "fl", "iI"])
    if isinstance(commands, str):
        commands = [commands]
    if not isinstance(commands, list):
        raise ValueError("r2 commands must be a string or list of strings")
    parts: list[str] = []
    for command in commands:
        if not isinstance(command, str):
            raise ValueError("r2 commands must contain strings")
        for part in command.split(";"):
            part = part.strip()
            if not part:
                continue
            _safe_r2_command(part)
            parts.append(part)
    if not parts:
        raise ValueError("r2 commands must not be empty")
    if len(parts) > 16:
        raise ValueError("too many r2 commands")
    return ["-c", ";".join(parts), str(_safe_path(params["path"]))]


def _argv_ghidra(params: dict) -> list[str]:
    export = str(params.get("export") or "pseudocode")
    if export not in {"pseudocode", "xrefs", "strings", "signatures"}:
        raise ValueError(f"ghidra export not allowed: {export!r}")
    functions = params.get("functions") or []
    if isinstance(functions, str):
        functions = [part.strip() for part in functions.split(",") if part.strip()]
    if not isinstance(functions, list) or len(functions) > 10:
        raise ValueError("ghidra functions must be an array of at most 10 selectors")
    script_dir = _repo_root() / "tools" / "ghidra_scripts"
    script = script_dir / "CobbleExport.java"
    if not script.is_file():
        raise ValueError(f"ghidra export script not found: {script}")
    selectors = ",".join(str(item) for item in functions)
    return [
        str(_safe_path(params["path"])),
        "-scriptPath",
        str(script_dir),
        "-postScript",
        "CobbleExport.java",
        export,
        selectors,
    ]


def _tshark_frame_filter(raw: str) -> str:
    parts = []
    for token in str(raw).split(","):
        token = token.strip()
        m = re.fullmatch(r"(\d+)(?:-(\d+))?", token)
        if not m:
            raise ValueError(f"invalid tshark frame_range token: {token!r}")
        first = int(m.group(1))
        last = int(m.group(2) or first)
        if last < first:
            raise ValueError(f"invalid tshark frame_range: {token!r}")
        parts.append(f"frame.number == {first}" if first == last else f"(frame.number >= {first} && frame.number <= {last})")
    if not parts:
        raise ValueError("tshark frame_range must not be empty")
    return "(" + " || ".join(parts) + ")"


def _argv_tshark(params: dict) -> list[str]:
    path = str(_safe_path(params["path"]))
    mode = params.get("mode")
    if _canonical_contracts() and not mode:
        raise ValueError("tshark requires canonical mode")
    mode = mode or "display"

    def combined_filter() -> str:
        parts = []
        flt = params.get("display_filter")
        if not flt and not _canonical_contracts():
            flt = params.get("filter")
        if flt:
            parts.append(_safe_filter(str(flt)))
        if params.get("frame_range"):
            parts.append(_tshark_frame_filter(str(params["frame_range"])))
        return " && ".join(f"({p})" for p in parts)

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
        flt = combined_filter()
        if flt:
            argv += ["-Y", flt]
        if params.get("limit"):
            argv += ["-c", str(max(1, min(int(params["limit"]), 5000)))]
        return argv
    if mode == "objects":
        dest = _safe_write_path(params.get("dest") or "workspace/tshark-objects")
        dest.mkdir(parents=True, exist_ok=True)
        argv = ["-r", path]
        flt = combined_filter()
        if flt:
            argv += ["-Y", flt]
        argv += ["--export-objects", f"http,{dest}"]
        return argv
    if mode == "protocol-hierarchy":
        argv = ["-r", path]
        flt = combined_filter()
        if flt:
            argv += ["-Y", flt]
        argv += ["-z", "io,phs"]
        return argv
    if mode == "conversations":
        argv = ["-r", path]
        flt = combined_filter()
        if flt:
            argv += ["-Y", flt]
        argv += ["-z", "conv,tcp"]
        return argv
    argv = [
        "-r", path,
        "-T", "fields", "-E", "separator=|",
        "-e", "frame.number", "-e", "_ws.col.Protocol", "-e", "_ws.col.Info",
        "-e", "http.authorization", "-e", "http.request.uri", "-e", "dns.qry.name",
    ]
    flt = combined_filter()
    if flt:
        argv += ["-Y", flt]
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
    tool_timeout_s = int(tool.get("timeout_s", 300))
    timeout_s = max(1, min(int(params.get("timeout_s") or tool_timeout_s), tool_timeout_s))
    output_limit = _output_limit(tool)

    before = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss
    started = time.monotonic()
    exit_code, stdout, stderr, timed_out, out_truncated, err_truncated = _run_capture(
        [executable, str(script_path)],
        timeout_s,
        output_limit,
        cwd=str(_workdir()),
        env=_script_env(),
        preexec_fn=_seal(int(tool.get("max_memory_mb", 200)), timeout_s),
    )
    error = f"timeout after {timeout_s}s" if timed_out else None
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
        "max_output_bytes": output_limit,
        "script_path": str(script_path),
        "input_path": str(input_path),
        "summary": summary,
        "truncated": out_truncated or err_truncated,
        "diagnostics": _diagnostics(stdout, stderr, out_truncated, err_truncated),
        "tool_root": str(_tool_root()),
    }
    if error:
        result["error"] = error
    return result


def _argv_capinfos(params: dict) -> list[str]:
    return [str(_safe_path(params["path"]))]


def _argv_upx(params: dict) -> list[str]:
    action = params.get("action")
    if action is None and params.get("mode") in ("-t", "-l", "-d"):
        return [str(params["mode"]), str(_safe_path(params["path"]))]
    flag = {"test": "-t", "list": "-l", "unpack": "-d"}.get(action)
    if not flag:
        raise ValueError(f"upx action must be test/list/unpack, got {action!r}")
    argv = [flag]
    if action == "unpack":
        dest = params.get("dest") or f"workspace/data/upx/{Path(str(params['path'])).name or 'binary'}"
        argv += ["-o", str(_safe_write_path(str(dest)))]
    argv.append(str(_safe_path(params["path"])))
    return argv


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


def _default_extract_dir(archive_path: str) -> Path:
    stem = Path(archive_path).stem or "archive"
    safe_stem = re.sub(r"[^A-Za-z0-9._-]+", "_", stem).strip("._-") or "archive"
    return _safe_write_path(f"workspace/data/extracted/{safe_stem}")


def _extract_dest(params: dict, archive_path: str) -> Path:
    dest = _safe_write_path(params.get("dest") or f"workspace/data/extracted/{re.sub(r'[^A-Za-z0-9._-]+', '_', Path(archive_path).stem or 'archive').strip('._-') or 'archive'}")
    dest.mkdir(parents=True, exist_ok=True)
    return dest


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
    dest = _extract_dest(params, path)
    return ["-o", *password, path, "-d", str(dest)]


def _argv_seven_zip(params: dict) -> list[str]:
    path = _archive_path(params)
    action = _archive_action(params)
    argv = ["-y", {"list": "l", "test": "t", "extract": "x"}[action], path]
    if params.get("password"):
        argv.append("-p" + _safe_text(str(params["password"]), "password"))
    if action == "extract":
        dest = _extract_dest(params, path)
        argv.append("-o" + str(dest))
    return argv


def _argv_tar(params: dict) -> list[str]:
    path = _archive_path(params)
    action = _archive_action(params)
    if action == "list":
        return ["-tf", path]
    dest = _extract_dest(params, path)
    return ["-xf", path, "-C", str(dest)]


def _argv_binwalk(params: dict) -> list[str]:
    path = str(_safe_path(params["path"]))
    mode = params.get("mode", "scan")
    if mode == "scan":
        return [path]
    if mode == "extract":
        dest_raw = params.get("dest") or f"workspace/data/extracted/binwalk-{Path(path).stem}"
        dest = _safe_write_path(str(dest_raw))
        dest.mkdir(parents=True, exist_ok=True)
        return ["-e", "-C", str(dest), path]
    raise ValueError(f"binwalk mode not allowed: {mode!r}")


def _argv_exiftool(params: dict) -> list[str]:
    return [str(_safe_path(params["path"]))]


def _argv_zbar(params: dict) -> list[str]:
    return ["-q", str(_safe_path(params["path"]))]


def _argv_curl(params: dict) -> list[str]:
    url = _safe_text(params.get("url", ""), "url")
    if not url.startswith(("http://", "https://")):
        raise ValueError("curl only supports http/https")
    method = str(params.get("method", "GET")).upper()
    if method not in {"GET", "POST", "HEAD"}:
        raise ValueError(f"curl method not allowed: {method!r}")
    # Return the response headers and body to the model instead of discarding
    # the body. Redirects are disabled so every hop is re-checked by core policy
    # (the worker never follows a redirect into a blocked destination).
    argv = ["-sS", "--max-time", "25", "--max-redirs", "0", "-i"]
    if method == "HEAD":
        argv.append("-I")
    else:
        argv += ["-X", method]
    headers = params.get("headers") or []
    if not isinstance(headers, list) or len(headers) > 32:
        raise ValueError("curl headers must be a list of at most 32 strings")
    for header in headers:
        argv += ["-H", _safe_filter(str(header))]
    data = params.get("data")
    if data is not None:
        if method != "POST":
            raise ValueError("curl data is only allowed with POST")
        argv += ["--data-binary", _safe_filter(str(data))]
    argv.append(url)
    return argv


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
    "ghidra": _argv_ghidra,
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


def _numbered_hex_fragments(text: str) -> list[str]:
    matches = re.findall(r"(?i)(?<![0-9a-f])(\d{1,3})[._:-]([0-9a-f]{4,})(?![0-9a-f])", text)
    if not matches:
        return []
    by_index: dict[int, set[str]] = {}
    for index_text, fragment in matches:
        try:
            index = int(index_text)
        except ValueError:
            continue
        if index <= 0 or len(fragment) % 2:
            continue
        by_index.setdefault(index, set()).add(fragment.lower())
    if len(by_index) < 2:
        return []
    indices = sorted(by_index)
    if indices[-1] - indices[0] + 1 != len(indices) or len(indices) > 128:
        return []
    parts: list[str] = []
    for index in indices:
        variants = by_index[index]
        if len(variants) != 1:
            return []
        parts.append(next(iter(variants)))
    try:
        decoded = bytes.fromhex("".join(parts)).decode("utf-8", "ignore")
    except ValueError:
        return []
    return find_flags(decoded)


def _deobfuscate_text(text: str, depth: int = 0) -> tuple[list[str], list[str]]:
    flags = find_flags(text)
    flags.extend(_numbered_hex_fragments(text))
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
    out.write_bytes(stdout)
    err.write_bytes(stderr)
    return out, err


def run(tool_name: str, params: dict, manifest_path: str | None = None) -> dict:
    m = load_manifest(Path(manifest_path) if manifest_path else None)
    tool = m["tools"].get(tool_name)
    if tool is None:
        raise ValueError(f"tool not whitelisted: {tool_name!r}")

    mem_mb = int(tool.get("max_memory_mb", 100))
    if tool_name == "ghidra":
        # JDK 25 reserves a large virtual address range; the wrapper limits
        # physical use with -Xmx and its own ulimit.
        mem_mb = 4096
    cpu_s = int(tool.get("timeout_s", 30))
    timeout_s = cpu_s
    output_limit = _output_limit(tool)
    run_id = f"{int(time.time() * 1000)}-{tool_name}-{os.getpid()}"

    # Python in-process adapters need the same workdir-relative path policy.
    params = _normalize_params(tool_name, dict(params))
    if _canonical_contracts() and "args" in params:
        raise ValueError(f"{tool_name} does not accept raw args; use canonical structured params")
    validate_params(tool, params)
    if params.get("path"):
        params["path"] = str(_safe_path(str(params["path"])))
    if params.get("dest"):
        params["dest"] = str(_safe_write_path(str(params["dest"])))
    if tool_name == "strings" and params.get("max_bytes") is not None:
        requested = int(params["max_bytes"])
        if requested < 1 or requested > 8 * 1024 * 1024:
            raise ValueError("strings max_bytes must be between 1 and 8388608")
        output_limit = min(output_limit, requested)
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

    builder = BUILDERS.get(tool_name)
    if builder is None:
        raise ValueError(f"no safe argv builder for tool {tool_name!r}")
    argv = builder(params)
    base = tool["command"]

    before = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss
    started = time.monotonic()
    exit_code, stdout, stderr, timed_out, out_truncated, err_truncated = _run_capture(
        base + argv,
        timeout_s,
        output_limit,
        preexec_fn=_seal(mem_mb, cpu_s),
    )
    err_msg = f"timeout after {timeout_s}s" if timed_out else None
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
        dest = _safe_path(params.get("dest") or "data/tshark-objects")
        exported = sorted((p for p in dest.rglob("*") if p.is_file()), key=lambda p: str(p))
        names = [p.name for p in exported]
        rels = [str(p.relative_to(_workdir())) for p in exported if str(p).startswith(str(_workdir()))]
        obj_facts = ["exported objects: " + (", ".join(names[:40]) or "none")]
        if rels:
            obj_facts.append("exported object paths: " + ", ".join(rels[:40]))
        summary = summary[:1] + obj_facts + summary[1:]
    if tool_name in {"unzip", "seven_zip", "tar"} and params.get("action") == "extract":
        archive = params.get("archive") or params.get("path") or ""
        dest = _safe_path(params.get("dest") or str(_default_extract_dir(str(_safe_path(archive))).relative_to(_workdir())))
        arch_facts = _archive_result_summary(dest)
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
        "max_output_bytes": output_limit,
        "summary": summary,
        "truncated": out_truncated or err_truncated,
        "diagnostics": _diagnostics(stdout, stderr, out_truncated, err_truncated),
    }
    result.update(result_extra)
    if err_msg:
        result["error"] = err_msg
    return result

"""Runtime helpers available to model-authored Cobble scripts."""

from __future__ import annotations

import os
from pathlib import Path


def tool_root() -> Path:
    root = os.environ.get("COBBLE_TOOL_ROOT")
    if not root:
        raise RuntimeError("COBBLE_TOOL_ROOT is not set")
    return Path(root).resolve()


def tool_path(name: str) -> str:
    """Return the absolute path to one bundled tool binary."""
    if not name or "/" in name or "\\" in name:
        raise ValueError("tool name must be a basename")
    path = tool_root() / "bin" / name
    if not path.is_file():
        raise FileNotFoundError(f"bundled tool not found: {name}")
    return str(path)


def tool_argv(name: str, *args: object) -> list[str]:
    """Build argv for subprocess.run without relying on PATH."""
    return [tool_path(name), *(str(arg) for arg in args)]

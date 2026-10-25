#!/usr/bin/env python3
"""Compatibility entry point for the decoupled mock contest platform."""

from __future__ import annotations

import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from testing.mockplatform.cli import main


if __name__ == "__main__":
    raise SystemExit(main())

#!/usr/bin/env python3
"""Example helper: build a browser action sequence as JSON lines.

This script does not call the browser itself; it prints suggested actions that
the model can execute through the governed `browser` tool after review.
"""
import json
import sys

url = (json.load(sys.stdin or "{}").get("url") or "").strip()
if not url:
    print(json.dumps({"error": "url required"}, ensure_ascii=False))
    raise SystemExit(2)
plan = [
    {"action": "open", "url": url},
    {"action": "snapshot"},
    {"action": "screenshot"},
]
print(json.dumps(plan, ensure_ascii=False, indent=2))
